package sway

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The window grid without a keypad: Super+Ctrl with 7 8 9, U I O, J K L
// (the keypad many laptops print on those keys) and M. They are off
// unless the person turns them on (Settings, Windows): Ctrl+J, K, L, U,
// I and O are everyday keys in editors, terminals and chat apps, and a
// Super key brushed while typing one of them moved the window and put the
// keyboard in the grid's mode. The keypad's keys stay in the shipped
// config; these live in a managed include the config loads before the
// person's own files (theirs win), written here and bound at once.

// gridLetters is each Super+Ctrl key and the grid key it sends.
var gridLetters = []struct{ Keys, Key string }{
	{"Mod4+Ctrl+7", "7"}, {"Mod4+Ctrl+8", "8"}, {"Mod4+Ctrl+9", "9"},
	{"Mod4+Ctrl+u", "4"}, {"Mod4+Ctrl+i", "5"}, {"Mod4+Ctrl+o", "6"},
	{"Mod4+Ctrl+j", "1"}, {"Mod4+Ctrl+k", "2"}, {"Mod4+Ctrl+l", "3"},
	{"Mod4+Ctrl+m", "0"},
}

// GridLettersFile is the managed include (the shipped config includes
// ~/.config/basalt-shell/grid/*.conf).
func GridLettersFile() string {
	return filepath.Join(filepath.Dir(filepath.Dir(ShortcutsFile())), "grid", "sway.conf")
}

// gridLetterCommand is the command of one key: digits start the grid's
// key mode as the keypad's do; M restores and ends any sequence.
func gridLetterCommand(key string) string {
	cmd := "exec basalt-shell-ui ipc call shell grid " + key
	if key != "0" {
		cmd = "mode " + GridKeysMode + ", " + cmd
	}
	return cmd
}

// GridLettersConf renders the include: the bindings when on, only the
// header when off.
func GridLettersConf(on bool) string {
	var b strings.Builder
	b.WriteString("# Managed by basalt-shell (Settings, Windows: the window grid without a keypad).\n")
	b.WriteString("# Your own bindings go in ~/.config/basalt-shell/sway.d/.\n")
	if on {
		for _, k := range gridLetters {
			fmt.Fprintf(&b, "bindsym --no-warn %s %s\n", k.Keys, gridLetterCommand(k.Key))
		}
	}
	return b.String()
}

// gridLettersOn reads whether an include binds the keys.
func gridLettersOn(body string) bool {
	return strings.Contains(body, "bindsym ")
}

// SetGridLetterKeys turns the Super+Ctrl keys on or off: the include for
// the next session, and the running session's bindings when that changes
// what sway loaded (never at a daemon start that finds them as wanted, so
// a person's own binding of one of these keys is not touched). sway binds
// and unbinds in its current mode only: in another mode (a grid sequence,
// the voice mode) the include is written and the session keeps its
// bindings until the next login or reload.
func (a *Adapter) SetGridLetterKeys(_ context.Context, on bool) error {
	a.styleMu.Lock()
	defer a.styleMu.Unlock()
	path := GridLettersFile()
	old, _ := os.ReadFile(path)
	if a.gridLetters == nil {
		// What this session's sway loaded (the include as it was before
		// this daemon wrote it).
		loaded := gridLettersOn(string(old))
		a.gridLetters = &loaded
	}
	if err := writeFile(path, GridLettersConf(on)); err != nil {
		return err
	}
	if *a.gridLetters == on {
		return nil
	}
	var st struct {
		Name string `json:"name"`
	}
	if err := a.do(msgGetBindState, nil, &st); err != nil {
		return err
	}
	if st.Name != "default" {
		return fmt.Errorf("sway is in the %q key mode: the window grid's Super+Ctrl keys change at the next login", st.Name)
	}
	for _, k := range gridLetters {
		if on {
			// Over IPC the command is quoted, or sway splits it at the comma.
			if err := a.run(fmt.Sprintf("bindsym --no-warn %s %q", k.Keys, gridLetterCommand(k.Key))); err != nil {
				return err
			}
		} else {
			// Not bound (another tool unbound it): not an error.
			_ = a.run("unbindsym " + k.Keys)
		}
	}
	*a.gridLetters = on
	return nil
}
