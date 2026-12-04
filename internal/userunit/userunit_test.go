package userunit

import (
	"strings"
	"testing"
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
