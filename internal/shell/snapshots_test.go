package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

// Agents read counts, dates and the total size of the snapshots, never a
// description (a snapshot taken by hand carries the person's words), a
// package name or a file.
func TestSnapshotsForAgents(t *testing.T) {
	page := `{"version":1,"available":true,"space":{"state":"measured","total_bytes":4096},
	  "entries":[{"number":9,"numbers":[9],"time":"2026-12-03T10:00:00Z","kind":"manual","description":"MARKER-DESC before my tax files",
	    "summary":{"names":["MARKER-PKG"]}},
	  {"number":2,"post":3,"numbers":[2,3],"time":"2026-12-01T10:00:00Z","kind":"packages","description":"dnf5 install MARKER-PKG"}]}`
	a := snapshotsForAgents(json.RawMessage(page))
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "MARKER") {
		t.Errorf("agents read the person's words: %s", b)
	}
	if !a.Available || a.Count != 3 || a.TotalBytes == nil || *a.TotalBytes != 4096 || !a.Coarse ||
		a.Oldest == nil || a.Oldest.Day() != 1 || a.Newest == nil || a.Newest.Day() != 3 {
		t.Errorf("%s", b)
	}
	// Sizes not measured: no total.
	if a := snapshotsForAgents(json.RawMessage(`{"available":true,"space":{"state":"quota_off"},"entries":[]}`)); a.TotalBytes != nil {
		t.Errorf("a total without sizes: %+v", a)
	}
}

// Agents can neither read a snapshot's changes nor store a rollback, a
// delete, a cleanup or a snapshot: the assistant is not even asked, and
// the refusal is in the activity log. The person's request reaches it.
func TestSnapshotsIPCAgents(t *testing.T) {
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "st"))
	log := filepath.Join(dir, "basalt.log")
	fake := filepath.Join(dir, "basalt")
	script := "#!/bin/sh\necho \"$*\" >>" + log + "\ncase \"$*\" in\n" +
		"  \"snapshots propose delete 4,5 --json\") echo '{\"id\":\"p-a1b2c3\",\"stored\":true}' ;;\n" +
		"  \"show p-a1b2c3 --json\") echo '{\"id\":\"p-a1b2c3\",\"title\":\"delete 2 snapshots (4,5)\",\"status\":\"pending\"}' ;;\n" +
		"  \"show p-a1b2c3\") echo '(without a prompt: sudo basalt apply p-a1b2c3 --yes --confirm 0a1b2c3d)' ;;\n" +
		"esac\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Assistant = &assistant.Bridge{Basalt: fake, Helper: filepath.Join(dir, "no-helper")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sock := filepath.Join(dir, "d.sock")
	srv := &Server{Core: c, Path: sock, UI: UICheck{Mode: UICheckExe, Executables: []string{"no-such-ui"}}}
	go srv.Listen(ctx)
	time.Sleep(100 * time.Millisecond)
	agent := dialT(t, sock, "agent")
	if r := agent.call("snapshots.state", map[string]any{"refresh": true}); !r.OK {
		t.Errorf("an agent may read the coarse state: %s", r.Error)
	}
	for op, args := range map[string]any{
		"snapshots.changes": map[string]any{"snapshot": 4},
		"snapshots.propose": map[string]any{"op": "delete", "snapshots": []int{4, 5}},
	} {
		if r := agent.call(op, args); r.OK {
			t.Errorf("an agent ran %s", op)
		}
	}
	if r := agent.call("snapshots.propose", map[string]any{"op": "rollback", "snapshot": 4}); r.OK {
		t.Error("an agent stored a rollback")
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "propose") || strings.Contains(string(b), "changes") {
		t.Errorf("the assistant was asked by an agent: %s", b)
	}
	recs := c.Audit.Tail(50)
	refused := 0
	for _, r := range recs {
		if r.Kind == actNotUI && strings.Contains(r.Text, "snapshots.") {
			refused++
		}
	}
	if refused < 3 {
		t.Errorf("%d refusals logged, want 3", refused)
	}
	// The person (the shell UI here): the request reaches the assistant.
	exe, _ := os.Executable()
	sock2 := filepath.Join(dir, "u.sock")
	ui := &Server{Core: c, Path: sock2, UI: UICheck{Mode: UICheckExe, Executables: []string{filepath.Base(exe)}}}
	go ui.Listen(ctx)
	time.Sleep(100 * time.Millisecond)
	person := dialT(t, sock2, "ui")
	if r := person.call("hello", map[string]any{"role": "ui", "client": "test"}); !r.OK {
		t.Fatalf("ui role: %s", r.Error)
	}
	if r := person.call("snapshots.propose", map[string]any{"op": "delete", "snapshots": []int{4, 5}}); !r.OK || !strings.Contains(fmtJSON(r.Result), "p-a1b2c3") {
		t.Errorf("the person's delete: %+v", r)
	}
	if r := person.call("snapshots.propose", map[string]any{"op": "create", "description": "-rf /"}); r.OK {
		t.Error("a description starting with a dash reached the assistant")
	}
	if r := person.call("snapshots.changes", map[string]any{"snapshot": -1}); r.OK {
		t.Error("a negative snapshot number accepted")
	}
}

func fmtJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// The shell's sheet says, in the person's words, what a rollback does and
// what a protected snapshot was for.
func TestSnapshotSheetLines(t *testing.T) {
	rb, _ := json.Marshal(map[string]any{"kind": "snapshot.rollback", "params": map[string]string{"snapshot": "4", "kernel": "6.19.10-300.fc44.x86_64", "relabel": "yes"}})
	del, _ := json.Marshal(map[string]any{"kind": "snapshot.delete", "params": map[string]string{"snapshot": "7", "role": "undo"}})
	lines := strings.Join(snapshotSheetLines(assistant.Proposal{Actions: []json.RawMessage{rb, del}}), "\n")
	for _, w := range []string{"6.19.10-300.fc44.x86_64", "/etc goes back", "Data volumes are not rolled back", "SELinux", "Undo the last update"} {
		if !strings.Contains(lines, w) {
			t.Errorf("missing %q in %s", w, lines)
		}
	}
}

// Keeping the snapshot started from the boot menu: only the shell UI,
// only that snapshot.
func TestKeepBootedSnapshot(t *testing.T) {
	c, _, dir := newCore(t)
	cmd := filepath.Join(dir, "cmdline")
	_ = os.WriteFile(cmd, []byte("BOOT_IMAGE=x ro basalt.snapshot=7\n"), 0o644)
	old := cmdlineFile
	cmdlineFile = cmd
	defer func() { cmdlineFile = old }()
	c.Assistant = &assistant.Bridge{Basalt: "/bin/true", Helper: filepath.Join(dir, "no-helper")}
	ui := &session{role: RoleUI}
	agent := &session{role: RoleAgent}
	if _, err := c.snapshotsOp(context.Background(), agent, "snapshots.keep", json.RawMessage(`{"snapshot":7}`)); err == nil {
		t.Error("an agent kept a snapshot")
	}
	if _, err := c.snapshotsOp(context.Background(), ui, "snapshots.keep", json.RawMessage(`{"snapshot":8}`)); err == nil {
		t.Error("another snapshot than this start's")
	}
	res, err := c.snapshotsOp(context.Background(), ui, "snapshots.keep", json.RawMessage(`{"snapshot":7}`))
	if err != nil || !strings.Contains(fmtJSON(res), "basalt-rollback") {
		t.Errorf("without the assistant's unit the answer says how: %v %s", err, fmtJSON(res))
	}
	if _, err := c.settingsConfirm(context.Background(), "snapshot-keep", "8", ""); err == nil {
		t.Error("the sheet was asked for another snapshot")
	}
	// With the unit installed, the keep starts it through systemctl: a
	// fake here, never the machine's (TestMain points the unit
	// directories at an empty one; internal/host refuses the real
	// systemctl).
	units := filepath.Join(dir, "units")
	_ = os.MkdirAll(units, 0o755)
	_ = os.WriteFile(filepath.Join(units, "basalt-snapshot-keep.service"), nil, 0o644)
	sc := filepath.Join(dir, "systemctl")
	scLog := filepath.Join(dir, "systemctl.log")
	_ = os.WriteFile(sc, []byte("#!/bin/sh\necho \"$*\" >>"+scLog+"\n"), 0o755)
	oldDirs, oldSC := assistant.UnitDirs, assistant.Systemctl
	assistant.UnitDirs, assistant.Systemctl = []string{units}, sc
	defer func() { assistant.UnitDirs, assistant.Systemctl = oldDirs, oldSC }()
	res, err = c.snapshotsOp(context.Background(), ui, "snapshots.keep", json.RawMessage(`{"snapshot":7}`))
	if err != nil || !strings.Contains(fmtJSON(res), `"ok":true`) {
		t.Errorf("kept with the unit: %v %s", err, fmtJSON(res))
	}
	if b, _ := os.ReadFile(scLog); strings.TrimSpace(string(b)) != "start basalt-snapshot-keep.service" {
		t.Errorf("systemctl was asked %q", b)
	}
}

// Declined on the shell's sheet: the stored proposal is closed through the
// read helper, never applied later.
func TestDeclineDismissesTheProposal(t *testing.T) {
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "st"))
	log := filepath.Join(dir, "helper.log")
	helper := filepath.Join(dir, "assistant-read")
	pkexec := filepath.Join(dir, "pkexec")
	basaltPath := filepath.Join(dir, "basalt")
	_ = os.WriteFile(helper, []byte("#!/bin/sh\necho \"$*\" >>"+log+"\n[ \"$1\" = dismiss ] && exit 0\nexec "+basaltPath+" \"$@\"\n"), 0o755)
	_ = os.WriteFile(pkexec, []byte("#!/bin/sh\nexec \"$@\"\n"), 0o755)
	basalt := filepath.Join(dir, "basalt")
	_ = os.WriteFile(basalt, []byte("#!/bin/sh\ncase \"$*\" in\n  \"show p-a1b2c3 --json\") echo '{\"id\":\"p-a1b2c3\",\"title\":\"delete snapshot 4\",\"status\":\"pending\",\"actions\":[{\"kind\":\"snapshot.delete\",\"params\":{\"snapshot\":\"4\"}}]}' ;;\n  \"show p-a1b2c3\") echo '(without a prompt: sudo basalt apply p-a1b2c3 --yes --confirm 0a1b2c3d)' ;;\nesac\n"), 0o755)
	c.Assistant = &assistant.Bridge{Basalt: basalt, Helper: helper, Pkexec: pkexec}
	ch, cancel := c.Subscribe()
	defer cancel()
	c.setSettingsPID(os.Getpid())
	go func() {
		for ev := range ch {
			if ev.Event == "settings-confirm" {
				r := ev.Data.(*settingsReq)
				_ = c.settingsConfirmed(r.ID, false, nil)
			}
		}
	}()
	res, err := c.settingsConfirm(context.Background(), "assistant", "p-a1b2c3", "")
	if err != nil || !strings.Contains(fmtJSON(res), "declined") {
		t.Fatalf("%v %s", err, fmtJSON(res))
	}
	for i := 0; i < 50; i++ {
		if b, _ := os.ReadFile(log); strings.Contains(string(b), "dismiss p-a1b2c3") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the declined proposal was not closed")
}

// Closing a declined proposal that fails at first is tried again.
func TestDeclineDismissRetries(t *testing.T) {
	old := dismissRetries
	dismissRetries = []time.Duration{0, 10 * time.Millisecond, 10 * time.Millisecond}
	defer func() { dismissRetries = old }()
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "st"))
	log := filepath.Join(dir, "helper.log")
	count := filepath.Join(dir, "count")
	helper := filepath.Join(dir, "assistant-read")
	pkexec := filepath.Join(dir, "pkexec")
	basalt := filepath.Join(dir, "basalt")
	// The first dismiss fails (busy), the second works.
	_ = os.WriteFile(helper, []byte("#!/bin/sh\necho \"$*\" >>"+log+"\nif [ \"$1\" = dismiss ]; then\n  if [ -e "+count+" ]; then exit 0; fi\n  : >"+count+"\n  echo busy >&2; exit 1\nfi\nexec "+basalt+" \"$@\"\n"), 0o755)
	_ = os.WriteFile(pkexec, []byte("#!/bin/sh\nexec \"$@\"\n"), 0o755)
	_ = os.WriteFile(basalt, []byte("#!/bin/sh\ncase \"$*\" in\n  \"show p-a1b2c3 --json\") echo '{\"id\":\"p-a1b2c3\",\"title\":\"take a snapshot of the system now: x\",\"status\":\"pending\",\"actions\":[{\"kind\":\"snapshot.create\",\"params\":{\"description\":\"x\"}}]}' ;;\n  \"show p-a1b2c3\") echo '(without a prompt: sudo basalt apply p-a1b2c3 --yes --confirm 0a1b2c3d)' ;;\nesac\n"), 0o755)
	c.Assistant = &assistant.Bridge{Basalt: basalt, Helper: helper, Pkexec: pkexec}
	ch, cancel := c.Subscribe()
	defer cancel()
	c.setSettingsPID(os.Getpid())
	go func() {
		for ev := range ch {
			if ev.Event == "settings-confirm" {
				r := ev.Data.(*settingsReq)
				_ = c.settingsConfirmed(r.ID, false, nil)
			}
		}
	}()
	if _, err := c.settingsConfirm(context.Background(), "assistant", "p-a1b2c3", ""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if b, _ := os.ReadFile(log); strings.Count(string(b), "dismiss p-a1b2c3") >= 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, _ := os.ReadFile(log)
	t.Errorf("not tried again: %s", b)
}
