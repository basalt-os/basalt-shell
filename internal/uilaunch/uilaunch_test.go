package uilaunch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
		got, err := LockName(c.rt, c.disp, "basalt-shell-ui")
		if err != nil || got != c.want {
			t.Errorf("LockName(%q, %q) = %q, %v; want %q", c.rt, c.disp, got, err, c.want)
		}
	}
	if _, err := LockName("", "wayland-1", "basalt-shell-ui"); err == nil {
		t.Error("no runtime directory accepted")
	}
	if _, err := LockName("/run/user/1000", "", "basalt-shell-ui"); err == nil {
		t.Error("no display accepted")
	}
}

// A second lock on the same display is refused; another display (a
// headless session next to the desktop) or another program is not.
func TestLockDisplayOncePerDisplay(t *testing.T) {
	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	if err := LockDisplay("basalt-shell-ui", false); err != nil {
		t.Fatal(err)
	}
	// flock locks belong to the open file description: a second open in
	// this process conflicts like another process would.
	err := LockDisplay("basalt-shell-ui", false)
	var busy ErrBusy
	if !errors.As(err, &busy) || busy.Display != "wayland-1" {
		t.Fatalf("second lock: %v", err)
	}
	if err := LockDisplay("basalt-settings", true); err != nil {
		t.Fatalf("another program: %v", err)
	}
	err = LockDisplay("basalt-settings", true)
	if !errors.As(err, &busy) || busy.PID != os.Getpid() {
		t.Fatalf("second Settings lock: %v (want the holder's pid %d)", err, os.Getpid())
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-2")
	if err := LockDisplay("basalt-shell-ui", false); err != nil {
		t.Fatalf("another display: %v", err)
	}
	// Another process sees the lock too (flock(1) exits 1 when busy).
	if p, err := exec.LookPath("flock"); err == nil {
		out, err := exec.Command(p, "-n", filepath.Join(rt, "basalt-shell-ui.wayland-1.lock"), "true").CombinedOutput()
		if err == nil {
			t.Fatalf("another process took the lock: %s", strings.TrimSpace(string(out)))
		}
	}
	b, _ := os.ReadFile(filepath.Join(rt, "basalt-settings.wayland-1.lock"))
	if strings.TrimSpace(string(b)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("Settings lock holds %q", b)
	}
}

func TestWatchEnv(t *testing.T) {
	t.Setenv("BASALT_SHELL_DEV", "")
	if WatchEnv(false) != "BASALT_SHELL_WATCH=0" || WatchEnv(true) != "BASALT_SHELL_WATCH=1" {
		t.Fatal("watch follows the tree")
	}
	t.Setenv("BASALT_SHELL_DEV", "1")
	if WatchEnv(false) != "BASALT_SHELL_WATCH=1" {
		t.Fatal("BASALT_SHELL_DEV=1 keeps watching")
	}
}

func TestClean(t *testing.T) {
	got := Clean([]string{"BASALT_SHELL_WATCH=1", "HOME=/h", "BASALT_APP=settings", "BASALT_SETTINGS_PAGE=x",
		"LD_PRELOAD=/x.so", "QS_CONFIG_PATH=/x", "QML2_IMPORT_PATH=/x", "WAYLAND_DISPLAY=wayland-1"})
	if len(got) != 2 || got[0] != "HOME=/h" || got[1] != "WAYLAND_DISPLAY=wayland-1" {
		t.Fatalf("Clean kept %v", got)
	}
}

// The graphics and audio libraries' own search paths do not reach the
// UI's domains; a plain GL vendor name does (PRIME offload).
func TestCleanLibraryPaths(t *testing.T) {
	in := []string{"LIBGL_DRIVERS_PATH=/tmp/x", "LIBGL_DRIVERS_DIR=/tmp/x", "GBM_BACKENDS_PATH=/tmp/x",
		"__EGL_VENDOR_LIBRARY_FILENAMES=/tmp/x.json", "__EGL_VENDOR_LIBRARY_DIRS=/tmp", "SPA_PLUGIN_DIR=/tmp/x",
		"PIPEWIRE_MODULE_DIR=/tmp/x", "GIO_MODULE_DIR=/tmp/x", "VK_ICD_FILENAMES=/tmp/x.json", "VK_LAYER_PATH=/tmp",
		"__GLX_VENDOR_LIBRARY_NAME=../../tmp/evil", "QML_DISABLE_DISK_CACHE=0", "XDG_RUNTIME_DIR=/run/user/1000"}
	got := Clean(in)
	if len(got) != 1 || got[0] != "XDG_RUNTIME_DIR=/run/user/1000" {
		t.Fatalf("Clean kept %v", got)
	}
	got = Clean([]string{"__GLX_VENDOR_LIBRARY_NAME=nvidia", "__NV_PRIME_RENDER_OFFLOAD=1"})
	if len(got) != 2 {
		t.Fatalf("Clean dropped the PRIME vendor: %v", got)
	}
}
