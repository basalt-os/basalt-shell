package niri

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// ShortcutsPath is the managed include with the person's key shortcuts
// (Settings, Keyboard, Shortcuts): basalt-shortcuts.kdl next to the theme
// include; the shipped config.kdl includes it and basalt-session copies
// the shipped defaults there when it does not exist. niri reloads it live.
func (a *Adapter) ShortcutsPath() string {
	return filepath.Join(filepath.Dir(a.StylePath), "basalt-shortcuts.kdl")
}

var (
	reBindKeys = regexp.MustCompile(`^[A-Za-z0-9_+]{1,64}$`)
	reBindArg  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// NiriKeys writes a combination in niri's words (it reads Super, Ctrl,
// Alt and Shift and XKB key names, letters in capitals as in its config).
func NiriKeys(keys string) string {
	parts := strings.Split(keys, "+")
	last := parts[len(parts)-1]
	switch {
	case len(last) == 1:
		parts[len(parts)-1] = strings.ToUpper(last)
	case last == "comma":
		parts[len(parts)-1] = "Comma"
	}
	return strings.Join(parts, "+")
}

// ShortcutsKDL renders the include.
func ShortcutsKDL(list []compositor.KeyBinding) (string, error) {
	var b strings.Builder
	b.WriteString("// Managed by basalt-shell (Settings, Keyboard, Shortcuts): rewritten when they change.\n")
	b.WriteString("// Your own bindings go in local.kdl.\n")
	b.WriteString("binds {\n")
	for _, k := range list {
		if !reBindKeys.MatchString(k.Keys) || len(k.Command) == 0 {
			return "", fmt.Errorf("niri: refusing the binding %q", k.Keys)
		}
		args := make([]string, len(k.Command))
		for i, a := range k.Command {
			if !reBindArg.MatchString(a) {
				return "", fmt.Errorf("niri: refusing the command argument %q", a)
			}
			args[i] = kdlString(a)
		}
		fmt.Fprintf(&b, "    %s repeat=false { spawn %s; }\n", NiriKeys(k.Keys), strings.Join(args, " "))
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// SetShortcuts rewrites the include; niri applies it at once.
func (a *Adapter) SetShortcuts(_ context.Context, list []compositor.KeyBinding) error {
	body, err := ShortcutsKDL(list)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	path := a.ShortcutsPath()
	if old, err := os.ReadFile(path); err == nil && string(old) == body {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
