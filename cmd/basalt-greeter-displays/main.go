// Command basalt-greeter-displays keeps one display layout for the login
// screen (/var/lib/basalt-greeter/displays.json). The desktop shell's
// daemon runs it through pkexec when a person who administers the
// computer keeps a layout in Settings, Displays (polkit action
// org.openbasalt.shell.greeter-displays: administrators of the active
// local session, no password; nobody else). It reads one request on its
// standard input (a layout and the display for the login card, at most
// 16 KiB, unknown fields refused), checks it, merges it into the file and
// writes the file anew. It takes no arguments and runs no other program.
//
// SELinux: basalt_greeter_displays_t (selinux/basalt_greeter.te), which
// may write only that directory.
package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/basalt-os/basalt-shell/internal/display"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "basalt-greeter-displays:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 1 {
		return fmt.Errorf("takes no arguments (the layout comes on standard input)")
	}
	path := display.SystemPath
	if os.Geteuid() != 0 {
		// Tests only: as an ordinary user the copy goes where they say.
		p := os.Getenv("BASALT_GREETER_DISPLAYS_PATH")
		if p == "" {
			return fmt.Errorf("must run as root (through pkexec)")
		}
		path = p
	}
	req, err := display.ReadSystemRequest(os.Stdin)
	if err != nil {
		return err
	}
	f, err := display.LoadSystem(path)
	if err != nil {
		// A copy that cannot be read is replaced.
		f = display.SystemFile{Version: 1}
	}
	if f.Has(req) {
		return nil
	}
	f.Put(req)
	if err := display.SaveSystem(path, f); err != nil {
		return err
	}
	who := os.Getenv("PKEXEC_UID")
	if _, err := strconv.Atoi(who); err != nil {
		who = strconv.Itoa(os.Getuid())
	}
	fmt.Fprintf(os.Stderr, "basalt-greeter-displays: kept the login screen's layout of %d displays (for uid %s)\n", len(req.Layout.Displays), who)
	return nil
}
