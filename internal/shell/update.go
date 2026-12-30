package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The shell upgraded under a running session: dnf replaces the daemon,
// the QML and this file while the old daemon and UI keep running. The UI
// does not reload its QML by itself (shell.qml turns Quickshell's file
// watching off), so the old pair keeps working together; the daemon
// notices the new installation and the UI shows one notice, "Basalt shell
// was updated. Restart the shell to finish", with a button that runs
// basalt-shell-ui restart. A UI and a daemon of different versions (one
// restarted alone) are reported the same way.

// Update reasons.
const (
	// UpdateDaemonReplaced: this daemon's program was replaced on disk.
	UpdateDaemonReplaced = "daemon-replaced"
	// UpdateInstalled: the installed shell is another version.
	UpdateInstalled = "installed"
	// UpdateUIVersion: the UI connected is another version.
	UpdateUIVersion = "ui-version"
)

type updateState struct {
	mu   sync.Mutex
	ui   string
	last []byte
}

// devVersion reports a version that is not a release (a development
// build): it never asks for a restart.
func devVersion(v string) bool {
	v = strings.TrimSpace(v)
	return v == "" || v == "dev" || strings.HasSuffix(v, "-dev")
}

// UpdateCheck decides whether the session runs a shell older than the
// one installed, or a UI and a daemon of different versions: daemon is
// this daemon's version, ui the version the UI said in its hello ("" for
// a UI that did not say), installed the version of the installed files
// ("" when unknown), replaced whether this daemon's program file was
// replaced on disk.
func UpdateCheck(daemon, ui, installed string, replaced bool) (bool, string) {
	daemon, ui, installed = strings.TrimSpace(daemon), strings.TrimSpace(ui), strings.TrimSpace(installed)
	if !devVersion(daemon) && !devVersion(installed) && installed != daemon {
		return true, UpdateInstalled
	}
	if !devVersion(daemon) && !devVersion(ui) && ui != daemon {
		return true, UpdateUIVersion
	}
	if replaced && !devVersion(daemon) {
		return true, UpdateDaemonReplaced
	}
	return false, ""
}

// selfExe is the link to this program; tests replace it.
var selfExe = func() (string, error) { return os.Readlink("/proc/self/exe") }

// exeReplaced reports this program's file deleted or replaced on disk
// (the kernel marks the link " (deleted)" when rpm renamed a new file
// over it).
func exeReplaced() bool {
	p, err := selfExe()
	return err == nil && strings.HasSuffix(p, " (deleted)")
}

// versionFiles are where the installed shell writes its version (make
// install): next to the daemon's data, then the usual prefixes.
func versionFiles() []string {
	var out []string
	if d := os.Getenv("BASALT_SHELL_DATA"); d != "" {
		out = append(out, filepath.Join(d, "version"))
	}
	if p, err := selfExe(); err == nil {
		p = strings.TrimSuffix(p, " (deleted)")
		out = append(out, filepath.Join(filepath.Dir(p), "..", "share", "basalt-shell", "version"))
	}
	return append(out, systemVersionFiles...)
}

// systemVersionFiles are the usual prefixes' version files (tests point
// them at a directory of their own).
var systemVersionFiles = []string{"/usr/share/basalt-shell/version", "/usr/local/share/basalt-shell/version"}

// installedVersion reads the installed shell's version ("" if unknown).
func installedVersion() string {
	for _, f := range versionFiles() {
		if b, err := os.ReadFile(f); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

// UpdateState is what the UI shows: pending asks for a restart.
func (c *Core) UpdateState() map[string]any {
	c.update.mu.Lock()
	ui := c.update.ui
	c.update.mu.Unlock()
	installed := installedVersion()
	pending, reason := UpdateCheck(Version, ui, installed, exeReplaced())
	return map[string]any{"pending": pending, "reason": reason, "daemon": Version, "ui": ui, "installed": installed}
}

// SetUIVersion records the version the shell UI said in its hello.
func (c *Core) SetUIVersion(v string) {
	if len(v) > 64 {
		v = v[:64]
	}
	c.update.mu.Lock()
	c.update.ui = strings.TrimSpace(v)
	c.update.mu.Unlock()
	c.updatePublish()
}

// updatePublish sends the update state to the UI when it changed.
func (c *Core) updatePublish() {
	st := c.UpdateState()
	b, _ := json.Marshal(st)
	c.update.mu.Lock()
	same := string(b) == string(c.update.last)
	c.update.last = b
	c.update.mu.Unlock()
	if !same {
		c.Broadcast("update", st)
	}
}

// WatchUpdate looks for a new installation every few seconds (a stat and
// a small read; dnf gives no event to a user session).
func (c *Core) WatchUpdate(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.updatePublish()
		}
	}
}
