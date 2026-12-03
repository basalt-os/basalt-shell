package display

import (
	"errors"
	"fmt"
	"math"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Choice is what the page asks for one display.
type Choice struct {
	Name      string  `json:"name"`
	Enabled   bool    `json:"enabled"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Refresh   int     `json:"refresh"` // mHz
	Scale     float64 `json:"scale"`
	Transform string  `json:"transform"`
}

// Request is a whole configuration from the page: every connected
// display and their arrangement.
type Request struct {
	Displays    []Choice    `json:"displays"`
	Arrangement Arrangement `json:"arrangement"`
}

// Check refuses a request that names a display that is not connected,
// leaves no display enabled, or asks for a mode, scale or orientation the
// display cannot use.
func (r Request) Check(ds []compositor.Display) error {
	by := map[string]compositor.Display{}
	known := map[string]bool{}
	for _, d := range ds {
		by[d.Name] = d
		known[d.Name] = true
	}
	if len(r.Displays) == 0 {
		return errors.New("no display was named")
	}
	seen := map[string]bool{}
	enabled := map[string]bool{}
	someOn := false
	for _, c := range r.Displays {
		d, ok := by[c.Name]
		if !ok {
			return fmt.Errorf("%q is not connected", c.Name)
		}
		if seen[c.Name] {
			return fmt.Errorf("%q is named twice", c.Name)
		}
		seen[c.Name] = true
		enabled[c.Name] = c.Enabled
		if !c.Enabled {
			continue
		}
		someOn = true
		m := compositor.DisplayMode{Width: c.Width, Height: c.Height, Refresh: c.Refresh}
		if c.Width <= 0 || c.Height <= 0 || c.Width > 16384 || c.Height > 16384 || c.Refresh < 0 || c.Refresh > 1000000 {
			return fmt.Errorf("%s: the mode %dx%d cannot be used", c.Name, c.Width, c.Height)
		}
		if !HasMode(d, m) {
			return fmt.Errorf("%s does not offer %s", c.Name, ModeString(m))
		}
		if !ValidScale(c.Scale) {
			return fmt.Errorf("%s: scale %v cannot be used", c.Name, c.Scale)
		}
		if !ValidTransform(c.Transform) {
			return fmt.Errorf("%s: unknown orientation %q", c.Name, c.Transform)
		}
		if w, h := LogicalSize(m, c.Scale, c.Transform); w < 320 || h < 240 {
			return fmt.Errorf("%s: at scale %v only %dx%d would remain", c.Name, c.Scale, w, h)
		}
	}
	if !someOn {
		return errors.New("at least one display must stay on")
	}
	return r.Arrangement.Check(enabled, known)
}

// Configs are the first step of applying a request: what each display
// uses (without positions, which follow from the sizes it then has).
func (r Request) Configs() []compositor.DisplayConfig {
	out := make([]compositor.DisplayConfig, 0, len(r.Displays))
	for _, c := range r.Displays {
		cfg := compositor.DisplayConfig{Name: c.Name, Enabled: c.Enabled}
		if c.Enabled {
			m := compositor.DisplayMode{Width: c.Width, Height: c.Height, Refresh: c.Refresh}
			cfg.Mode, cfg.Scale, cfg.Transform = &m, c.Scale, c.Transform
		}
		out = append(out, cfg)
	}
	return out
}

// Snapshot is the configuration the displays have now, complete, to come
// back to.
func Snapshot(ds []compositor.Display) []compositor.DisplayConfig {
	out := make([]compositor.DisplayConfig, 0, len(ds))
	for _, d := range ds {
		cfg := compositor.DisplayConfig{Name: d.Name, Enabled: d.Enabled}
		if d.Enabled {
			if d.Mode.Width > 0 {
				m := d.Mode
				m.Preferred = false
				cfg.Mode = &m
			}
			cfg.Scale, cfg.Transform = d.Scale, d.Transform
			cfg.Position = &compositor.DisplayPoint{X: d.X, Y: d.Y}
		}
		out = append(out, cfg)
	}
	return out
}

// Minimize drops from configs what the displays already have, and the
// configs left with nothing to do.
func Minimize(cfgs []compositor.DisplayConfig, ds []compositor.Display) []compositor.DisplayConfig {
	by := map[string]compositor.Display{}
	for _, d := range ds {
		by[d.Name] = d
	}
	var out []compositor.DisplayConfig
	for _, c := range cfgs {
		d, ok := by[c.Name]
		if !ok {
			continue
		}
		if c.Enabled != d.Enabled {
			out = append(out, c)
			continue
		}
		if !c.Enabled {
			continue
		}
		if c.Mode != nil && SameMode(*c.Mode, d.Mode) {
			c.Mode = nil
		}
		if c.Scale > 0 && math.Abs(c.Scale-d.Scale) < 1e-6 {
			c.Scale = 0
		}
		if c.Transform == d.Transform {
			c.Transform = ""
		}
		if c.Position != nil && c.Position.X == d.X && c.Position.Y == d.Y {
			c.Position = nil
		}
		if c.Mode == nil && c.Scale == 0 && c.Transform == "" && c.Position == nil {
			continue
		}
		out = append(out, c)
	}
	return out
}

// Risky reports a change that can leave a screen unreadable or dark: a
// display turned on or off, a new mode, scale or orientation. Those wait
// for the person to keep them; a new arrangement alone does not.
func Risky(cfgs []compositor.DisplayConfig, ds []compositor.Display) bool {
	for _, c := range Minimize(cfgs, ds) {
		if c.Mode != nil || c.Scale != 0 || c.Transform != "" {
			return true
		}
		for _, d := range ds {
			if d.Name == c.Name && d.Enabled != c.Enabled {
				return true
			}
		}
	}
	return false
}

// LayoutOf is the layout to keep for the displays as they are now.
func LayoutOf(ds []compositor.Display) Layout {
	keys := Keys(ds)
	l := Layout{}
	for i, d := range ds {
		s := Saved{Key: keys[i], Enabled: d.Enabled, Scale: d.Scale, Transform: d.Transform, X: d.X, Y: d.Y}
		if s.Scale <= 0 {
			s.Scale = 1
		}
		if s.Transform == "" {
			s.Transform = "normal"
		}
		if d.Enabled {
			s.Width, s.Height, s.Refresh = d.Mode.Width, d.Mode.Height, d.Mode.Refresh
		}
		l.Displays = append(l.Displays, s)
	}
	return l
}

// Plan is what to apply when a session starts or the monitors connected
// change.
type Plan struct {
	Configs []compositor.DisplayConfig
	// Source: "saved" (this set of monitors was kept together),
	// "per-display" (each monitor's most recent settings), "default"
	// (only readable default scales) or "" (nothing to do).
	Source string
	// Defaults are the displays given a default scale.
	Defaults map[string]float64
}

// PhysFunc gives a display's physical size in millimeters.
type PhysFunc func(compositor.Display) (int, int)

// Resolve plans the configuration of the connected displays: the layout
// kept for exactly this set of monitors; else, for each monitor, its most
// recent settings (always turned on, the compositor places it); else, for
// a monitor never configured that the compositor runs at scale 1, the
// readable default scale (DefaultScale).
func Resolve(ds []compositor.Display, f File, phys PhysFunc) Plan {
	keys := Keys(ds)
	p := Plan{Defaults: map[string]float64{}}
	if l, ok := f.Find(keys); ok {
		var cfgs []compositor.DisplayConfig
		anyOn := false
		for i, d := range ds {
			s, _ := l.Get(keys[i])
			cfg := compositor.DisplayConfig{Name: d.Name, Enabled: s.Enabled}
			if s.Enabled {
				anyOn = true
				if s.Width > 0 && HasMode(d, s.Mode()) {
					m := s.Mode()
					cfg.Mode = &m
				}
				cfg.Scale, cfg.Transform = s.Scale, s.Transform
				cfg.Position = &compositor.DisplayPoint{X: s.X, Y: s.Y}
			}
			cfgs = append(cfgs, cfg)
		}
		if anyOn {
			p.Configs, p.Source = Minimize(cfgs, ds), "saved"
			return p
		}
	}
	var cfgs []compositor.DisplayConfig
	for i, d := range ds {
		if s, ok := f.Latest(keys[i]); ok {
			cfg := compositor.DisplayConfig{Name: d.Name, Enabled: true, Scale: s.Scale, Transform: s.Transform}
			if s.Width > 0 && HasMode(d, s.Mode()) {
				m := s.Mode()
				cfg.Mode = &m
			}
			cfgs = append(cfgs, cfg)
			p.Source = "per-display"
			continue
		}
		if !d.Enabled || math.Abs(d.Scale-1) > 1e-6 {
			continue
		}
		w, h := d.PhysWidth, d.PhysHeight
		if (w <= 0 || h <= 0) && phys != nil {
			w, h = phys(d)
		}
		if s := DefaultScale(d.Mode, w, h, Internal(d.Name)); s > 1 {
			cfgs = append(cfgs, compositor.DisplayConfig{Name: d.Name, Enabled: true, Scale: s})
			p.Defaults[d.Name] = s
			if p.Source == "" {
				p.Source = "default"
			}
		}
	}
	// Never a set of monitors with every display off (one turned off in a
	// change that was not kept, and the other one unplugged): all on.
	on := map[string]bool{}
	for _, d := range ds {
		on[d.Name] = d.Enabled
	}
	for _, c := range cfgs {
		on[c.Name] = c.Enabled
	}
	someOn := false
	for _, v := range on {
		someOn = someOn || v
	}
	if !someOn {
		for _, d := range ds {
			cfgs = append(cfgs, compositor.DisplayConfig{Name: d.Name, Enabled: true})
		}
		if p.Source == "" {
			p.Source = "default"
		}
	}
	p.Configs = Minimize(cfgs, ds)
	if len(p.Configs) == 0 {
		p.Source = ""
	}
	return p
}
