package display

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// FileName is the person's display configurations in
// $XDG_CONFIG_HOME/basalt (~/.config/basalt/displays.json), next to
// keyboard.conf.
const FileName = "displays.json"

// MaxLayouts is how many sets of monitors are remembered (the oldest
// one is forgotten first).
const MaxLayouts = 32

// Saved is one display of a kept configuration.
type Saved struct {
	Key       string  `json:"key"` // ID, or ID @connector (Keys)
	Enabled   bool    `json:"enabled"`
	Width     int     `json:"width,omitempty"`
	Height    int     `json:"height,omitempty"`
	Refresh   int     `json:"refresh,omitempty"` // mHz
	Scale     float64 `json:"scale"`
	Transform string  `json:"transform"`
	X         int     `json:"x"`
	Y         int     `json:"y"`
}

// Mode is the saved mode (zero when none was saved).
func (s Saved) Mode() compositor.DisplayMode {
	return compositor.DisplayMode{Width: s.Width, Height: s.Height, Refresh: s.Refresh}
}

// Layout is a kept configuration of a set of monitors connected together.
type Layout struct {
	Displays []Saved `json:"displays"`
	// Main is the display the person chose as the main one (Settings,
	// Displays): a key of this layout, or "" for the rule (ChooseMain).
	Main string `json:"main,omitempty"`
}

// Keys are the layout's monitors.
func (l Layout) Keys() []string {
	out := make([]string, len(l.Displays))
	for i, d := range l.Displays {
		out[i] = d.Key
	}
	return out
}

// Get is the saved display of a key.
func (l Layout) Get(key string) (Saved, bool) {
	for _, d := range l.Displays {
		if d.Key == key {
			return d, true
		}
	}
	return Saved{}, false
}

// File is everything kept, the most recently kept layout last.
type File struct {
	Version int      `json:"version"`
	Layouts []Layout `json:"layouts"`
}

// Path is the file under a configuration directory ($XDG_CONFIG_HOME).
func Path(configDir string) string { return filepath.Join(configDir, "basalt", FileName) }

// check reports what is wrong with a saved display.
func (s Saved) check() error {
	if s.Key == "" {
		return fmt.Errorf("a display without a name")
	}
	if !ValidScale(s.Scale) {
		return fmt.Errorf("%s: scale %v cannot be used", s.Key, s.Scale)
	}
	if !ValidTransform(s.Transform) {
		return fmt.Errorf("%s: unknown orientation %q", s.Key, s.Transform)
	}
	if s.Width < 0 || s.Height < 0 || s.Width > 16384 || s.Height > 16384 || s.Refresh < 0 || s.Refresh > 1000000 {
		return fmt.Errorf("%s: the mode %dx%d cannot be used", s.Key, s.Width, s.Height)
	}
	if s.X < -32768 || s.X > 32768 || s.Y < -32768 || s.Y > 32768 {
		return fmt.Errorf("%s: the position %d,%d is out of range", s.Key, s.X, s.Y)
	}
	return nil
}

// Load reads the file. A missing file is an empty one; a layout with a
// value that cannot be used is left out and reported.
func Load(path string) (File, []string, error) {
	f := File{Version: 1}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return f, nil, nil
	}
	if err != nil {
		return f, nil, err
	}
	var raw File
	if err := json.Unmarshal(b, &raw); err != nil {
		return f, []string{fmt.Sprintf("%s: %v", path, err)}, nil
	}
	var problems []string
	for _, l := range raw.Layouts {
		ok := len(l.Displays) > 0
		seen := map[string]bool{}
		for _, d := range l.Displays {
			if err := d.check(); err != nil {
				problems = append(problems, err.Error())
				ok = false
			}
			if seen[d.Key] {
				ok = false
			}
			seen[d.Key] = true
		}
		if ok && l.Main != "" && !seen[l.Main] {
			problems = append(problems, fmt.Sprintf("%s: the main display is not one of its displays", l.Main))
			l.Main = ""
		}
		if ok {
			f.Layouts = append(f.Layouts, l)
		}
	}
	if len(f.Layouts) > MaxLayouts {
		f.Layouts = f.Layouts[len(f.Layouts)-MaxLayouts:]
	}
	return f, problems, nil
}

// Save writes the file (mode 0644, through a temporary file).
func Save(path string, f File) error {
	f.Version = 1
	if f.Layouts == nil {
		f.Layouts = []Layout{}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Find is the layout kept for exactly this set of monitors.
func (f File) Find(keys []string) (Layout, bool) {
	want := SetKey(keys)
	for i := len(f.Layouts) - 1; i >= 0; i-- {
		if SetKey(f.Layouts[i].Keys()) == want {
			return f.Layouts[i], true
		}
	}
	return Layout{}, false
}

// Latest is a monitor's settings from the most recent layout that has it
// enabled (or, failing that, any layout that has it).
func (f File) Latest(key string) (Saved, bool) {
	var fallback *Saved
	for i := len(f.Layouts) - 1; i >= 0; i-- {
		if s, ok := f.Layouts[i].Get(key); ok {
			if s.Enabled {
				return s, true
			}
			if fallback == nil {
				fallback = &s
			}
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return Saved{}, false
}

// Put keeps a layout: it replaces the one of the same set of monitors and
// becomes the most recent.
func (f *File) Put(l Layout) {
	want := SetKey(l.Keys())
	out := f.Layouts[:0:0]
	for _, x := range f.Layouts {
		if SetKey(x.Keys()) != want {
			out = append(out, x)
		}
	}
	out = append(out, l)
	if len(out) > MaxLayouts {
		out = out[len(out)-MaxLayouts:]
	}
	f.Layouts = out
}

// Monitors are the stable keys the file knows, each with its most recent
// settings, for the compositor's start-up file (keys that carry a
// connector are left out).
func (f File) Monitors() []Saved {
	seen := map[string]bool{}
	var out []Saved
	for i := len(f.Layouts) - 1; i >= 0; i-- {
		for _, d := range f.Layouts[i].Displays {
			if seen[d.Key] || Shared(d.Key) {
				continue
			}
			seen[d.Key] = true
			if s, ok := f.Latest(d.Key); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
