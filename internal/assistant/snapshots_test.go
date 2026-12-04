package assistant

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotsArgs(t *testing.T) {
	ok := [][]string{
		{"snapshots"}, {"snapshots", "--json"},
		{"snapshots", "page", "--json", "--cached"},
		{"snapshots", "changes", "12", "--json", "--cached"},
		{"snapshots", "changes", "12", "--files", "--json", "--cached"},
		{"snapshots", "propose", "rollback", "12", "--json"},
		{"snapshots", "propose", "delete", "12,13", "--json"},
		{"snapshots", "propose", "cleanup", "--expect", "2,3,7", "--json"},
		{"snapshots", "propose", "create", "--description-hex", "616e746573", "--json"},
	}
	for _, a := range ok {
		if err := readArgs(a); err != nil {
			t.Errorf("%v refused: %v", a, err)
		}
	}
	bad := [][]string{
		{"snapshots", "page"}, {"snapshots", "page", "--json"}, // only the cached report: no btrfs or rpm here
		{"snapshots", "changes", "12", "--json"},
		{"snapshots", "changes", "012", "--json", "--cached"},
		{"snapshots", "diff", "12"}, {"snapshots", "rollback", "12"},
		{"snapshots", "propose", "rollback", "12;reboot", "--json"},
		{"snapshots", "propose", "rollback", "-1", "--json"},
		{"snapshots", "propose", "delete", "12,,13", "--json"},
		{"snapshots", "propose", "delete", "all", "--json"},
		{"snapshots", "propose", "cleanup", "--json"},
		{"snapshots", "propose", "create", "--description-hex", "zz", "--json"},
		{"snapshots", "propose", "create", "--description", "x", "--json"},
		{"snapshots", "propose", "rollback", "12", "--json", "--yes"},
	}
	for _, a := range bad {
		if err := readArgs(a); err == nil {
			t.Errorf("%v accepted", a)
		}
	}
	// The command bar reaches only the list.
	if got := Understood("Understood as: basalt snapshots"); len(got) != 1 {
		t.Errorf("list: %v", got)
	}
	if got := Understood("Understood as: basalt snapshots propose rollback 12 --json"); got != nil {
		t.Errorf("a rollback from words: %v", got)
	}
}

func TestSnapshotArgs(t *testing.T) {
	if a, err := SnapshotArgs(SnapshotRequest{Op: "create", Description: "Antes da configuração"}); err != nil ||
		strings.Join(a, " ") != "snapshots propose create --description-hex 416e74657320646120636f6e666967757261c3a7c3a36f --json" {
		t.Errorf("%v %v", a, err)
	}
	if a, err := SnapshotArgs(SnapshotRequest{Op: "delete", Snapshots: []int{3, 2}}); err != nil || strings.Join(a, " ") != "snapshots propose delete 3,2 --json" {
		t.Errorf("%v %v", a, err)
	}
	if a, err := SnapshotArgs(SnapshotRequest{Op: "cleanup", Snapshots: []int{2, 3}}); err != nil || strings.Join(a, " ") != "snapshots propose cleanup --expect 2,3 --json" {
		t.Errorf("%v %v", a, err)
	}
	for _, r := range []SnapshotRequest{
		{Op: "rollback"}, {Op: "rollback", Snapshot: -4}, {Op: "delete"}, {Op: "delete", Snapshots: []int{0}},
		{Op: "cleanup"}, {Op: "create", Description: "-rf"}, {Op: "create", Description: "a\nb"},
		{Op: "create", Description: strings.Repeat("x", 81)}, {Op: "create", Description: "$(id)"}, {Op: "everything"},
	} {
		if a, err := SnapshotArgs(r); err == nil {
			t.Errorf("%+v accepted: %v", r, a)
		}
	}
}

func TestSnapshotsBridge(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	basalt := filepath.Join(dir, "basalt")
	script := `#!/bin/sh
echo "$*" >>` + log + `
case "$*" in
  "snapshots page --json --cached") echo '{"version":1,"available":true,"entries":[]}' ;;
  "snapshots changes 7 --json --cached") echo '{"snapshot":7,"packages":{"added":["foo"]}}' ;;
  "snapshots propose rollback 7 --json") echo '{"id":"p-a1b2c3","stored":true}' ;;
  "show p-a1b2c3 --json") echo '{"id":"p-a1b2c3","title":"roll back to snapshot 7","status":"pending"}' ;;
  "show p-a1b2c3") echo "  (without a prompt: sudo basalt apply p-a1b2c3 --yes --confirm 0a1b2c3d)" ;;
esac
`
	if err := os.WriteFile(basalt, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	b := &Bridge{Basalt: basalt, Helper: filepath.Join(dir, "missing")}
	fakeUnits(t, dir)
	ctx := context.Background()
	if _, err := b.SnapshotsPage(ctx); !errors.Is(err, ErrSnapshotsUnsupported) {
		t.Fatalf("without the report unit: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "units", "basalt-snapshots-report@.service"), nil, 0o644)
	if raw, err := b.SnapshotsPage(ctx); err != nil || !strings.Contains(string(raw), `"available":true`) {
		t.Fatalf("page: %v %s", err, raw)
	}
	if err := b.SnapshotsRefresh(ctx); err != nil {
		t.Fatal(err)
	}
	if raw, err := b.SnapshotChanges(ctx, 7, false); err != nil || !strings.Contains(string(raw), "foo") {
		t.Fatalf("changes: %v %s", err, raw)
	}
	sc, _ := os.ReadFile(filepath.Join(dir, "systemctl.log"))
	for _, u := range []string{"start --no-block basalt-snapshots-report@list.service", "start --no-block basalt-snapshots-report@packages-7.service"} {
		if !strings.Contains(string(sc), u) {
			t.Errorf("%q not started: %s", u, sc)
		}
	}
	p, err := b.SnapshotsPropose(ctx, SnapshotRequest{Op: "rollback", Snapshot: 7})
	if err != nil || p.ID != "p-a1b2c3" || p.Code != "0a1b2c3d" {
		t.Fatalf("propose: %v %+v", err, p)
	}
}

// The read helper itself: run with a fake basalt, it passes exactly the
// Snapshots forms and refuses the rest.
func TestReadHelperSnapshotsForms(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	dir := t.TempDir()
	src, err := os.ReadFile("../../libexec/assistant-read")
	if err != nil {
		t.Fatal(err)
	}
	// The same script with PATH pointing at a fake basalt first.
	helper := filepath.Join(dir, "assistant-read")
	s := strings.Replace(string(src), "PATH=/usr/sbin:/usr/bin", "PATH="+dir+":/usr/sbin:/usr/bin", 1)
	if err := os.WriteFile(helper, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "basalt"), []byte("#!/bin/sh\necho ran \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) bool {
		out, err := exec.Command(helper, args...).CombinedOutput()
		return err == nil && strings.HasPrefix(string(out), "ran snapshots")
	}
	for _, a := range [][]string{
		{"snapshots", "--json"}, {"snapshots", "page", "--json", "--cached"},
		{"snapshots", "changes", "12", "--json", "--cached"}, {"snapshots", "changes", "12", "--files", "--json", "--cached"},
		{"snapshots", "propose", "rollback", "12", "--json"}, {"snapshots", "propose", "delete", "12,13", "--json"},
		{"snapshots", "propose", "cleanup", "--expect", "2,3", "--json"},
		{"snapshots", "propose", "create", "--description-hex", "616e746573", "--json"},
	} {
		if !run(a...) {
			t.Errorf("helper refused %v", a)
		}
	}
	// dismiss: closes a proposal the person declined, and nothing else.
	if out, err := exec.Command(helper, "dismiss", "p-a1b2c3").CombinedOutput(); err != nil || !strings.Contains(string(out), "ran ignore p-a1b2c3 --reason") {
		t.Errorf("dismiss: %v %s", err, out)
	}
	for _, a := range [][]string{{"dismiss", "p-a1b2c3", "--yes"}, {"dismiss", "x"}, {"dismiss"}} {
		if out, err := exec.Command(helper, a...).CombinedOutput(); err == nil {
			t.Errorf("helper passed %v: %s", a, out)
		}
	}
	for _, a := range [][]string{
		{"snapshots", "page", "--json"}, {"snapshots", "rollback", "12"}, {"snapshots", "diff", "12"},
		{"snapshots", "propose", "rollback", "12", "--json", "--yes"}, {"snapshots", "propose", "rollback", "12 13", "--json"},
		{"snapshots", "propose", "delete", "1,a", "--json"}, {"snapshots", "propose", "create", "--description-hex", "41", "--yes"},
		{"snapshots", "propose", "create", "--description-hex", "ZZ", "--json"}, {"status", "rollback"},
	} {
		if run(a...) {
			t.Errorf("helper passed %v", a)
		}
	}
}

// "Measure space" is the assistant's space report unit; nothing else is
// accepted as an instance.
func TestSnapshotsMeasureUnit(t *testing.T) {
	if u, err := snapshotsReportUnit("space"); err != nil || u != "basalt-snapshots-report@space.service" {
		t.Errorf("%q %v", u, err)
	}
	for _, bad := range []string{"spaces", "space-1", "../space"} {
		if _, err := snapshotsReportUnit(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
