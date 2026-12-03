package shell

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/dock"
	"github.com/basalt-os/basalt-shell/internal/theme"
	"github.com/basalt-os/basalt-shell/internal/wingrid"
)

// The window grid (docs/design.md, Window grid): Super and a keypad
// digit place the focused window on a cell of its display's work area,
// a second digit while Super is held extends it to the block covering
// both cells. The keys reach the daemon through the shell UI (grid.key);
// the placement itself is window.set_state with state "grid", run as the
// person's own action like the snap keys.

// gridGeom is the grid of one display.
type gridGeom struct {
	Area       compositor.Rect
	Cols, Rows int
	Gap        int
}

func (g gridGeom) place(s wingrid.Span) compositor.Rect {
	r := wingrid.Place(wingrid.Rect{X: g.Area.X, Y: g.Area.Y, W: g.Area.W, H: g.Area.H}, g.Cols, g.Rows, g.Gap, s)
	return compositor.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
}

// gridSize is the grid on an area from the tokens (window.gridColumns,
// window.gridRows, window.gridWideColumns on wide displays).
func gridSize(t theme.Tokens, area compositor.Rect) (int, int) {
	return wingrid.Size(wingrid.Rect{W: area.W, H: area.H},
		int(t.Num("window.gridColumns")), int(t.Num("window.gridRows")), int(t.Num("window.gridWideColumns")))
}

// gridOf is the grid of the work area a window is on. The gap between
// cells is the gap between windows (window.gaps), as between snapped
// halves; the outer cells reach the work area's edges.
func (p *planner) gridOf(area compositor.Rect) (gridGeom, error) {
	tok, err := p.c.Themes.Resolve(p.settings, p.c.HW.Weak)
	if err != nil {
		return gridGeom{}, err
	}
	if !tok.Bool("window.grid") {
		return gridGeom{}, errors.New("the window grid is off (Settings, Windows)")
	}
	cols, rows := gridSize(tok, area)
	return gridGeom{Area: area, Cols: cols, Rows: rows, Gap: int(tok.Num("window.gaps"))}, nil
}

// workArea is an output minus the panel and, when the dock is always
// shown there, the dock's strip: the area used when the compositor does
// not report its workspaces' usable area (niri). sway's workspace
// rectangle already leaves out every exclusive zone, the dock's too.
func (p *planner) workArea(o compositor.Output, t theme.Tokens) compositor.Rect {
	r := p.usable(o, t)
	ds, _ := p.c.dockSettings()
	names := make([]string, 0, len(p.outputs))
	for _, x := range p.outputs {
		names = append(names, x.Name)
	}
	if !dock.OnOutput(ds, o.Name, names) {
		return r
	}
	z := dock.Zone(ds, t.Num("spacing.unit"))
	switch ds.Position {
	case dock.Left:
		r.X += z
		r.W -= z
	case dock.Right:
		r.W -= z
	default:
		r.H -= z
	}
	return r
}

// GridState is what the shell UI draws while a key sequence goes on: a
// light grid over the display's work area with the chosen cells.
type GridState struct {
	Active bool            `json:"active"`
	Output string          `json:"output,omitempty"`
	Area   compositor.Rect `json:"area"`
	Cols   int             `json:"cols"`
	Rows   int             `json:"rows"`
	Gap    int             `json:"gap"`
	Cells  wingrid.Span    `json:"cells"`
}

// gridState is the key sequence of the daemon.
type gridState struct {
	mu    sync.Mutex
	seq   wingrid.Sequence
	shown GridState
	timer *time.Timer
	gen   uint64
}

// gridNow is the clock of the sequence (replaced in tests).
var gridNow = time.Now

// GridKey handles one key of the window grid: "1" to "9" (a cell, or the
// span from the sequence's first digit), "0" (restore), "enter"
// (maximize or restore), "add" and "sub" (one column wider or narrower),
// "end" (Super released: the sequence ends). It returns the state the
// hint shows.
func (c *Core) GridKey(ctx context.Context, key string) (GridState, error) {
	if key == "end" || key == "escape" {
		c.gridEnd()
		return GridState{}, nil
	}
	p := c.planner(ctx)
	tok, err := c.Themes.Resolve(p.settings, c.HW.Weak)
	if err != nil {
		return GridState{}, err
	}
	if !tok.Bool("window.grid") {
		c.gridEnd()
		return GridState{}, errors.New("the window grid is off (Settings, Windows)")
	}
	var w compositor.Window
	for _, x := range p.windows {
		if x.Focused && x.State != "minimized" {
			w = x
		}
	}
	if w.ID == "" {
		c.gridEnd()
		return GridState{}, errors.New("no focused window")
	}
	area, err := p.windowArea(w)
	if err != nil {
		c.gridEnd()
		return GridState{}, err
	}
	g, err := p.gridOf(area)
	if err != nil {
		c.gridEnd()
		return GridState{}, err
	}
	set := func(state string, cells string) error {
		args := map[string]any{"window": w.ID, "state": state}
		if cells != "" {
			args["cells"] = cells
		}
		_, err := c.Execute(ctx, "ui", []Call{{Action: "window.set_state", Args: args}})
		return err
	}
	switch key {
	case "0":
		c.gridEnd()
		if w.State == "" {
			return GridState{}, nil
		}
		return GridState{}, set("normal", "")
	case "enter":
		c.gridEnd()
		if w.State == "maximized" {
			return GridState{}, set("normal", "")
		}
		return GridState{}, set("maximized", "")
	case "add", "sub":
		c.mu.Lock()
		pl, had := c.placed[w.ID]
		c.mu.Unlock()
		cur := pl.Cells
		if !had || pl.State != "grid" || cur.Col+cur.Cols > g.Cols || cur.Row+cur.Rows > g.Rows {
			cx, cy := w.Rect.X+w.Rect.W/2, w.Rect.Y+w.Rect.H/2
			cur = wingrid.At(wingrid.Rect{X: area.X, Y: area.Y, W: area.W, H: area.H}, g.Cols, g.Rows, cx, cy)
		}
		delta := 1
		if key == "sub" {
			delta = -1
		}
		next := wingrid.Widen(cur, g.Cols, delta)
		c.grid.mu.Lock()
		c.grid.seq.Touch(w.ID, gridNow())
		c.grid.mu.Unlock()
		return c.gridShow(ctx, p, w, g, next, set)
	}
	d, err := strconv.Atoi(key)
	if err != nil || d < 1 || d > 9 {
		return GridState{}, fmt.Errorf("unknown grid key %q", key)
	}
	c.grid.mu.Lock()
	a, b := c.grid.seq.Key(w.ID, d, gridNow())
	c.grid.mu.Unlock()
	span, _ := wingrid.FromKeys(g.Cols, g.Rows, a, b)
	return c.gridShow(ctx, p, w, g, span, set)
}

// gridShow places the window on span, shows the hint and (re)arms the
// sequence's timeout.
func (c *Core) gridShow(ctx context.Context, p *planner, w compositor.Window, g gridGeom, span wingrid.Span,
	set func(string, string) error) (GridState, error) {
	if err := set("grid", span.String()); err != nil {
		c.gridEnd()
		return GridState{}, err
	}
	st := GridState{Active: true, Area: g.Area, Cols: g.Cols, Rows: g.Rows, Gap: g.Gap, Cells: span}
	cx, cy := g.Area.X+g.Area.W/2, g.Area.Y+g.Area.H/2
	for _, o := range p.outputs {
		if cx >= o.Rect.X && cx < o.Rect.X+o.Rect.W && cy >= o.Rect.Y && cy < o.Rect.Y+o.Rect.H {
			st.Output = o.Name
		}
	}
	c.grid.mu.Lock()
	if !c.grid.seq.Active(gridNow()) {
		// Ended (Super released) while the window was being placed.
		c.grid.mu.Unlock()
		return GridState{}, nil
	}
	c.grid.gen++
	gen := c.grid.gen
	c.grid.shown = st
	wait := time.Until(c.grid.seq.Deadline())
	if c.grid.timer != nil {
		c.grid.timer.Stop()
	}
	c.grid.timer = time.AfterFunc(max(wait, 0)+10*time.Millisecond, func() { c.gridExpire(gen) })
	c.grid.mu.Unlock()
	c.Broadcast("grid", st)
	return st, nil
}

// gridExpire ends a sequence nobody ended (no Super release came: niri,
// or a key sequence too quick for sway's mode).
func (c *Core) gridExpire(gen uint64) {
	c.grid.mu.Lock()
	cur := c.grid.gen == gen
	c.grid.mu.Unlock()
	if cur {
		c.gridEnd()
	}
}

// gridEnd ends the sequence: the hint goes away and the compositor
// leaves the grid's key mode if it is still in it. Both are sent every
// time (cheap), so a mode left behind is cleared by the next key.
func (c *Core) gridEnd() {
	c.grid.mu.Lock()
	c.grid.seq.End()
	c.grid.gen++
	if c.grid.timer != nil {
		c.grid.timer.Stop()
		c.grid.timer = nil
	}
	was := c.grid.shown.Active
	c.grid.shown = GridState{}
	c.grid.mu.Unlock()
	if gk, ok := c.Comp.(compositor.GridKeys); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := gk.EndGridKeys(ctx); err != nil {
			log.Printf("grid keys: %v", err)
		}
		cancel()
	}
	if was {
		c.Broadcast("grid", GridState{})
	}
}

// EndStaleGridKeys leaves the grid's key mode at the daemon's start: a
// daemon restarted (basalt-shell-ui restart, a crash brought back by its
// user unit) during a sequence never ended it, and sway would run only
// the grid's bindings until Super or Escape is pressed. sway is asked
// only when it is still in that mode.
func (c *Core) EndStaleGridKeys(ctx context.Context) {
	if gk, ok := c.Comp.(compositor.GridKeys); ok {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := gk.EndGridKeys(ctx); err != nil {
			log.Printf("grid keys at start: %v", err)
		}
	}
}

// GridShown is the hint's state now (the UI asks when it connects).
func (c *Core) GridShown() GridState {
	c.grid.mu.Lock()
	defer c.grid.mu.Unlock()
	return c.grid.shown
}
