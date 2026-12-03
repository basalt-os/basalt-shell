package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLockName(t *testing.T) {
	cases := []struct{ rt, disp, want string }{
		{"/run/user/1000", "wayland-1", "/run/user/1000/basalt-shell-ui.wayland-1.lock"},
		{"/run/user/1000", "/run/user/1000/wayland-2", "/run/user/1000/basalt-shell-ui.wayland-2.lock"},
		{"/run/user/1000", "/tmp/x/wl", "/run/user/1000/basalt-shell-ui._tmp_x_wl.lock"},
	}
	for _, c := range cases {
		got, err := lockName(c.rt, c.disp)
		if err != nil || got != c.want {
			t.Errorf("lockName(%q, %q) = %q, %v; want %q", c.rt, c.disp, got, err, c.want)
		}
	}
	if _, err := lockName("", "wayland-1"); err == nil {
		t.Error("no runtime directory accepted")
	}
	if _, err := lockName("/run/user/1000", ""); err == nil {
		t.Error("no display accepted")
	}
}

// A second lock on the same display is refused; another display (a
// headless session next to the desktop) is not.
func TestLockDisplayOncePerDisplay(t *testing.T) {
	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	if err := lockDisplay(); err != nil {
		t.Fatal(err)
	}
	// flock locks belong to the open file description: a second open in
	// this process conflicts like another process would.
	err := lockDisplay()
	var busy errBusy
	if !errors.As(err, &busy) || busy.display != "wayland-1" {
		t.Fatalf("second lock: %v", err)
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-2")
	if err := lockDisplay(); err != nil {
		t.Fatalf("another display: %v", err)
	}
	// Another process sees the lock too (flock(1) exits 1 when busy).
	if p, err := exec.LookPath("flock"); err == nil {
		out, err := exec.Command(p, "-n", filepath.Join(rt, "basalt-shell-ui.wayland-1.lock"), "true").CombinedOutput()
		if err == nil {
			t.Fatalf("another process took the lock: %s", strings.TrimSpace(string(out)))
		}
	}
}

func TestWatchEnv(t *testing.T) {
	t.Setenv("BASALT_SHELL_DEV", "")
	if watchEnv(false) != "BASALT_SHELL_WATCH=0" || watchEnv(true) != "BASALT_SHELL_WATCH=1" {
		t.Fatal("watch follows the tree")
	}
	t.Setenv("BASALT_SHELL_DEV", "1")
	if watchEnv(false) != "BASALT_SHELL_WATCH=1" {
		t.Fatal("BASALT_SHELL_DEV=1 keeps watching")
	}
	if got := clean([]string{"BASALT_SHELL_WATCH=1", "HOME=/h"}); len(got) != 1 || got[0] != "HOME=/h" {
		t.Fatalf("clean kept %v", got)
	}
}
