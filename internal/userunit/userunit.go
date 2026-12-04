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
	"crypto/rand"
	"encoding/hex"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// SystemdRun is the systemd-run program.
const SystemdRun = "/usr/bin/systemd-run"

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
func Argv(s Spec, argv []string) []string {
	unit := "basalt-" + strings.Trim(reUnitChar.ReplaceAllString(s.Name, "_"), "_") + "-" + suffix() + ".service"
	max := s.MaxSeconds
	if max <= 0 {
		max = 60
	}
	out := []string{SystemdRun,
		"--user", "--quiet", "--collect", "--wait", "--pipe",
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
		return append(out, argv...)
	}
	out = append(out, "--", Env, "-i")
	out = append(out, s.Env...)
	return append(out, argv...)
}

func suffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
