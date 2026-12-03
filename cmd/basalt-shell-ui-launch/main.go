// Command basalt-shell-ui-launch starts the shell UI (Quickshell with the
// shell's QML). It is the only entry point of the SELinux domain
// basalt_shell_ui_t, the one domain the daemon lets confirm requests, so
// it pins what runs there: Quickshell from the system, the QML installed
// next to this program, and an environment without variables that would
// load other code (plugin and import paths, preloads).
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// dropped are variables that make Qt, QML or the loader read code from
// elsewhere. The kernel already marks a domain transition AT_SECURE (the
// loader ignores LD_PRELOAD and friends); Qt does not look at that flag.
var dropped = []string{
	"QT_PLUGIN_PATH", "QML_IMPORT_PATH", "QML2_IMPORT_PATH", "QT_QPA_PLATFORM_PLUGIN_PATH",
	"QT_QUICK_CONTROLS_STYLE_PATH", "QML_DISK_CACHE_PATH", "QT_QML_GENERATE_QMLLS_INI",
	"BASALT_SHELL_QML", "BASALT_SHELL_WATCH", "GCONV_PATH", "GIO_EXTRA_MODULES", "GTK_PATH", "PYTHONPATH",
}

func clean(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		drop := strings.HasPrefix(k, "LD_") || strings.HasPrefix(k, "QS_")
		for _, d := range dropped {
			if k == d {
				drop = true
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// qmlDir finds the shell's QML: installed next to this program
// (PREFIX/libexec/basalt-shell -> PREFIX/share/basalt-shell/qml), or the
// source tree of a development build (build/ -> shell/): dev reports it.
func qmlDir() (dir string, dev bool, err error) {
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

// watchEnv is the variable shell.qml reads to keep Quickshell's file
// watching (reload on change) on: only for a development tree or with
// BASALT_SHELL_DEV=1. An installed shell never reloads its QML by itself:
// dnf replaces it under a running session, and a new UI must not start
// next to the old daemon (basalt-shell-ui restart starts both).
func watchEnv(dev bool) string {
	if dev || os.Getenv("BASALT_SHELL_DEV") == "1" {
		return "BASALT_SHELL_WATCH=1"
	}
	return "BASALT_SHELL_WATCH=0"
}

func quickshell() (string, error) {
	for _, p := range []string{"/usr/bin/quickshell", "/usr/bin/qs"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	// Development installs (a container, a prefix): from PATH.
	if p, err := exec.LookPath("quickshell"); err == nil {
		return p, nil
	}
	return exec.LookPath("qs")
}

func main() {
	qml, dev, err := qmlDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch:", err)
		os.Exit(1)
	}
	qs, err := quickshell()
	if err != nil {
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch: quickshell is not installed")
		os.Exit(1)
	}
	// One shell UI per Wayland display: a second start (from a terminal,
	// or the session's start line run twice) would draw a second panel
	// and dock. The lock is held by Quickshell itself (the descriptor
	// stays open across exec) and goes with it.
	if err := lockDisplay(); err != nil {
		var busy errBusy
		if errors.As(err, &busy) {
			fmt.Fprintf(os.Stderr, "basalt-shell-ui: the shell is already running on this display (%s). To restart it: basalt-shell-ui restart\n", busy.display)
			os.Exit(exitRunning)
		}
		// No runtime directory or another failure: start anyway (a shell
		// without the check is better than none).
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch: single instance check:", err)
	}
	argv := []string{qs, "-p", qml}
	if err := syscall.Exec(qs, argv, append(clean(os.Environ()), watchEnv(dev))); err != nil {
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch:", err)
		os.Exit(1)
	}
}
