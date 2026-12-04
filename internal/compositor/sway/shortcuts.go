package sway

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// ShortcutsFile is the person's key shortcuts (Settings, Keyboard,
// Shortcuts) for sway: the shipped config includes
// ~/.config/basalt-shell/shortcuts/*.conf, and basalt-session copies the
// shipped defaults there when the file does not exist yet.
func ShortcutsFile() string {
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "basalt-shell", "shortcuts", "sway.conf")
}

var (
	reBindKeys = regexp.MustCompile(`^[A-Za-z0-9_+]{1,64}$`)
	reBindArg  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// SwayKeys writes a combination in sway's words: Mod4 for Super, Mod1 for
// Alt, letters in lower case.
func SwayKeys(keys string) string {
	parts := strings.Split(keys, "+")
	for i, p := range parts {
		last := i == len(parts)-1
		switch {
		case !last && p == "Super":
			parts[i] = "Mod4"
		case !last && p == "Alt":
			parts[i] = "Mod1"
		case last && len(p) == 1:
			parts[i] = strings.ToLower(p)
		case last && p == "Space":
			parts[i] = "space"
		}
	}
	return strings.Join(parts, "+")
}

// shortcutLine is one bindsym line, or an error for keys or a command
// that could break out of it. --no-warn: a shortcut the person chose for
// a key the shell's config also binds replaces that binding without sway's
// "Overwriting binding" warning (its error bar at every login).
func shortcutLine(b compositor.KeyBinding) (string, error) {
	if !reBindKeys.MatchString(b.Keys) || len(b.Command) == 0 {
		return "", fmt.Errorf("sway: refusing the binding %q", b.Keys)
	}
	for _, a := range b.Command {
		if !reBindArg.MatchString(a) {
			return "", fmt.Errorf("sway: refusing the command argument %q", a)
		}
	}
	return "bindsym --no-warn " + SwayKeys(b.Keys) + " exec " + strings.Join(b.Command, " "), nil
}

// ShortcutsConf renders the include.
func ShortcutsConf(list []compositor.KeyBinding) (string, error) {
	var b strings.Builder
	b.WriteString("# Managed by basalt-shell (Settings, Keyboard, Shortcuts): rewritten when they change.\n")
	b.WriteString("# Your own bindings go in ~/.config/basalt-shell/sway.d/.\n")
	for _, k := range list {
		l, err := shortcutLine(k)
		if err != nil {
			return "", err
		}
		b.WriteString(l + "\n")
	}
	return b.String(), nil
}

// boundKeys reads the keys of the bindsym lines of a managed include.
func boundKeys(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var keys []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 2 || fs[0] != "bindsym" {
			continue
		}
		// The keys come after the flags (--no-warn).
		i := 1
		for i < len(fs) && strings.HasPrefix(fs[i], "--") {
			i++
		}
		if i < len(fs) && reBindKeys.MatchString(fs[i]) {
			keys = append(keys, fs[i])
		}
	}
	return keys
}

// SetShortcuts binds the shortcuts in the running session (the previous
// ones, as the include has them, are unbound first) and rewrites the
// include for the next session.
func (a *Adapter) SetShortcuts(_ context.Context, list []compositor.KeyBinding) error {
	body, err := ShortcutsConf(list)
	if err != nil {
		return err
	}
	path := ShortcutsFile()
	for _, k := range boundKeys(path) {
		// A key that is not bound (the session started before the file
		// existed) is not an error.
		_ = a.run("unbindsym " + k)
	}
	for _, k := range list {
		l, _ := shortcutLine(k)
		if err := a.run(l); err != nil {
			return err
		}
	}
	return writeFile(path, body)
}
