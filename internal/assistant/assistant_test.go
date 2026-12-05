package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadArgsDrivers(t *testing.T) {
	ok := [][]string{
		{"drivers", "--json", "--cached"}, {"drivers", "license", "nvidia"},
		{"drivers", "rollback", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--consent", "preview-builds-1", "--json", "--cached"},
		{"drivers", "install", "nvidia", "compute", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--consent", "preview-builds-1", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--json", "--cached"},
		{"drivers", "install", "nvidia", "display", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--json", "--cached"},
		{"drivers", "remove", "nvidia", "--json", "--cached"}, {"drivers", "mok", "--json", "--cached"}, {"drivers", "progress", "--json"},
		{"status"}, {"why", "nginx.service"},
	}
	for _, a := range ok {
		if err := readArgs(a); err != nil {
			t.Errorf("%v refused: %v", a, err)
		}
	}
	bad := [][]string{
		{"drivers", "install", "nvidia"},                       // text output: not for the shell
		{"drivers", "install", "nvidia", "--json", "--cached"}, // always with the license the page showed
		{"drivers", "install", "nvidia", "compute", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--consent", "preview-builds-1", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--consent", "yes", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--consent", "preview-builds-1", "--consent", "preview-builds-1", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--apply", "--json"}, // never apply from here
		{"drivers", "install", "amdgpu", "--json"},
		{"drivers", "install", "nvidia", "all", "--json"},
		{"drivers", "rollback", "--apply"},
		{"drivers", "license", "other"},
		{"drivers", "--yes"},
		{"drivers", "install", "nvidia", "--license", "yes", "--json", "--cached"},
		{"drivers", "install", "nvidia", "--license", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "--apply", "--json", "--cached"},
		{"drivers", "mok", "--json"}, {"drivers", "mok", "--apply", "--json", "--cached"},
		{"drivers", "remove", "everything", "--json", "--cached"}, {"drivers", "progress"},
		{"snapshots", "rollback", "3"},
		{"apply", "p-123456"},
	}
	for _, a := range bad {
		if err := readArgs(a); err == nil {
			t.Errorf("%v accepted", a)
		}
	}
}

// The read helper and the bridge agree: a fake `basalt` and a fake pkexec
// show what the bridge runs for the Additional drivers page.
func TestDriversBridge(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	basalt := filepath.Join(dir, "basalt")
	script := `#!/bin/sh
echo "$*" >>` + log + `
case "$*" in
  "drivers --json --cached") echo '{"recommendation":{"action":"install"}}' ;;
  "drivers install nvidia --license c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad --consent preview-builds-1 --json --cached") echo '{"id":"p-a1b2c3","stored":true}' ;;
  "drivers install nvidia --license c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad --json --cached") echo '{"id":"p-a1b2c3","stored":true}' ;;
  "drivers mok --json --cached") echo '{"id":"p-a1b2c3","stored":true,"one_time_password":"48219037","check":"5e1f0a9c3b"}' ;;
  "drivers progress --json") echo '{"running":true,"proposal":"p-a1b2c3","kind":"driver.install","step":3,"steps":7,"what":"x","key":"definition"}' ;;
  "drivers rollback --json --cached") echo '{"id":"p-d4e5f6","stored":false}' ;;
  "show p-a1b2c3 --json") echo '{"id":"p-a1b2c3","title":"install the NVIDIA driver","status":"pending"}' ;;
  "show p-a1b2c3") echo "Apply it:   sudo basalt apply p-a1b2c3"; echo "  (without a prompt: sudo basalt apply p-a1b2c3 --yes --confirm 0a1b2c3d)" ;;
esac
`
	if err := os.WriteFile(basalt, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	b := &Bridge{Basalt: basalt, Helper: filepath.Join(dir, "missing")}
	fakeUnits(t, dir)
	ctx := context.Background()
	raw, err := b.Drivers(ctx)
	if got, _ := os.ReadFile(filepath.Join(dir, "systemctl.log")); !strings.Contains(string(got), "start --no-block basalt-drivers-refresh.service") {
		t.Errorf("the refresh unit was not started: %s", got)
	}
	if err != nil || !strings.Contains(string(raw), `"install"`) {
		t.Fatalf("drivers: %v %s", err, raw)
	}
	if _, err := b.DriversPropose(ctx, "", "", ""); err == nil {
		t.Fatal("an install without the license accepted")
	}
	p, err := b.DriversPropose(ctx, "", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "")
	if err != nil || p.ID != "p-a1b2c3" || p.Code != "0a1b2c3d" {
		t.Fatalf("propose with the license: %v %+v", err, p)
	}
	if p, err := b.DriversPropose(ctx, "", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "preview-builds-1"); err != nil || p.ID != "p-a1b2c3" {
		t.Fatalf("propose with the consent to preview builds: %v %+v", err, p)
	}
	if _, err := b.DriversPropose(ctx, "", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", "anything"); err == nil {
		t.Fatal("an unknown consent accepted")
	}
	mp, otp, check, err := b.DriversMOK(ctx)
	if err != nil || mp.ID != "p-a1b2c3" || otp != "48219037" || check != "5e1f0a9c3b" {
		t.Fatalf("mok: %v %+v %q %q", err, mp, otp, check)
	}
	if pr, err := b.DriversProgress(ctx); err != nil || !strings.Contains(string(pr), `"key":"definition"`) {
		t.Fatalf("progress: %v %s", err, pr)
	}
	if _, err := b.DriversRollback(ctx); err == nil {
		t.Error("a proposal that was not stored must be an error")
	}
	if _, err := b.DriversPropose(ctx, "everything", "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad", ""); err == nil {
		t.Error("bad variant accepted")
	}
}

// An assistant older than `basalt drivers` (0.9.0 answers `unknown
// command "drivers"`) is ErrDriversUnsupported, which the page shows as
// "coming soon"; any other failure stays an error.
func TestDriversOldAssistant(t *testing.T) {
	dir := t.TempDir()
	basalt := filepath.Join(dir, "basalt")
	script := "#!/bin/sh\necho 'basalt: unknown command \"drivers\" (basalt help)' >&2\nexit 2\n"
	if err := os.WriteFile(basalt, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	b := &Bridge{Basalt: basalt, Helper: filepath.Join(dir, "missing")}
	fakeUnits(t, dir)
	if _, err := b.Drivers(context.Background()); !errors.Is(err, ErrDriversUnsupported) {
		t.Fatalf("old assistant: %v", err)
	}
	if err := os.WriteFile(basalt, []byte("#!/bin/sh\necho 'basalt: cannot read the state' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Drivers(context.Background()); err == nil || errors.Is(err, ErrDriversUnsupported) {
		t.Fatalf("other failure: %v", err)
	}
}

// A person who is not an administrator is never asked for a password by
// the background refresh of the proposals: Pending does not run pkexec
// for them (zero setup: no password prompt at login).
func TestPendingWithoutAdmin(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	pk := filepath.Join(dir, "pkexec")
	basalt := filepath.Join(dir, "basalt")
	helper := filepath.Join(dir, "assistant-read")
	for p, body := range map[string]string{
		pk:     "#!/bin/sh\necho \"pkexec $*\" >>" + log + "\necho '[{\"id\":\"p-root00\"}]'\n",
		basalt: "#!/bin/sh\necho \"basalt $*\" >>" + log + "\necho '[]'\n",
		helper: "#!/bin/sh\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b := &Bridge{Basalt: basalt, Helper: helper, Pkexec: pk}
	ps, err := b.Pending(context.Background())
	if err != nil || len(ps) != 0 {
		t.Fatalf("not an administrator: %v %v", ps, err)
	}
	if got, _ := os.ReadFile(log); strings.Contains(string(got), "pkexec") {
		t.Errorf("pkexec ran for a person who is not an administrator: %s", got)
	}
	b.Admin = true
	ps, err = b.Pending(context.Background())
	if err != nil || len(ps) != 1 || ps[0].ID != "p-root00" {
		t.Fatalf("administrator: %v %v", ps, err)
	}
}

// fakeUnits installs the assistant's units in a temporary directory and a
// systemctl that logs what it is asked.
func fakeUnits(t *testing.T, dir string) {
	t.Helper()
	units := filepath.Join(dir, "units")
	_ = os.MkdirAll(units, 0o755)
	for _, u := range []string{"basalt-drivers-refresh.service", "basalt-updates-check.service", "basalt-apply@.service", "basalt-offline-reboot.service"} {
		_ = os.WriteFile(filepath.Join(units, u), nil, 0o644)
	}
	sc := filepath.Join(dir, "systemctl")
	_ = os.WriteFile(sc, []byte("#!/bin/sh\necho \"$*\" >>"+filepath.Join(dir, "systemctl.log")+"\necho inactive\n"), 0o755)
	oldDirs, oldBin, oldGrace := unitDirs, systemctlBin, unitGrace
	unitDirs, systemctlBin, unitGrace = []string{units}, sc, 0
	t.Cleanup(func() { unitDirs, systemctlBin, unitGrace = oldDirs, oldBin, oldGrace })
}

// Without the refresh unit (an assistant older than 0.12.1) the page says
// that driver installation is coming soon.
func TestDriversWithoutRefreshUnit(t *testing.T) {
	old := unitDirs
	unitDirs = []string{t.TempDir()}
	defer func() { unitDirs = old }()
	b := &Bridge{Basalt: "/bin/true"}
	if _, err := b.Drivers(context.Background()); !errors.Is(err, ErrDriversUnsupported) {
		t.Fatal(err)
	}
}

func TestReportOnly(t *testing.T) {
	var ps []Proposal
	raw := `[{"id":"p-8bd6c8","title":"SELinux blocked x","actions":null},
		{"id":"p-000001","title":"fix","actions":[{"kind":"unit.restart","params":{"unit":"a.service"}}]},
		{"id":"p-000002","title":"hint","hints":[{"actions":[],"reason":"r"}]}]`
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		t.Fatal(err)
	}
	ps = markReports(ps)
	if !ps[0].ReportOnly || ps[1].ReportOnly || ps[2].ReportOnly {
		t.Errorf("report_only: %v %v %v", ps[0].ReportOnly, ps[1].ReportOnly, ps[2].ReportOnly)
	}
}

// The assistant's translated title, when it sends one, is the title the
// desktop shows; without it the English title stays.
func TestTitleLocal(t *testing.T) {
	var ps []Proposal
	raw := `[{"id":"p-000001","title":"turn the basalt-tools channel off","title_local":"desligar o canal basalt-tools"},
		{"id":"p-000002","title":"restart nginx.service"},
		{"id":"p-000003","title":"install 3 updates (2 MB to download)","title_local":"  "}]`
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		t.Fatal(err)
	}
	ps = markReports(ps)
	for i, want := range []string{"desligar o canal basalt-tools", "restart nginx.service", "install 3 updates (2 MB to download)"} {
		if ps[i].Title != want {
			t.Errorf("%s: title %q, want %q", ps[i].ID, ps[i].Title, want)
		}
	}
}

func TestSecurityArgs(t *testing.T) {
	for _, ok := range [][]string{{"security", "audit"}, {"security", "accept", "encryption"}, {"security", "review", "tpm"}, {"security", "risks", "--json"}} {
		if err := readArgs(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range [][]string{{"security", "accept", "selinux"}, {"security", "audit", "--apply"}, {"security", "accept", "encryption", "x"}} {
		if err := readArgs(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
