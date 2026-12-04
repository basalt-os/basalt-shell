// Command basalt-shell-ui-launch starts the shell UI (Quickshell with the
// shell's QML). It is the only entry point of the SELinux domain
// basalt_shell_ui_t, the one domain the daemon lets confirm requests, so
// it pins what runs there (internal/uilaunch): Quickshell from the
// system, the QML installed next to this program, and an environment
// without variables that would load other code (plugin and import paths,
// preloads).
package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/basalt-os/basalt-shell/internal/uilaunch"
)

// exitRunning is the exit status of a start refused because the shell
// already runs on this display (the user unit does not restart on it).
const exitRunning = 3

func main() {
	qml, dev, err := uilaunch.QMLDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch:", err)
		os.Exit(1)
	}
	qs, err := uilaunch.Quickshell()
	if err != nil {
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch: quickshell is not installed")
		os.Exit(1)
	}
	// One shell UI per Wayland display: a second start (from a terminal,
	// or the session's start line run twice) would draw a second panel
	// and dock. The lock is held by Quickshell itself (the descriptor
	// stays open across exec) and goes with it.
	if err := uilaunch.LockDisplay("basalt-shell-ui", false); err != nil {
		var busy uilaunch.ErrBusy
		if errors.As(err, &busy) {
			fmt.Fprintf(os.Stderr, "basalt-shell-ui: the shell is already running on this display (%s). To restart it: basalt-shell-ui restart\n", busy.Display)
			os.Exit(exitRunning)
		}
		// No runtime directory or another failure: start anyway (a shell
		// without the check is better than none).
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch: single instance check:", err)
	}
	argv := []string{qs, "-p", qml}
	if err := syscall.Exec(qs, argv, append(uilaunch.Clean(os.Environ()), uilaunch.WatchEnv(dev), uilaunch.NoDiskCache)); err != nil {
		fmt.Fprintln(os.Stderr, "basalt-shell-ui-launch:", err)
		os.Exit(1)
	}
}
