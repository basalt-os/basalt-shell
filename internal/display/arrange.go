package display

import (
	"fmt"
	"sort"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Arrangement places the enabled displays next to each other: side by
// side ("row", left to right, tops aligned) or one above the other
// ("column", top to bottom, centered). Positions always follow from it,
// so a change of scale or resolution never leaves a gap or an overlap.
type Arrangement struct {
	Direction string   `json:"direction"`
	Order     []string `json:"order"` // connector names
}

// Directions of an arrangement.
const (
	Row    = "row"
	Column = "column"
)

// Detect reads the arrangement of the enabled displays from their
// positions: the direction in which their centers are spread most.
func Detect(ds []compositor.Display) Arrangement {
	var on []compositor.Display
	for _, d := range ds {
		if d.Enabled {
			on = append(on, d)
		}
	}
	a := Arrangement{Direction: Row}
	if len(on) > 1 {
		minX, maxX, minY, maxY := 1<<30, -(1 << 30), 1<<30, -(1 << 30)
		for _, d := range on {
			cx, cy := 2*d.X+d.Width, 2*d.Y+d.Height
			minX, maxX = min(minX, cx), max(maxX, cx)
			minY, maxY = min(minY, cy), max(maxY, cy)
		}
		if maxY-minY > maxX-minX {
			a.Direction = Column
		}
	}
	sort.SliceStable(on, func(i, j int) bool {
		if a.Direction == Column {
			if on[i].Y != on[j].Y {
				return on[i].Y < on[j].Y
			}
			return on[i].X < on[j].X
		}
		if on[i].X != on[j].X {
			return on[i].X < on[j].X
		}
		return on[i].Y < on[j].Y
	})
	for _, d := range on {
		a.Order = append(a.Order, d.Name)
	}
	if a.Order == nil {
		a.Order = []string{}
	}
	return a
}

// Check refuses an arrangement that does not name every enabled display
// once (disabled ones may be named; they are skipped).
func (a Arrangement) Check(enabled map[string]bool, known map[string]bool) error {
	if a.Direction != Row && a.Direction != Column {
		return fmt.Errorf("unknown arrangement %q", a.Direction)
	}
	seen := map[string]bool{}
	for _, n := range a.Order {
		if !known[n] {
			return fmt.Errorf("the arrangement names %q, which is not connected", n)
		}
		if seen[n] {
			return fmt.Errorf("the arrangement names %q twice", n)
		}
		seen[n] = true
	}
	for n, on := range enabled {
		if on && !seen[n] {
			return fmt.Errorf("the arrangement leaves out %q", n)
		}
	}
	return nil
}

// Place gives each enabled display of the arrangement its position, from
// the logical sizes the displays have now (read back from the compositor
// after their modes and scales changed).
func Place(a Arrangement, ds []compositor.Display) map[string]compositor.DisplayPoint {
	by := map[string]compositor.Display{}
	for _, d := range ds {
		by[d.Name] = d
	}
	var list []compositor.Display
	for _, n := range a.Order {
		if d, ok := by[n]; ok && d.Enabled {
			list = append(list, d)
		}
	}
	out := map[string]compositor.DisplayPoint{}
	maxW := 0
	for _, d := range list {
		maxW = max(maxW, d.Width)
	}
	x, y := 0, 0
	for _, d := range list {
		if a.Direction == Column {
			out[d.Name] = compositor.DisplayPoint{X: (maxW - d.Width) / 2, Y: y}
			y += d.Height
		} else {
			out[d.Name] = compositor.DisplayPoint{X: x, Y: 0}
			x += d.Width
		}
	}
	return out
}
