package userunit

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

func TestArgv(t *testing.T) {
	got := Argv(Spec{Name: "vpn auth/dialog", Description: "d", Env: []string{"PATH=/usr/bin", "HOME=/home/p"}, MaxSeconds: 90},
		[]string{"/usr/libexec/nm-openvpn-auth-dialog", "-u", "uuid"})
	line := strings.Join(got, " ")
	if got[0] != SystemdRun {
		t.Fatalf("not systemd-run: %v", got)
	}
	for _, want := range []string{"--user", "--wait", "--pipe", "--collect", "--service-type exec", "RuntimeMaxSec=90",
		"-- /usr/bin/env -i PATH=/usr/bin HOME=/home/p /usr/libexec/nm-openvpn-auth-dialog -u uuid"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q missing: %s", want, line)
		}
	}
	// A transient service, never a scope (a scope runs the program as the
	// caller's child, in the caller's domain).
	if strings.Contains(line, "--scope") {
		t.Fatalf("a scope: %s", line)
	}
	unit := got[indexOf(got, "--unit")+1]
	if !strings.HasPrefix(unit, "basalt-vpn_auth_dialog-") || !strings.HasSuffix(unit, ".service") {
		t.Fatalf("unit %q", unit)
	}
	// Without Env: the manager's environment plus SetEnv.
	got = Argv(Spec{Name: "vpn-import", SetEnv: []string{"LC_ALL=C"}}, []string{"nmcli", "connection", "import"})
	line = strings.Join(got, " ")
	if !strings.Contains(line, "--setenv LC_ALL=C -- nmcli connection import") || strings.Contains(line, Env) || !strings.Contains(line, "RuntimeMaxSec=60") {
		t.Fatalf("import: %s", line)
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// The program gets its arguments exactly: systemd-run is told not to
// expand $VAR and ${VAR} in them (it does by default since systemd 254).
func TestArgvNoExpansion(t *testing.T) {
	weird := []string{"/usr/bin/nmcli", "connection", "import", "type", "openvpn", "file", "/home/p/My $HOME ${XDG_RUNTIME_DIR} $$ 100% %h\nx.ovpn"}
	got := Argv(Spec{Name: "vpn-import", Description: "VPN file import for the Basalt shell"}, weird)
	i := indexOf(got, "--")
	if i < 0 || indexOf(got, "--expand-environment=no") < 0 || indexOf(got, "--expand-environment=no") > i {
		t.Fatalf("no --expand-environment=no before the command: %v", got)
	}
	if strings.Join(got[i+1:], "\x00") != strings.Join(weird, "\x00") {
		t.Fatalf("arguments changed: %q", got[i+1:])
	}
	// The unit's name is made of safe characters whatever the spec says.
	u := UnitName(Argv(Spec{Name: "a $b %c\nd"}, []string{"/x"}))
	if strings.ContainsAny(u, "$% \n") || !strings.HasPrefix(u, "basalt-a__b__c_d-") {
		t.Fatalf("unit %q", u)
	}
}

// When the caller gives up (its context ends), the unit is stopped, not
// only systemd-run, and Wait returns even while something still holds
// the program's pipe.
func TestCommandStopsUnitOnCancel(t *testing.T) {
	var stopped []string
	old := stopUnit
	stopUnit = func(unit string) { stopped = append(stopped, unit) }
	defer func() { stopUnit = old }()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := Command(ctx, true, Spec{Name: "vpn-import"}, []string{"/usr/bin/true"})
	unit := UnitName(cmd.Args)
	if cmd.Args[0] != SystemdRun || unit == "" || cmd.Cancel == nil || cmd.WaitDelay == 0 {
		t.Fatalf("command %v", cmd.Args)
	}
	// Stand in for systemd-run: a program whose child keeps the output
	// pipe open after it is killed (as the unit's program would).
	// (internal/host refused the machine's systemd-run: Err is cleared
	// for the stand-in.)
	cmd.Path, cmd.Args, cmd.Err = "/bin/sh", []string{"/bin/sh", "-c", "sleep 30 & sleep 30"}, nil
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	cancel()
	_ = cmd.Wait()
	if d := time.Since(start); d > stopWait+3*time.Second {
		t.Fatalf("Wait returned after %s", d)
	}
	if len(stopped) != 1 || stopped[0] != unit {
		t.Fatalf("stopped %v, want %s", stopped, unit)
	}
	// Without a user manager: a child of the caller, still bounded.
	cmd = Command(context.Background(), false, Spec{Name: "x"}, []string{"/usr/bin/nmcli", "a"})
	if cmd.Args[0] != "/usr/bin/nmcli" || cmd.WaitDelay == 0 {
		t.Fatalf("fallback %v", cmd.Args)
	}
}

// With a real systemd user manager (the lab VM: BASALT_LIVE_SYSTEMD_RUN=1,
// as the person, in their session): the program gets exactly the
// arguments it was given, with $, ${...}, $$, %, spaces and a newline in
// them, and a description with % and $ in it is taken as it is.
func TestLiveSystemdRun(t *testing.T) {
	if os.Getenv("BASALT_LIVE_SYSTEMD_RUN") != "1" {
		t.Skip("set BASALT_LIVE_SYSTEMD_RUN=1 in a session with a systemd user manager")
	}
	host.Live(t)
	if !Available() {
		t.Fatal("no systemd user manager")
	}
	args := []string{"/home/p/My VPN $HOME.ovpn", "${XDG_RUNTIME_DIR}", "$$", "a $X b", "100% %h %u %n %%", "line\nbreak", "Work$$VPN"}
	cmd := Command(context.Background(), true, Spec{Name: "live-probe", Description: "Basalt probe 100% $HOME", MaxSeconds: 30},
		append([]string{"/usr/bin/printf", `%s\0`}, args...))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if strings.Join(got, "|") != strings.Join(args, "|") {
		t.Fatalf("the program got %q, want %q", got, args)
	}
	t.Logf("the program got its %d arguments exactly", len(got))
}
