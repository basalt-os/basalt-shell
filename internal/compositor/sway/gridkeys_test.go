package sway

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The window grid's Super+Ctrl keys: the managed include, and the running
// session's bindings only when they change what sway loaded (a person's
// own binding of those keys is never unbound at a daemon start).
func TestGridLetterKeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "sway.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f := &fakeSway{}
	go f.serve(t, l)
	a := New(p)
	ctx := context.Background()
	cmds := func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return append([]string(nil), f.cmds...)
	}
	// Off, as the session loaded it: no command.
	if err := a.SetGridLetterKeys(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(cmds()) != 0 {
		t.Fatalf("commands at start: %v", cmds())
	}
	b, _ := os.ReadFile(GridLettersFile())
	if strings.Contains(string(b), "bindsym") {
		t.Fatalf("include when off: %s", b)
	}
	// Turned on: written and bound at once, quoted.
	if err := a.SetGridLetterKeys(ctx, true); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(GridLettersFile())
	if !strings.Contains(string(b), `bindsym --no-warn Mod4+Ctrl+j mode basalt-grid, exec basalt-shell-ui ipc call shell grid 1`) ||
		!strings.Contains(string(b), "bindsym --no-warn Mod4+Ctrl+m exec basalt-shell-ui ipc call shell grid 0\n") {
		t.Fatalf("include when on: %s", b)
	}
	got := strings.Join(cmds(), "\n")
	if !strings.Contains(got, `bindsym --no-warn Mod4+Ctrl+j "mode basalt-grid, exec basalt-shell-ui ipc call shell grid 1"`) || len(cmds()) != len(gridLetters) {
		t.Fatalf("bindings: %s", got)
	}
	// Again on: nothing more.
	n := len(cmds())
	_ = a.SetGridLetterKeys(ctx, true)
	if len(cmds()) != n {
		t.Fatalf("bound twice: %v", cmds()[n:])
	}
	// Off: unbound.
	_ = a.SetGridLetterKeys(ctx, false)
	if c := cmds()[n:]; len(c) != len(gridLetters) || c[0] != "unbindsym Mod4+Ctrl+7" {
		t.Fatalf("unbind: %v", c)
	}

	// A daemon starting where the include already has them on: nothing
	// to bind (sway loaded them).
	_ = os.WriteFile(GridLettersFile(), []byte(GridLettersConf(true)), 0o644)
	b2 := New(p)
	m := len(cmds())
	if err := b2.SetGridLetterKeys(ctx, true); err != nil || len(cmds()) != m {
		t.Fatalf("start with them on: %v %v", err, cmds()[m:])
	}
}
