// Package display is the logic of Settings, Displays that does not talk
// to a compositor: the stable identity of a monitor, its physical size
// from the EDID, the readable default scale, the scales and modes the page
// offers, the arrangement of several displays, and the person's saved
// configurations (~/.config/basalt/displays.json), keyed by the set of
// monitors connected, the way GNOME keeps monitors.xml.
package display

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// ID is the stable identity of a monitor: "Make Model Serial", each part
// "Unknown" when the monitor does not report it. It is the name sway
// matches in an output block, so the same monitor gets its settings back
// on any connector.
func ID(d compositor.Display) string {
	return part(d.Make) + " " + part(d.Model) + " " + part(d.Serial)
}

func part(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "Unknown"
	}
	return s
}

// Keys are the storage keys of the displays connected together: the
// identity, and for two monitors with the same identity (same make and
// model, no serial) the identity plus the connector, so each keeps its own
// settings while they stay on their connectors. A display with no
// identity at all is also named by its connector.
func Keys(ds []compositor.Display) []string {
	count := map[string]int{}
	for _, d := range ds {
		count[ID(d)]++
	}
	out := make([]string, len(ds))
	for i, d := range ds {
		id := ID(d)
		if count[id] > 1 || id == unknownID {
			id += " @" + d.Name
		}
		out[i] = id
	}
	return out
}

// unknownID is a display that reports no identity at all (a virtual or
// headless output, a monitor without EDID): its connector names it.
const unknownID = "Unknown Unknown Unknown"

// Shared reports a key that carries its connector (Keys): it is not a
// stable identity, so it is not written to the compositor's start-up file.
func Shared(key string) bool { return strings.Contains(key, " @") }

// SetKey names a set of connected monitors (sorted keys).
func SetKey(keys []string) string {
	s := append([]string(nil), keys...)
	sort.Strings(s)
	return strings.Join(s, "\n")
}

// labInternal names connectors to treat as built-in panels
// (BASALT_SHELL_INTERNAL_OUTPUT, comma separated): for labs whose virtual
// outputs have no eDP name. Empty on a real system.
var labInternal = strings.Split(os.Getenv("BASALT_SHELL_INTERNAL_OUTPUT"), ",")

// Internal reports a laptop's built-in panel, from its connector.
func Internal(name string) bool {
	for _, n := range labInternal {
		if n != "" && n == name {
			return true
		}
	}
	for _, p := range []string{"eDP", "LVDS", "DSI"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Transforms are the orientations, in sway's words (wl_output transforms).
var Transforms = []string{"normal", "90", "180", "270", "flipped", "flipped-90", "flipped-180", "flipped-270"}

// ValidTransform reports a known transform.
func ValidTransform(t string) bool {
	for _, x := range Transforms {
		if x == t {
			return true
		}
	}
	return false
}

// Rotated reports a transform that turns the display a quarter.
func Rotated(t string) bool { return strings.HasSuffix(t, "90") || strings.HasSuffix(t, "270") }

// Scale limits. Fractional scales are multiples of 1/120 (the
// wp-fractional-scale-v1 protocol's unit); the page offers quarter steps.
const (
	MinScale  = 0.5
	MaxScale  = 4.0
	ScaleStep = 0.25
)

// ValidScale reports a scale a compositor can use exactly.
func ValidScale(s float64) bool {
	if math.IsNaN(s) || s < MinScale || s > MaxScale {
		return false
	}
	u := s * 120
	return math.Abs(u-math.Round(u)) < 1e-6
}

// Minimum logical size for a scale to be offered (as GNOME: 800 by 480).
const (
	minLogicalW = 800
	minLogicalH = 480
)

// LogicalSize is the size a mode has at a scale and transform (sway and
// wlroots truncate).
func LogicalSize(m compositor.DisplayMode, scale float64, transform string) (int, int) {
	w, h := m.Width, m.Height
	if Rotated(transform) {
		w, h = h, w
	}
	if scale <= 0 {
		scale = 1
	}
	return int(float64(w) / scale), int(float64(h) / scale)
}

// Scales are the scales the page offers for a mode: quarter steps from 1
// to 3 that leave at least 800 by 480 logical pixels, plus the current
// one when it is not a quarter step.
func Scales(m compositor.DisplayMode, current float64) []float64 {
	var out []float64
	long, short := m.Width, m.Height
	if short > long {
		long, short = short, long
	}
	for s := 1.0; s <= 3.0+1e-9; s += ScaleStep {
		if long > 0 && (float64(long)/s < minLogicalW || float64(short)/s < minLogicalH) {
			break
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		out = []float64{1}
	}
	if ValidScale(current) {
		found := false
		for _, s := range out {
			if math.Abs(s-current) < 1e-6 {
				found = true
			}
		}
		if !found {
			out = append(out, current)
			sort.Float64s(out)
		}
	}
	return out
}

// Physical-size checks for DefaultScale.
const (
	// Target densities in pixels per inch at scale 1: a laptop's panel is
	// read from closer than a desktop monitor.
	TargetDPIInternal = 135.0
	TargetDPIExternal = 110.0
	// minLogicalHeight keeps at least this many logical pixels in the
	// shorter direction (a 1080p panel never goes above 1.5).
	minLogicalHeight = 720
	maxDefaultScale  = 3.0
)

// plausibleSize rejects physical sizes that are not one: zero, too small
// or too big for a screen, the aspect-ratio codes some EDIDs put in the
// size fields (16 by 9 or 16 by 10, in cm or tenths of a mm), and sizes
// whose shape is far from the pixels' shape.
func plausibleSize(wPx, hPx, wMM, hMM int) bool {
	if wMM < 100 || hMM < 50 || wMM > 3000 || hMM > 2000 {
		return false
	}
	for _, bogus := range [][2]int{{160, 90}, {160, 100}, {160, 120}, {1600, 900}, {1600, 1000}} {
		if (wMM == bogus[0] && hMM == bogus[1]) || (wMM == bogus[1] && hMM == bogus[0]) {
			return false
		}
	}
	if wPx <= 0 || hPx <= 0 {
		return false
	}
	px := float64(wPx) / float64(hPx)
	mm := float64(wMM) / float64(hMM)
	// The size may be given for the panel before a rotation.
	if math.Abs(px/mm-1) > 0.15 && math.Abs(px*mm-1) > 0.15 {
		return false
	}
	return true
}

// DefaultScale is the scale of a display with no saved configuration: its
// density (pixels along the diagonal per inch of diagonal) divided by a
// comfortable density at scale 1 (135 for a laptop's panel, 110 for a
// monitor), rounded to the nearest quarter, between 1 and 3, and lowered
// until at least 720 logical pixels remain in the shorter direction.
// Without a believable physical size it is 1. A 16-inch 2560x1600 panel
// (189 ppi) gets 1.5; a 27-inch 4K monitor (163 ppi) 1.5; a 24-inch
// 1920x1080 monitor (92 ppi) 1.
func DefaultScale(m compositor.DisplayMode, physW, physH int, internal bool) float64 {
	if !plausibleSize(m.Width, m.Height, physW, physH) {
		return 1
	}
	diagPx := math.Hypot(float64(m.Width), float64(m.Height))
	diagIn := math.Hypot(float64(physW), float64(physH)) / 25.4
	ppi := diagPx / diagIn
	target := TargetDPIExternal
	if internal {
		target = TargetDPIInternal
	}
	s := math.Round(ppi/target/ScaleStep) * ScaleStep
	if s < 1 {
		s = 1
	}
	if s > maxDefaultScale {
		s = maxDefaultScale
	}
	short := m.Width
	if m.Height < short {
		short = m.Height
	}
	for s > 1 && float64(short)/s < minLogicalHeight {
		s -= ScaleStep
	}
	return s
}

// PPI is a display's density, 0 when unknown (for the page).
func PPI(m compositor.DisplayMode, physW, physH int) int {
	if !plausibleSize(m.Width, m.Height, physW, physH) {
		return 0
	}
	return int(math.Round(math.Hypot(float64(m.Width), float64(m.Height)) / (math.Hypot(float64(physW), float64(physH)) / 25.4)))
}

// Diagonal is the diagonal in tenths of an inch, 0 when unknown.
func Diagonal(physW, physH int) int {
	if physW <= 0 || physH <= 0 {
		return 0
	}
	return int(math.Round(math.Hypot(float64(physW), float64(physH)) / 25.4 * 10))
}

// Resolution is a size with the refresh rates the display has for it.
type Resolution struct {
	Width     int   `json:"width"`
	Height    int   `json:"height"`
	Refreshes []int `json:"refreshes"` // mHz, highest first
	Preferred bool  `json:"preferred"`
	// Scales are the scales this size allows (Scales).
	Scales []float64 `json:"scales"`
}

// Resolutions groups modes by size, the largest first. The current mode
// is always there (a headless or custom mode is in no list).
func Resolutions(modes []compositor.DisplayMode, current compositor.DisplayMode) []Resolution {
	all := append([]compositor.DisplayMode(nil), modes...)
	if current.Width > 0 && current.Height > 0 {
		all = append(all, current)
	}
	idx := map[[2]int]int{}
	var out []Resolution
	for _, m := range all {
		if m.Width <= 0 || m.Height <= 0 {
			continue
		}
		k := [2]int{m.Width, m.Height}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, Resolution{Width: m.Width, Height: m.Height})
		}
		r := &out[i]
		r.Preferred = r.Preferred || m.Preferred
		dup := false
		for _, f := range r.Refreshes {
			if f == m.Refresh {
				dup = true
			}
		}
		if !dup {
			r.Refreshes = append(r.Refreshes, m.Refresh)
		}
	}
	for i := range out {
		sort.Sort(sort.Reverse(sort.IntSlice(out[i].Refreshes)))
		out[i].Scales = Scales(compositor.DisplayMode{Width: out[i].Width, Height: out[i].Height}, 0)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := out[i].Width*out[i].Height, out[j].Width*out[j].Height
		if ai != aj {
			return ai > aj
		}
		return out[i].Width > out[j].Width
	})
	return out
}

// HasMode reports a mode the display offers (any refresh rate matches a
// mode whose rate is unknown, and a display without a list takes any size).
func HasMode(d compositor.Display, m compositor.DisplayMode) bool {
	if len(d.Modes) == 0 {
		return true
	}
	if m == d.Mode || (m.Width == d.Mode.Width && m.Height == d.Mode.Height && m.Refresh == d.Mode.Refresh) {
		return true
	}
	for _, x := range d.Modes {
		if x.Width == m.Width && x.Height == m.Height && (x.Refresh == m.Refresh || m.Refresh == 0) {
			return true
		}
	}
	return false
}

// SameMode compares size and refresh rate.
func SameMode(a, b compositor.DisplayMode) bool {
	return a.Width == b.Width && a.Height == b.Height && a.Refresh == b.Refresh
}

// ModeString is sway's notation: 2560x1600@165.000Hz (no rate: 2560x1600).
func ModeString(m compositor.DisplayMode) string {
	if m.Refresh <= 0 {
		return fmt.Sprintf("%dx%d", m.Width, m.Height)
	}
	return fmt.Sprintf("%dx%d@%d.%03dHz", m.Width, m.Height, m.Refresh/1000, m.Refresh%1000)
}
