package shell

import (
	"context"
	"fmt"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/agentio"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/shortcuts"
)

// Where an agent's synthetic input may go. A control session lets an
// agent type and click as the person, outside its own SELinux domain, its
// egress allowlist and the approval gate. Terminals and the system's own
// tools would turn that into anything the person can do (a shell command,
// a cached sudo, a change of the agent's own permissions), so input is
// refused while one of them has the keyboard focus or lies under the
// pointer target. The check fails closed: when the focused window cannot
// be identified (no window has the focus, the compositor does not answer,
// the window does not name its app), input is refused too.

// inputBlockedApps are app ids (compared in lower case) that never receive
// an agent's synthetic input: terminals, and tools that change the system,
// its security settings or the agents' own permissions.
var inputBlockedApps = map[string]bool{
	// Terminals.
	"foot": true, "footclient": true, "org.codeberg.dnkl.foot": true,
	"kitty": true, "alacritty": true, "org.alacritty.alacritty": true,
	"org.wezfurlong.wezterm": true, "com.mitchellh.ghostty": true,
	"org.gnome.ptyxis": true, "app.devsuite.ptyxis": true, "ptyxis": true,
	"org.gnome.console": true, "kgx": true, "org.gnome.terminal": true, "gnome-terminal-server": true,
	"org.kde.konsole": true, "konsole": true, "xterm": true, "uxterm": true, "urxvt": true,
	"tilix": true, "com.gexperts.tilix": true, "terminator": true, "xfce4-terminal": true,
	"st": true, "st-256color": true, "cotty": true, "org.openbasalt.cotty": true,
	// The desktop's and the system's settings (they hold the agents' permissions).
	// The shell's own windows (Settings, a program of its own, and any other
	// window of the shell UI) are Quickshell's: their app id is Quickshell's
	// (also caught by the word "shell" below; named here so it stays so).
	"org.quickshell": true, "quickshell": true,
	"org.basalt.settings": true, "gnome-control-center": true, "org.gnome.settings": true,
	"org.kde.systemsettings": true, "systemsettings": true,
	// Firewall, disks, packages, virtual machines, the installer.
	"firewall-config": true, "org.fedoraproject.firewallconfig": true,
	"gparted": true, "org.gnome.disks": true, "gnome-disks": true,
	"org.gnome.software": true, "virt-manager": true, "basalt-installer": true,
	// Password managers and key stores.
	"org.keepassxc.keepassxc": true, "keepassxc": true, "1password": true, "bitwarden": true,
	"com.bitwarden.desktop": true, "org.gnome.seahorse.application": true, "seahorse": true,
}

// inputBlockedWords catch terminals and administration tools that are not
// in the list by name (an app id or X11 class that contains one of them).
var inputBlockedWords = []string{"term", "console", "konsole", "shell", "sudo", "polkit", "pkexec", "root"}

// inputBlockedApp reports why an app id may not receive an agent's input,
// or "" when it may.
func inputBlockedApp(appID string) string {
	id := strings.ToLower(strings.TrimSpace(appID))
	if id == "" {
		return "a window that does not name its app"
	}
	if inputBlockedApps[id] {
		return fmt.Sprintf("%s (a terminal or a system tool)", appID)
	}
	for _, w := range inputBlockedWords {
		if strings.Contains(id, w) {
			return fmt.Sprintf("%s (a terminal or a system tool)", appID)
		}
	}
	return ""
}

// noFocus: no window has the keyboard focus (a layer surface of the
// shell holds it, or nothing does).
const noFocus = "no app window has the keyboard focus"

// inputTargetRefused reports why the agent's next input step may not run
// where it would land, or "" when it may: the focused window, and for
// pointer steps with a position every window under that position on a
// visible workspace.
func (c *Core) inputTargetRefused(ctx context.Context, in InputRequest) string {
	wins, err := c.Comp.Windows(ctx)
	if err != nil {
		return "the focused window cannot be identified (" + err.Error() + ")"
	}
	var focused *compositor.Window
	for i := range wins {
		if wins[i].Focused {
			focused = &wins[i]
			break
		}
	}
	if focused == nil {
		return noFocus
	}
	if why := inputBlockedApp(focused.AppID); why != "" {
		return "the focused window is " + why
	}
	if in.X == nil || in.Y == nil || (in.Kind != "move" && in.Kind != "click" && in.Kind != "scroll") {
		return ""
	}
	// Windows on a hidden workspace or minimized are not under the
	// pointer. Without the workspace list every window counts.
	visible := map[string]bool{}
	spaces, werr := c.Comp.Workspaces(ctx)
	for _, s := range spaces {
		if s.Visible || s.Focused {
			visible[s.ID] = true
		}
	}
	x, y := *in.X, *in.Y
	for _, w := range wins {
		if w.State == "minimized" || (werr == nil && !visible[w.Workspace]) {
			continue
		}
		r := w.Rect
		if x < r.X || y < r.Y || x >= r.X+r.W || y >= r.Y+r.H {
			continue
		}
		if why := inputBlockedApp(w.AppID); why != "" {
			return fmt.Sprintf("the pointer would land on %s", why)
		}
	}
	return ""
}

// typeSegments splits text into the pieces typed one at a time: line
// breaks and tabs alone (Return and Tab may move the focus or open a
// window), the rest in runs of at most typeChunk characters, so the focus
// is checked again often while a long text is typed.
func typeSegments(text string) []string {
	var segs []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			segs = append(segs, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range text {
		if r == '\n' || r == '\r' || r == '\t' {
			flush()
			segs = append(segs, string(r))
			continue
		}
		cur = append(cur, r)
		if len(cur) == typeChunk {
			flush()
		}
	}
	flush()
	return segs
}

// shellKeys are the compositor's key bindings (config/sway/config,
// config/niri/config.kdl) that start something an agent may not do
// directly, by what they do: an agent's synthetic input never presses
// them. The screenshot keys (Print and the person's own shortcuts) are
// refused by shotKey. inputguard_test.go keeps this list and the shipped
// configs in step.
var shellKeys = map[string]string{
	// Push to talk: the microphone (sway binds press and release, niri a
	// toggle).
	"Super+V": "the voice key",
	// The dictation waiting on the voice card: typed into the focused
	// field (the person's text_insert), dropped, or sent to the assistant
	// instead.
	"Super+Shift+Return":    "the dictation keys",
	"Super+Shift+BackSpace": "the dictation keys",
	"Super+Shift+A":         "the dictation keys",
	// The command bar: what is typed there is the person's request.
	"Super+A": "the command bar key",
	// The lock screen and the power menu (log out, restart, power off).
	"Super+L":       "the lock key",
	"Super+Shift+E": "the power menu key",
}

// shellKey reports why an agent may not press combo ("" when it may).
func shellKey(combo string) string {
	mods, key, err := agentio.ParseCombo(combo)
	if err != nil {
		return ""
	}
	parsed, err := shortcuts.Parse(strings.Join(append(append([]string(nil), mods...), key), "+"))
	if err != nil || parsed.Key == "" {
		return ""
	}
	return shellKeys[parsed.String()]
}
