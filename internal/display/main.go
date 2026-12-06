package display

import (
	"sort"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// The main display and the numbering of displays (Settings, Displays):
// number 1 is the main display, the one the login screen shows its card
// on. One rule, used by the daemon for the Displays page, the desktop
// state the other pages read, and the login screen's copy:
//
//  1. the person's choice (Layout.Main, kept with the layout of that set
//     of monitors, by monitor identity), when that display is in use;
//  2. else the built-in panel (Internal: eDP, LVDS, DSI) when it is in
//     use: on a laptop the external monitor is the second one;
//  3. else the largest display in use (Largest: a desktop, or a laptop
//     whose panel is off with the lid closed).
//
// The other displays follow from left to right, then top to bottom, then
// by connector name; displays not in use come last, by name.

// Candidate is a connected display as the rule sees it.
type Candidate struct {
	Key      string // monitor identity (Keys)
	Name     string // connector
	Enabled  bool
	Internal bool // a built-in panel (Internal)
	PhysW    int  // millimeters, 0 when unknown
	PhysH    int
	W, H     int // logical size
	X, Y     int
}

// CandidatesOf are the connected displays of the compositor, with their
// physical size already filled in (Core.displays).
func CandidatesOf(ds []compositor.Display) []Candidate {
	keys := Keys(ds)
	out := make([]Candidate, len(ds))
	for i, d := range ds {
		w, h := d.Width, d.Height
		if (w <= 0 || h <= 0) && d.Enabled {
			w, h = LogicalSize(d.Mode, d.Scale, d.Transform)
		}
		out[i] = Candidate{Key: keys[i], Name: d.Name, Enabled: d.Enabled, Internal: Internal(d.Name),
			PhysW: d.PhysWidth, PhysH: d.PhysHeight, W: w, H: h, X: d.X, Y: d.Y}
	}
	return out
}

// CandidatesOfLayout are a kept layout's displays; name gives a key's
// connector ("" when not connected) and phys its physical size.
func CandidatesOfLayout(l Layout, name func(key string) string, phys func(key string) (int, int)) []Candidate {
	out := make([]Candidate, 0, len(l.Displays))
	for _, d := range l.Displays {
		n := name(d.Key)
		pw, ph := phys(d.Key)
		w, h := 0, 0
		if d.Enabled {
			w, h = LogicalSize(d.Mode(), d.Scale, d.Transform)
		}
		out = append(out, Candidate{Key: d.Key, Name: n, Enabled: d.Enabled, Internal: Internal(n),
			PhysW: pw, PhysH: ph, W: w, H: h, X: d.X, Y: d.Y})
	}
	return out
}

// Largest is the previous rule, now the last level: the largest display
// in use (physical diagonal from the EDID when known, else logical area),
// an external monitor before a built-in panel of the same size.
func Largest(cs []Candidate) string {
	best, bestDiag, bestArea, bestExt := "", -1, -1, false
	for _, c := range cs {
		if !c.Enabled {
			continue
		}
		diag := 0
		if c.PhysW > 0 && c.PhysH > 0 {
			diag = Diagonal(c.PhysW, c.PhysH)
		}
		area := c.W * c.H
		ext := !c.Internal
		better := false
		switch {
		case best == "":
			better = true
		case diag > 0 && bestDiag > 0 && diag != bestDiag:
			better = diag > bestDiag
		case diag > 0 && bestDiag <= 0, diag <= 0 && bestDiag > 0:
			// One size unknown: an external monitor wins over a panel,
			// else the logical area decides.
			if ext != bestExt {
				better = ext
			} else {
				better = area > bestArea
			}
		case ext != bestExt:
			better = ext
		default:
			better = area > bestArea
		}
		if better {
			best, bestDiag, bestArea, bestExt = c.Key, diag, area, ext
		}
	}
	return best
}

// ChooseMain is the main display's key ("" when no display is in use):
// the person's choice when that display is in use, else the built-in
// panel in use (the first by connector name, for the rare laptop with two),
// else the largest display in use.
func ChooseMain(cs []Candidate, chosen string) string {
	if chosen != "" {
		for _, c := range cs {
			if c.Key == chosen && c.Enabled {
				return c.Key
			}
		}
	}
	panel := ""
	panelName := ""
	for _, c := range cs {
		if c.Enabled && c.Internal && (panel == "" || c.Name < panelName) {
			panel, panelName = c.Key, c.Name
		}
	}
	if panel != "" {
		return panel
	}
	return Largest(cs)
}

// Order is the displays' keys by number: the main display first, then the
// displays in use from left to right, top to bottom, then by connector;
// the displays not in use last, by connector. Numbers are positions in it,
// from 1.
func Order(cs []Candidate, main string) []string {
	rest := make([]Candidate, 0, len(cs))
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Key == main && main != "" {
			out = append(out, c.Key)
			continue
		}
		rest = append(rest, c)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		a, b := rest[i], rest[j]
		if a.Enabled != b.Enabled {
			return a.Enabled
		}
		if a.Enabled {
			if a.X != b.X {
				return a.X < b.X
			}
			if a.Y != b.Y {
				return a.Y < b.Y
			}
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Key < b.Key
	})
	for _, c := range rest {
		out = append(out, c.Key)
	}
	return out
}

// Numbers maps each key to its number (1 for the main display).
func Numbers(order []string) map[string]int {
	m := make(map[string]int, len(order))
	for i, k := range order {
		m[k] = i + 1
	}
	return m
}

// MainOfLayout is the main display of a kept layout, for the login
// screen's copy: its connectors and sizes come from the displays
// connected now.
func MainOfLayout(l Layout, name func(key string) string, phys func(key string) (int, int)) string {
	return ChooseMain(CandidatesOfLayout(l, name, phys), l.Main)
}
