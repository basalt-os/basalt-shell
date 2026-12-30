// Package userunit runs a helper program as a transient service of the
// person's systemd user manager instead of as a child of the daemon.
//
// A child of basalt-shelld inherits its SELinux domain, basalt_shell_t,
// which the approval gate trusts as a relay (it may say on whose behalf it
// asks) and whose records the ledger attributes to the shell. Programs that
// parse what a person brings from outside (a VPN file, a VPN plugin's
// authentication dialog) run instead in the user manager's domain, the
// person's own (unconfined_t, or the login domain of a confined user), the
// way the shell starts applications (internal/shell Launch). A scope
// (systemd-run --scope) would not do: it executes the program as a child
// of the caller.
package userunit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// SystemdRun is the systemd-run program.
const SystemdRun = "/usr/bin/systemd-run"

// Systemctl stops a unit whose caller gave up on it.
const Systemctl = "/usr/bin/systemctl"

// Env is the env program that clears the environment inside the unit.
const Env = "/usr/bin/env"

var reUnitChar = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// Available reports whether a systemd user manager runs for this user and
// systemd-run is installed (not the case in containers or nested test
// sessions).
func Available() bool {
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		return false
	}
	if _, err := os.Stat(rt + "/systemd/private"); err != nil {
		return false
	}
	_, err := os.Stat(SystemdRun)
	return err == nil
}

// Spec is one helper run.
type Spec struct {
	// Name names the unit: basalt-<name>-<random>.service.
	Name string
	// Description is the unit's description.
	Description string
	// Env, when not nil, is the whole environment of the program (the
	// unit runs it through env -i); nil keeps the user manager's
	// environment, with SetEnv added.
	Env []string
	// SetEnv adds variables to the user manager's environment (Env nil).
	SetEnv []string
	// MaxSeconds bounds how long the unit may run (RuntimeMaxSec).
	MaxSeconds int
}

// Argv is the systemd-run command line that runs argv as a transient
// service, waiting for it and connecting its standard input, output and
// error to the caller's (so a pipe to and from the program works as for a
// child). Nothing secret may be in argv or the environment: both are
// visible in the unit's properties; secrets go through standard input.
//
// The program gets argv exactly: systemd-run (254 and later) expands
// $VAR and ${VAR} in the command's arguments unless told not to, which
// would turn a file named "a $HOME b.ovpn" into another path, or a
// connection named "Work$$VPN" into another name. Unit specifiers (%h,
// %u) are not expanded in a transient service's command line, and the
// unit's name and description come from fixed text (userunit_test.go,
// and the lab run in lab/network, check both with a real systemd-run).
func Argv(s Spec, argv []string) []string {
	_, out := build(s, argv)
	return out
}

// UnitName is the unit an Argv command line runs (its --unit).
func UnitName(argv []string) string {
	for i, a := range argv {
		if a == "--unit" && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

func build(s Spec, argv []string) (string, []string) {
	unit := "basalt-" + strings.Trim(reUnitChar.ReplaceAllString(s.Name, "_"), "_") + "-" + suffix() + ".service"
	max := s.MaxSeconds
	if max <= 0 {
		max = 60
	}
	out := []string{SystemdRun,
		"--user", "--quiet", "--collect", "--wait", "--pipe",
		"--expand-environment=no",
		"--unit", unit,
		"--service-type", "exec",
		"--property", "RuntimeMaxSec=" + strconv.Itoa(max),
		"--description", s.Description,
	}
	if s.Env == nil {
		for _, kv := range s.SetEnv {
			out = append(out, "--setenv", kv)
		}
		out = append(out, "--")
		return unit, append(out, argv...)
	}
	out = append(out, "--", Env, "-i")
	out = append(out, s.Env...)
	return unit, append(out, argv...)
}

// stopWait bounds how long Wait waits for the pipes after the program was
// stopped (a process that keeps the unit's pipe open must not hold the
// caller).
const stopWait = 5 * time.Second

// Command runs argv as a transient service of the user manager when
// asUnit (the caller's Available), else as a child of the caller (logged:
// the program then runs in the caller's domain). When ctx ends, the unit
// itself is stopped, not only systemd-run: the program would otherwise
// run on until RuntimeMaxSec with the caller's pipe in hand.
func Command(ctx context.Context, asUnit bool, s Spec, argv []string) *exec.Cmd {
	if !asUnit {
		log.Printf("userunit: no systemd user manager: running %s as a child of the daemon (%s)", argv[0], s.Name)
		cmd := host.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.WaitDelay = stopWait
		return cmd
	}
	unit, full := build(s, argv)
	cmd := host.CommandContext(ctx, full[0], full[1:]...)
	cmd.Cancel = func() error {
		stopUnit(unit)
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = stopWait
	return cmd
}

// stopUnit stops a unit of the user manager (it may be gone already).
var stopUnit = func(unit string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := host.CommandContext(ctx, Systemctl, "--user", "stop", "--no-block", unit).Run(); err != nil {
		log.Printf("userunit: stopping %s: %v", unit, err)
	}
}

func suffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
