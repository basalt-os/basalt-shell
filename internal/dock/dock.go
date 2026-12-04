// Package dock is the model behind the shell's dock: the person's
// settings and pinned applications (~/.config/basalt/dock.json), which
// window belongs to which application (match.go), the dock's items,
// pinned ones first and then the running ones, and what a click on an
// item does (items.go). The shell UI draws it; the daemon owns it, so the
// rules are tested here and agents can read the same state.
package dock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/apps"
)

// FileName is the settings file under ~/.config/basalt.
const FileName = "dock.json"

// Path is the settings file for a configuration directory (~/.config).
func Path(configDir string) string { return filepath.Join(configDir, "basalt", FileName) }

// Positions: the screen edge the dock sits on.
const (
	Bottom = "bottom"
	Left   = "left"
	Right  = "right"
)

// Visibility: always shown with its space reserved (windows do not go
// under it), hidden while a window overlaps it (it comes back at the
// screen edge, or when no window overlaps), or no dock at all.
const (
	Always   = "always"
	AutoHide = "autohide"
	Off      = "off"
)

// Icon sizes in logical pixels. 20 and 24 px make a small dock: its
// cells (the icon and a padding of a sixth on each side) stay 28 and 32 px,
// above the 24 px a pointer target needs (WCAG 2.2, 2.5.8).
const (
	MinIcon     = 20
	MaxIcon     = 72
	DefaultIcon = 48
)

// The gap between the dock and its screen edge, in logical pixels: 0 is
// flush (the strip's corners on the edge are square), 8 is the look the
// dock always had (the design tokens' s2) and the default.
const (
	MaxEdgeGap     = 32
	DefaultEdgeGap = 8
)

// maxUsage bounds the launch counts kept for the launcher's "frequently
// used" (the most used ones stay).
const maxUsage = 200

// Settings are the person's dock settings.
type Settings struct {
	Version  int    `json:"version"`
	Position string `json:"position"`
	IconSize int    `json:"icon_size"`
	// EdgeGap is the gap to the screen edge (0 to MaxEdgeGap); nil in a
	// file written before it existed means the default.
	EdgeGap *int `json:"edge_gap,omitempty"`
	// Display is the connector the dock shows on ("eDP-1"); empty: every
	// display. A display that is not connected falls back to the first one.
	Display    string `json:"display"`
	Visibility string `json:"visibility"`
	// Pins are desktop ids in the person's order. nil means the defaults,
	// resolved against what is installed each time (DefaultPins), until the
	// person pins, unpins or moves something; an empty list is kept empty.
	Pins []string `json:"pins"`
	// Usage counts the launches of each application (the launcher's
	// "frequently used"); only the shell UI reads it.
	Usage map[string]int `json:"usage,omitempty"`
}

// Defaults are the settings of a person who never changed the dock: at
// the bottom, always shown, 48 px icons, on every display.
func Defaults() Settings {
	gap := DefaultEdgeGap
	return Settings{Version: 1, Position: Bottom, IconSize: DefaultIcon, EdgeGap: &gap, Visibility: Always}
}

// Gap is the edge gap in use.
func (s Settings) Gap() int {
	if s.EdgeGap == nil {
		return DefaultEdgeGap
	}
	return max(0, min(MaxEdgeGap, *s.EdgeGap))
}

// Normalize puts every value in range: unknown words become the default,
// the icon size is clamped, pins lose duplicates and empty ids, usage
// keeps the positive counts of at most maxUsage applications.
func (s Settings) Normalize() Settings {
	d := Defaults()
	s.Version = d.Version
	switch s.Position {
	case Bottom, Left, Right:
	default:
		s.Position = d.Position
	}
	switch s.Visibility {
	case Always, AutoHide, Off:
	default:
		s.Visibility = d.Visibility
	}
	if s.IconSize == 0 {
		s.IconSize = d.IconSize
	}
	s.IconSize = max(MinIcon, min(MaxIcon, s.IconSize))
	gap := s.Gap()
	s.EdgeGap = &gap
	s.Display = strings.TrimSpace(s.Display)
	if s.Pins != nil {
		s.Pins = dedupe(s.Pins)
	}
	if len(s.Usage) > 0 {
		u := map[string]int{}
		for id, n := range s.Usage {
			if id != "" && n > 0 {
				u[id] = n
			}
		}
		if len(u) > maxUsage {
			keep := Frequent(u, maxUsage)
			u2 := make(map[string]int, len(keep))
			for _, id := range keep {
				u2[id] = u[id]
			}
			u = u2
		}
		s.Usage = u
	}
	if len(s.Usage) == 0 {
		s.Usage = nil
	}
	return s
}

func dedupe(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// Load reads the settings. A missing file means the defaults; a file
// that cannot be read as settings is reported and the defaults are used.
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
	var problems []string
	n := s.Normalize()
	if n.Position != s.Position || n.Visibility != s.Visibility {
		problems = append(problems, fmt.Sprintf("%s: unknown position or visibility (the default is used)", filepath.Base(path)))
	}
	return n, problems, nil
}

// Save writes the settings (normalized) atomically.
func Save(path string, s Settings) error {
	s = s.Normalize()
	b, err := json.MarshalIndent(s, "", "  ")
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

// Change is a change of the placement settings from Settings, Dock: nil
// fields stay as they are.
type Change struct {
	Position   *string `json:"position,omitempty"`
	IconSize   *int    `json:"icon_size,omitempty"`
	EdgeGap    *int    `json:"edge_gap,omitempty"`
	Display    *string `json:"display,omitempty"`
	Visibility *string `json:"visibility,omitempty"`
}

// Apply returns the settings with the change, or an error for a value the
// dock does not have (a change is never silently turned into another).
func (s Settings) Apply(c Change) (Settings, error) {
	if c.Position != nil {
		switch *c.Position {
		case Bottom, Left, Right:
			s.Position = *c.Position
		default:
			return s, fmt.Errorf("position must be bottom, left or right, not %q", *c.Position)
		}
	}
	if c.Visibility != nil {
		switch *c.Visibility {
		case Always, AutoHide, Off:
			s.Visibility = *c.Visibility
		default:
			return s, fmt.Errorf("visibility must be always, autohide or off, not %q", *c.Visibility)
		}
	}
	if c.IconSize != nil {
		if *c.IconSize < MinIcon || *c.IconSize > MaxIcon {
			return s, fmt.Errorf("icon size must be %d to %d", MinIcon, MaxIcon)
		}
		s.IconSize = *c.IconSize
	}
	if c.EdgeGap != nil {
		if *c.EdgeGap < 0 || *c.EdgeGap > MaxEdgeGap {
			return s, fmt.Errorf("edge gap must be 0 to %d", MaxEdgeGap)
		}
		g := *c.EdgeGap
		s.EdgeGap = &g
	}
	if c.Display != nil {
		d := strings.TrimSpace(*c.Display)
		if len(d) > 64 || strings.ContainsAny(d, "\n\t") {
			return s, errors.New("display: not a connector name")
		}
		s.Display = d
	}
	return s.Normalize(), nil
}

// defaultGroups are the pins of a new account, one per kind of app: the
// first installed of the preferred ids, else the first app (by name) of
// the category. Settings has no category fallback: many tools carry the
// Settings category, and only the shell's own page fits this session.
var defaultGroups = []struct {
	prefer   []string
	category string
}{
	{[]string{"firefox", "org.mozilla.firefox", "chromium-browser", "chromium", "org.chromium.Chromium",
		"google-chrome", "com.google.Chrome", "org.gnome.Epiphany", "brave-browser", "com.brave.Browser"}, "WebBrowser"},
	{[]string{"org.gnome.Nautilus", "nautilus", "thunar", "org.xfce.thunar", "org.kde.dolphin", "pcmanfm", "nemo", "caja"}, "FileManager"},
	{[]string{"foot", "org.codeberg.dnkl.foot", "org.gnome.Ptyxis", "org.gnome.Console", "org.gnome.Terminal",
		"org.kde.konsole", "Alacritty", "kitty", "com.mitchellh.ghostty"}, "TerminalEmulator"},
	{[]string{"org.basalt.Settings"}, ""},
}

// DefaultPins are the pins of a person who never changed them: a web
// browser, the files, a terminal and Settings, from what is installed.
func DefaultPins(list []apps.App) []string {
	byID := map[string]bool{}
	for _, a := range list {
		byID[a.ID] = true
	}
	var out []string
	for _, g := range defaultGroups {
		pick := ""
		for _, id := range g.prefer {
			if byID[id] {
				pick = id
				break
			}
		}
		if pick == "" && g.category != "" {
			// apps.List is sorted by name: the first of the category.
			for _, a := range list {
				if hasCategory(a, g.category) {
					pick = a.ID
					break
				}
			}
		}
		if pick != "" {
			out = append(out, pick)
		}
	}
	return dedupe(out)
}

func hasCategory(a apps.App, c string) bool {
	for _, x := range a.Categories {
		if x == c {
			return true
		}
	}
	return false
}

// EffectivePins are the pins in use: the person's, else the defaults.
func (s Settings) EffectivePins(list []apps.App) []string {
	if s.Pins != nil {
		return append([]string(nil), s.Pins...)
	}
	return DefaultPins(list)
}

// Pin adds id at position at (0 is the first; out of range: the end). An
// id already pinned moves there.
func Pin(pins []string, id string, at int) []string {
	out := Unpin(pins, id)
	if at < 0 || at > len(out) {
		at = len(out)
	}
	out = append(out, "")
	copy(out[at+1:], out[at:])
	out[at] = id
	return out
}

// Unpin removes id; the others keep their order.
func Unpin(pins []string, id string) []string {
	out := make([]string, 0, len(pins))
	for _, p := range pins {
		if p != id {
			out = append(out, p)
		}
	}
	return out
}

// Move puts a pinned id at position to (clamped to the list); false when
// id is not pinned.
func Move(pins []string, id string, to int) ([]string, bool) {
	found := false
	for _, p := range pins {
		found = found || p == id
	}
	if !found {
		return pins, false
	}
	rest := Unpin(pins, id)
	to = max(0, min(len(rest), to))
	return Pin(rest, id, to), true
}

// Frequent are the n most launched ids, most first (ties by id).
func Frequent(usage map[string]int, n int) []string {
	ids := make([]string, 0, len(usage))
	for id, c := range usage {
		if c > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		if usage[ids[i]] != usage[ids[j]] {
			return usage[ids[i]] > usage[ids[j]]
		}
		return ids[i] < ids[j]
	})
	if n >= 0 && len(ids) > n {
		ids = ids[:n]
	}
	return ids
}
