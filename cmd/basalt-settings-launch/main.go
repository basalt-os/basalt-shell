// Command basalt-settings-launch starts Settings: Quickshell with the
// shell's QML and settings.qml as its root, a normal window that ends the
// program when it closes. It is the only entry point of the SELinux
// domain basalt_settings_t (the daemon's settings role: the person's own
// settings changes, never a confirmation), so it pins what runs there as
// the shell UI's launcher does (internal/uilaunch).
//
//	basalt-settings-launch [PAGE]
//
// One Settings per Wayland display: when it already runs, the running
// one goes to PAGE (Quickshell's IPC, settings open PAGE) and this
// command ends.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"

	"github.com/basalt-os/basalt-shell/internal/uilaunch"
)

// rePage is a page name (shell/Settings.qml's ids).
var rePage = regexp.MustCompile(`^[a-z]{1,24}$`)

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "basalt-settings: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	page := ""
	if len(os.Args) > 1 {
		page = os.Args[1]
	}
	if len(os.Args) > 2 || (page != "" && !rePage.MatchString(page)) {
		fmt.Fprintln(os.Stderr, "usage: basalt-settings [PAGE]")
		os.Exit(2)
	}
	qml, dev, err := uilaunch.QMLDir()
	if err != nil {
		fail("%v", err)
	}
	root := filepath.Join(qml, "settings.qml")
	if st, err := os.Stat(root); err != nil || !st.Mode().IsRegular() {
		fail("%s not found", root)
	}
	qs, err := uilaunch.Quickshell()
	if err != nil {
		fail("quickshell is not installed")
	}
	if err := uilaunch.LockDisplay("basalt-settings", true); err != nil {
		var busy uilaunch.ErrBusy
		if !errors.As(err, &busy) {
			// No runtime directory or another failure: start anyway.
			fmt.Fprintln(os.Stderr, "basalt-settings: single instance check:", err)
		} else {
			if busy.PID == 0 {
				fmt.Fprintln(os.Stderr, "basalt-settings: Settings is already open on this display")
				os.Exit(0)
			}
			// The running Settings goes to the page and asks for the focus.
			argv := []string{qs, "ipc", "--pid", strconv.Itoa(busy.PID), "call", "settings", "open", page}
			if err := syscall.Exec(qs, argv, uilaunch.Clean(os.Environ())); err != nil {
				fail("%v", err)
			}
		}
	}
	env := append(uilaunch.Clean(os.Environ()), uilaunch.WatchEnv(dev), uilaunch.NoDiskCache, "BASALT_APP=settings", uilaunch.SettingsAppID)
	if page != "" {
		env = append(env, "BASALT_SETTINGS_PAGE="+page)
	}
	argv := []string{qs, "-p", root}
	if err := syscall.Exec(qs, argv, env); err != nil {
		fail("%v", err)
	}
}
