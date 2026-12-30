// Package uilaunch holds what the launchers of the shell's Quickshell
// programs share: basalt-shell-ui-launch (the shell UI, SELinux domain
// basalt_shell_ui_t) and basalt-settings-launch (Settings,
// basalt_settings_t). Each launcher is the only entry point of its
// domain, so it pins what runs there: Quickshell from the system, the QML
// installed next to the launcher, and an environment without variables
// that would load other code (plugin and import paths, preloads).
package uilaunch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// dropped are variables that make Qt, QML or the loader read code from
// elsewhere. The kernel already marks a domain transition AT_SECURE (the
// loader ignores LD_PRELOAD and friends); Qt does not look at that flag.
// BASALT_APP and BASALT_SETTINGS_PAGE are set by the launchers only (the
// QML reads them to know which program it is and where to start).
//
// The graphics and audio libraries the UI loads read paths of their own:
// Mesa's loader (LIBGL_DRIVERS_PATH, LIBGL_DRIVERS_DIR, GBM_BACKENDS_PATH)
// and libglvnd (__EGL_VENDOR_LIBRARY_FILENAMES and _DIRS) check only that
// the process is not setuid, and PipeWire reads SPA_PLUGIN_DIR and
// PIPEWIRE_MODULE_DIR with getenv: all of them would load a library from
// any directory into the UI's domain, so they go. GLib (GIO_MODULE_DIR)
// and the Vulkan loader (VK_*) honor AT_SECURE already; they go too, as
// a second guard. Without them every library uses the system's own
// directories, where Mesa's, NVIDIA's and PipeWire's files are installed.
var dropped = []string{
	"QT_PLUGIN_PATH", "QML_IMPORT_PATH", "QML2_IMPORT_PATH", "QT_QPA_PLATFORM_PLUGIN_PATH",
	"QT_QUICK_CONTROLS_STYLE_PATH", "QML_DISK_CACHE_PATH", "QT_QML_GENERATE_QMLLS_INI",
	"BASALT_SHELL_QML", "BASALT_SHELL_WATCH", "GCONV_PATH", "GIO_EXTRA_MODULES", "GTK_PATH", "PYTHONPATH",
	"BASALT_APP", "BASALT_SETTINGS_PAGE",
	"LIBGL_DRIVERS_PATH", "LIBGL_DRIVERS_DIR", "GBM_BACKENDS_PATH",
	"__EGL_VENDOR_LIBRARY_FILENAMES", "__EGL_VENDOR_LIBRARY_DIRS",
	"SPA_PLUGIN_DIR", "SPA_SUPPORT_LIB", "PIPEWIRE_MODULE_DIR", "GIO_MODULE_DIR",
	"VK_ICD_FILENAMES", "VK_DRIVER_FILES", "VK_ADD_DRIVER_FILES", "VK_LAYER_PATH", "VK_ADD_LAYER_PATH",
	"VK_INSTANCE_LAYERS", "VK_LOADER_LAYERS_ENABLE",
	"QML_DISABLE_DISK_CACHE",
}

// NoDiskCache turns Qt's QML disk cache off for the UI's domains, as
// defence in depth: compiled QML kept in the home directory would be code
// that any program of the person can write and these domains would run.
// Quickshell wrote no QML disk cache in the lab (only Qt's GPU pipeline
// cache); the variable keeps it so if a later Quickshell or Qt starts
// writing one.
const NoDiskCache = "QML_DISABLE_DISK_CACHE=1"

// SettingsAppID names Settings' window after its desktop entry
// (org.basalt.Settings.desktop), for a Quickshell that reads QS_APP_ID
// (0.3 and later). Quickshell 0.2.1 ignores it and names every window
// org.quickshell; the dock then tells Settings apart by its unit
// (internal/dock). Clean drops every QS_ variable the launcher inherits,
// so this is the only one Settings gets.
const SettingsAppID = "QS_APP_ID=org.basalt.Settings"

// vendorName: the GL vendor libglvnd loads by name (libGLX_NAME.so.0 from
// the system's library path); a PRIME setup sets it to nvidia. Only a
// plain name is kept: a name with a slash would be a path.
var vendorName = map[string]bool{"__GLX_VENDOR_LIBRARY_NAME": true}

// Clean returns env without the variables that would load other code.
func Clean(env []string) []string {
	var out []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		drop := strings.HasPrefix(k, "LD_") || strings.HasPrefix(k, "QS_")
		for _, d := range dropped {
			if k == d {
				drop = true
			}
		}
		if vendorName[k] && !plainName(v) {
			drop = true
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// plainName: letters, digits, '_' and '-' only.
func plainName(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// QMLDir finds the shell's QML: installed next to the running program
// (PREFIX/libexec/basalt-shell -> PREFIX/share/basalt-shell/qml), or the
// source tree of a development build (build/ -> shell/): dev reports it.
func QMLDir() (dir string, dev bool, err error) {
	exe, err := os.Executable()
	if err != nil {
		return "", false, err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	for _, rel := range []string{"../../share/basalt-shell/qml", "../share/basalt-shell/qml", "../../shell", "../shell"} {
		d := filepath.Clean(filepath.Join(filepath.Dir(exe), rel))
		if st, err := os.Stat(filepath.Join(d, "shell.qml")); err == nil && st.Mode().IsRegular() {
			return d, filepath.Base(d) == "shell", nil
		}
	}
	return "", false, fmt.Errorf("shell QML not found next to %s", exe)
}

// WatchEnv is the variable the QML reads to keep Quickshell's file
// watching (reload on change) on: only for a development tree or with
// BASALT_SHELL_DEV=1. An installed shell never reloads its QML by itself:
// dnf replaces it under a running session, and a new UI must not start
// next to the old daemon (basalt-shell-ui restart starts both).
func WatchEnv(dev bool) string {
	if dev || os.Getenv("BASALT_SHELL_DEV") == "1" {
		return "BASALT_SHELL_WATCH=1"
	}
	return "BASALT_SHELL_WATCH=0"
}

// Quickshell is the system's Quickshell.
func Quickshell() (string, error) {
	for _, p := range []string{"/usr/bin/quickshell", "/usr/bin/qs"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	// Development installs (a container, a prefix): from PATH.
	if p, err := host.LookPath("quickshell"); err == nil {
		return p, nil
	}
	return host.LookPath("qs")
}

// ErrBusy: another process holds this display's lock.
type ErrBusy struct {
	Display string
	// PID is the holder's process, when it wrote it (0: unknown).
	PID int
}

func (e ErrBusy) Error() string { return "already running on " + e.Display }

// LockName is the lock file of one program on a Wayland display, in the
// runtime directory: one per display, so a headless session (its own
// sway, its own display) runs next to a desktop session of the same user.
func LockName(runtimeDir, display, program string) (string, error) {
	if runtimeDir == "" {
		return "", errors.New("XDG_RUNTIME_DIR is not set")
	}
	if display == "" {
		return "", errors.New("WAYLAND_DISPLAY is not set")
	}
	// WAYLAND_DISPLAY is a name in the runtime directory or an absolute
	// path: keep it one file name.
	name := strings.NewReplacer("/", "_", "\x00", "_").Replace(strings.TrimPrefix(filepath.Clean(display), runtimeDir+"/"))
	return filepath.Join(runtimeDir, program+"."+name+".lock"), nil
}

// LockDisplay takes this display's lock for program and keeps the
// descriptor open (without close-on-exec), so Quickshell, which replaces
// the launcher, holds it for as long as it runs. With writePID the lock
// file then holds this process's id (the same after exec): a second
// launch finds the running program by it.
func LockDisplay(program string, writePID bool) error {
	disp := os.Getenv("WAYLAND_DISPLAY")
	path, err := LockName(os.Getenv("XDG_RUNTIME_DIR"), disp, program)
	if err != nil {
		return err
	}
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_CREAT|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		syscall.Close(fd)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrBusy{Display: disp, PID: readPID(path)}
		}
		return fmt.Errorf("lock %s: %w", path, err)
	}
	// syscall.Open does not set O_CLOEXEC; make sure anyway.
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0); e != 0 {
		syscall.Close(fd)
		return fmt.Errorf("keep %s open: %v", path, e)
	}
	if writePID {
		_ = syscall.Ftruncate(fd, 0)
		_, _ = syscall.Pwrite(fd, []byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	return nil
}

func readPID(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
