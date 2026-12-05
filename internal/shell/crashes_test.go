package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/crashreport"
)

const testSwayDump = `Process 4242 (sway) of user 1000 dumped core.

Module libscenefx-0.5.so from rpm scenefx-0.5-1.fc44.x86_64
Stack trace of thread 4242:
#0  0x00007fa1ad09e7a4 linked_node_destroy (libscenefx-0.5.so + 0x107a4)
#1  0x00007fa1ad0a1d60 wlr_scene_blur_set_transparency_mask_source (libscenefx-0.5.so + 0x13d60)
#2  0x0000559e2ccfbbb7 output_configure_scene.part.0 (sway + 0x1ebb7)
`

// crashCore is a core whose journal holds n identical compositor crashes
// (and the person's private things in the logs), the store in a temp dir.
func crashCore(t *testing.T, n int) (*Core, *[]string) {
	c, _, dir := newCore(t)
	w := newCrashWatch(dir + "/reports")
	w.boot = "boot-a"
	w.z = crashreport.Sanitizer{User: "maria", Home: "/home/maria", Host: "maria-pc"}
	t0 := time.Now().Add(-time.Hour)
	var lines []string
	for i := 0; i < n; i++ {
		at := fmt.Sprint(t0.Add(time.Duration(i) * time.Minute).UnixMicro())
		b, _ := json.Marshal(map[string]string{"MESSAGE": testSwayDump, "COREDUMP_EXE": "/usr/bin/sway", "COREDUMP_UID": fmt.Sprint(w.jrnl.Who.UID),
			"COREDUMP_SIGNAL_NAME": "SIGSEGV", "COREDUMP_TIMESTAMP": at, "__REALTIME_TIMESTAMP": at, "_BOOT_ID": "b0",
			"COREDUMP_PACKAGE_NAME": "swayfx", "COREDUMP_PACKAGE_VERSION": "0.6-1.fc44"})
		lines = append(lines, string(b))
	}
	w.jrnl.Run = func(_ context.Context, args ...string) ([]byte, error) {
		for _, a := range args {
			if a == "MESSAGE_ID=fc2e22bc6ee647b6b90729ab34a250b1" {
				return []byte(strings.Join(lines, "\n")), nil
			}
			if a == "-u" {
				return []byte("2026/12/04 11:04:51 basalt-shelld: compositor style: sway: layer_effects \"basalt-panel\" reset: dial unix /run/user/1000/sway-ipc.sock: connect: connection refused\n" +
					"launching Firefox: Bank of maria - Inbox (maria@example.com)\n"), nil
			}
		}
		return nil, nil
	}
	c.Crashes = w
	var launched []string
	c.launchWith = func(_ context.Context, id string, argv []string) (string, error) {
		launched = append(launched, strings.Join(argv, " "))
		return "", nil
	}
	return c, &launched
}

// Three identical crashes are one notice with a count; the sheet's text
// is what Report sends (saved, on the clipboard, in the issue link); the
// same problem is not offered again, and the next notice says it was
// reported.
func TestCrashNoticeAndReport(t *testing.T) {
	c, launched := crashCore(t, 3)
	ch, cancel := c.Subscribe()
	defer cancel()
	c.CheckCrashes(context.Background())
	var notices []map[string]any
	for len(ch) > 0 {
		ev := <-ch
		if ev.Event == "notify" {
			notices = append(notices, ev.Data.(map[string]any))
		}
	}
	if len(notices) != 1 || notices[0]["crash"] == nil || !strings.Contains(fmt.Sprint(notices[0]["body"]), "3") {
		t.Fatalf("notices: %v", notices)
	}
	id := notices[0]["crash"].(string)
	ui := netSession(c, RoleUI)
	res, err := netCall(ui, "crash.preview", map[string]any{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	p := res.(CrashPreview)
	for _, bad := range []string{"maria", "Firefox", "Bank", "example.com", "/run/user/1000"} {
		if strings.Contains(p.Text, bad) || strings.Contains(p.URL, bad) {
			t.Errorf("%q in the report:\n%s", bad, p.Text)
		}
	}
	if p.Repo != crashreport.RepoOS || !strings.Contains(p.Text, "Times: 3") || !strings.Contains(p.Text, "linked_node_destroy") {
		t.Errorf("preview: %s\n%s", p.Repo, p.Text)
	}
	var copied string
	old := CopyText
	CopyText = func(_ context.Context, s string) error { copied = s; return nil }
	defer func() { CopyText = old }()
	res, err = netCall(ui, "crash.report", map[string]any{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	r := res.(CrashPreview)
	if copied != p.Text || len(*launched) != 1 || !strings.HasPrefix((*launched)[0], "xdg-open https://github.com/basalt-os/basalt-os/issues/new?") || r.Saved == "" {
		t.Errorf("report: copied=%v launched=%v saved=%q", copied == p.Text, *launched, r.Saved)
	}
	if _, err := netCall(ui, "crash.link", map[string]any{"id": id, "link": "https://example.org/x"}); err == nil {
		t.Error("a foreign link was accepted")
	}
	if _, err := netCall(ui, "crash.link", map[string]any{"id": id, "link": "https://github.com/basalt-os/basalt-os/issues/7"}); err != nil {
		t.Fatal(err)
	}
	// The next session: the same crash again.
	c2, _ := crashCore(t, 1)
	c2.Crashes.store = crashreport.Open(c.Crashes.store.Dir)
	c2.Crashes.boot = "boot-b"
	_ = c2.Crashes.store.SetChecked(time.Time{})
	ch2, cancel2 := c2.Subscribe()
	defer cancel2()
	c2.CheckCrashes(context.Background())
	got := ""
	for len(ch2) > 0 {
		ev := <-ch2
		if ev.Event == "notify" {
			d := ev.Data.(map[string]any)
			if d["crash"] != nil {
				t.Error("a reported problem was offered again")
			}
			got = fmt.Sprint(d["body"])
		}
	}
	if !strings.Contains(got, "issues/7") {
		t.Errorf("already reported notice: %q", got)
	}
}

// Agents cannot list, read or send reports, nor change the setting; the
// person's answers are hidden from agents' activity view.
func TestCrashAgentsRefused(t *testing.T) {
	c, launched := crashCore(t, 1)
	c.CheckCrashes(context.Background())
	id := c.CrashList()["reports"].([]CrashItem)[0].ID
	agent := netSession(c, RoleAgent)
	for _, op := range []string{"crash.list", "crash.preview", "crash.report", "crash.save", "crash.later", "crash.never", "crash.link", "crash.settings"} {
		if _, err := netCall(agent, op, map[string]any{"id": id, "enabled": false, "link": "https://github.com/basalt-os/basalt-os/issues/1"}); err == nil {
			t.Errorf("%s ran for an agent", op)
		}
	}
	if len(*launched) != 0 || !c.Crashes.store.Enabled() {
		t.Error("an agent changed something")
	}
	ui := netSession(c, RoleUI)
	if _, err := netCall(ui, "crash.never", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	for _, r := range c.Audit.Tail(0) {
		if r.Kind != actCrashReport {
			continue
		}
		if _, ok := agentView("agent:x#1", r); ok {
			t.Error("agents read a problem report record")
		}
	}
	// Right after agent input (a synthetic click), Report is refused.
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	if _, err := netCall(ui, "crash.report", map[string]any{"id": id}); err == nil || !strings.Contains(err.Error(), "agent input") {
		t.Errorf("report right after agent input: %v", err)
	}
}

// Turned off, crashes are not offered, not even later.
func TestCrashNoticeOff(t *testing.T) {
	c, _ := crashCore(t, 2)
	ui := netSession(c, RoleUI)
	if _, err := netCall(ui, "crash.settings", map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	c.CheckCrashes(context.Background())
	if n := len(c.CrashList()["reports"].([]CrashItem)); n != 0 {
		t.Errorf("%d reports while off", n)
	}
	_, _ = netCall(ui, "crash.settings", map[string]any{"enabled": true})
	c.CheckCrashes(context.Background())
	if n := len(c.CrashList()["reports"].([]CrashItem)); n != 0 {
		t.Errorf("crashes from while it was off offered: %d", n)
	}
}
