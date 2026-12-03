// Package panel is the part of the top panel (the bar) that is the
// person's and not the theme's: the displays it shows on. Settings,
// Appearance offers every display or one; the choice is kept in
// ~/.config/basalt/panel.json (a theme file must not name this
// computer's monitors) and the daemon tells the shell UI where the panel
// goes, with a fallback that never leaves the session without a panel.
package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/display"
)

// FileName is the settings file under ~/.config/basalt.
const FileName = "panel.json"

// Path is the settings file for a configuration directory (~/.config).
func Path(configDir string) string { return filepath.Join(configDir, "basalt", FileName) }

// Settings are the person's panel settings.
type Settings struct {
	Version int `json:"version"`
	// Display is the connector the panel shows on ("HDMI-A-1"); empty:
	// every display.
	Display string `json:"display"`
	// Monitor is the identity of the monitor that was on that connector
	// when it was chosen ("LG Electronics LG ULTRAWIDE 0x01010101", the
	// key Settings, Displays uses): the panel follows the monitor to
	// another connector (a dock or another port).
	Monitor string `json:"monitor,omitempty"`
}

// Defaults: the panel on every display.
func Defaults() Settings { return Settings{Version: 1} }

// Normalize trims the values and drops a monitor without a display.
func (s Settings) Normalize() Settings {
	s.Version = 1
	s.Display = strings.TrimSpace(s.Display)
	s.Monitor = strings.TrimSpace(s.Monitor)
	if s.Display == "" {
		s.Monitor = ""
	}
	return s
}

// Load reads the settings. A missing file means the defaults; a file that
// cannot be read as settings is reported and the defaults are used.
func Load(path string) (Settings, []string, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Defaults(), nil, nil
	}
	if err != nil {
		return Defaults(), nil, err
	}
	s := Defaults()
	if err := json.Unmarshal(b, &s); err != nil {
		return Defaults(), []string{fmt.Sprintf("%s: %v (the defaults are used)", filepath.Base(path), err)}, nil
	}
	return s.Normalize(), nil, nil
}

// Save writes the settings atomically.
func Save(path string, s Settings) error {
	b, err := json.MarshalIndent(s.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Choose is the person's choice of a connector among the connected
// monitors: the settings keep the connector and the monitor on it.
func Choose(name string, connected []display.Monitor) (Settings, error) {
	name = strings.TrimSpace(name)
	if len(name) > 64 || strings.ContainsAny(name, "\n\t") {
		return Defaults(), errors.New("display: not a connector name")
	}
	if name == "" {
		return Defaults(), nil
	}
	for _, m := range connected {
		if m.Name == name {
			s := Settings{Version: 1, Display: name}
			// A monitor that reports no identity is known only by its
			// connector.
			if id := display.IdentityOf(m); id != unknownID {
				s.Monitor = id
			}
			return s.Normalize(), nil
		}
	}
	return Defaults(), fmt.Errorf("display %s is not connected", name)
}

const unknownID = "Unknown Unknown Unknown"

// Placement is where the panel goes now.
type Placement struct {
	// Outputs are the connectors that show the panel.
	Outputs []string `json:"outputs"`
	// Chosen is the connector the choice resolved to ("" for every
	// display or when the chosen monitor is not connected).
	Chosen string `json:"chosen"`
	// Fallback: a display was chosen but is not connected, so the panel
	// shows on every display until it comes back (the choice is kept).
	Fallback bool `json:"fallback"`
}

// Place resolves the settings against the connected monitors: the chosen
// monitor wherever it is connected, else the chosen connector when it
// has no other known monitor on it, else every display. The panel is
// never left without a display while one is connected.
func Place(s Settings, connected []display.Monitor) Placement {
	all := make([]string, 0, len(connected))
	for _, m := range connected {
		all = append(all, m.Name)
	}
	s = s.Normalize()
	if s.Display == "" {
		return Placement{Outputs: all}
	}
	if s.Monitor != "" {
		var hits []string
		for _, m := range connected {
			if display.IdentityOf(m) == s.Monitor {
				hits = append(hits, m.Name)
			}
		}
		// Two monitors with the same identity (no serial): the connector
		// decides between them.
		for _, h := range hits {
			if h == s.Display {
				return Placement{Outputs: []string{h}, Chosen: h}
			}
		}
		if len(hits) > 0 {
			return Placement{Outputs: []string{hits[0]}, Chosen: hits[0]}
		}
	}
	for _, m := range connected {
		if m.Name != s.Display {
			continue
		}
		// Another monitor on the connector: the choice was the monitor,
		// not the port.
		if s.Monitor != "" && display.IdentityOf(m) != unknownID {
			break
		}
		return Placement{Outputs: []string{m.Name}, Chosen: m.Name}
	}
	return Placement{Outputs: all, Fallback: len(all) > 0}
}
