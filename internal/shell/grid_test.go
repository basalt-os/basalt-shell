package shell

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/compositor/fake"
	"github.com/basalt-os/basalt-shell/internal/dock"
)

// noDock turns the dock off, for tests of placements on a compositor
// without workspace areas (the fake, like niri) that predate the dock.
func noDock(c *Core) {
	c.dock.mu.Lock()
	c.dock.settings, c.dock.loaded = dock.Settings{Version: 1, Position: dock.Bottom, IconSize: dock.DefaultIcon, Visibility: dock.Off}, true
	c.dock.mu.Unlock()
}

func setDock(c *Core, pos, vis, display string) {
	c.dock.mu.Lock()
	c.dock.settings, c.dock.loaded = dock.Settings{Version: 1, Position: pos, IconSize: dock.DefaultIcon, Visibility: vis, Display: display}, true
	c.dock.mu.Unlock()
}

// lastMove is the last placement the fake compositor was asked for.
func lastMove(t *testing.T, fk *fake.Adapter) string {
	t.Helper()
	for i := len(fk.CallLog()) - 1; i >= 0; i-- {
		if strings.HasPrefix(fk.CallLog()[i], "move ") {
			return fk.CallLog()[i]
		}
	}
	t.Fatalf("no placement: %v", fk.CallLog())
	return ""
}

// A fake clock for the sequence.
func fakeGridClock(t *testing.T) func(time.Duration) {
	t.Helper()
	now := time.Unix(5000, 0)
	old := gridNow
	gridNow = func() time.Time { return now }
	t.Cleanup(func() { gridNow = old })
	return func(d time.Duration) { now = now.Add(d) }
}

func stateOfWin(c *Core, id string) string {
	for _, w := range c.DesktopState().Windows {
		if w.ID == id {
			return w.State
		}
	}
	return "gone"
}

// The keypad keys on the default 3x3 grid of a 1920x1080 display, panel
// at the top (40), no dock: cells, spans with a second digit, restore.
func TestGridKeys(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	advance := fakeGridClock(t)
	ctx := context.Background()
	c.Refresh(ctx)
	key := func(k string) GridState {
		t.Helper()
		st, err := c.GridKey(ctx, k)
		if err != nil {
			t.Fatalf("key %s: %v", k, err)
		}
		c.Refresh(ctx)
		return st
	}
	// Columns 0, 642, 1284 (636 wide); rows 40, 388, 737 (342, 343, 343).
	st := key("7")
	if got := lastMove(t, fk); got != "move 1 0 40 636 342" {
		t.Errorf("7: %s", got)
	}
	if !st.Active || st.Cols != 3 || st.Rows != 3 || st.Output != "Virtual-1" || st.Cells.String() != "0,0,1,1" {
		t.Errorf("hint after 7: %+v", st)
	}
	if s := stateOfWin(c, "1"); s != "grid" {
		t.Errorf("state %q", s)
	}
	advance(300 * time.Millisecond)
	key("9")
	if got := lastMove(t, fk); got != "move 1 0 40 1920 342" {
		t.Errorf("7 then 9: %s", got)
	}
	// Super released: the next digit is a new sequence.
	key("end")
	if c.GridShown().Active {
		t.Error("hint still shown after Super was released")
	}
	if !strings.Contains(strings.Join(fk.CallLog(), ","), "gridkeys end") {
		t.Error("the key mode was not left")
	}
	for _, k := range []struct{ a, b, want string }{
		{"4", "6", "move 1 0 388 1920 343"},
		{"7", "1", "move 1 0 40 636 1040"},
		{"1", "9", "move 1 0 40 1920 1040"},
		{"7", "5", "move 1 0 40 1278 691"},
	} {
		key(k.a)
		advance(200 * time.Millisecond)
		key(k.b)
		if got := lastMove(t, fk); got != k.want {
			t.Errorf("%s then %s: %s, want %s", k.a, k.b, got, k.want)
		}
		key("end")
	}
	// The timeout: a digit after it is a cell of its own.
	key("3")
	advance(2 * time.Second)
	key("9")
	if got := lastMove(t, fk); got != "move 1 1284 40 636 342" {
		t.Errorf("9 after the timeout: %s", got)
	}
	// Restore brings back the geometry from before the first placement.
	key("end")
	key("0")
	if got := lastMove(t, fk); got != "move 1 100 100 800 500" {
		t.Errorf("restore: %s", got)
	}
	if s := stateOfWin(c, "1"); s != "" {
		t.Errorf("state after restore %q", s)
	}
	// Enter maximizes and restores.
	key("enter")
	if got := lastMove(t, fk); got != "move 1 0 40 1920 1040" {
		t.Errorf("enter: %s", got)
	}
	key("enter")
	if got := lastMove(t, fk); got != "move 1 100 100 800 500" {
		t.Errorf("enter again: %s", got)
	}
}

// The sequence ends by itself: the hint goes away and the key mode is
// left even when no Super release comes.
func TestGridTimeoutNeverSticks(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	ctx := context.Background()
	c.Refresh(ctx)
	var shown []bool
	c.grid.mu.Lock()
	c.grid.seq.Timeout = 50 * time.Millisecond
	c.grid.mu.Unlock()
	if _, err := c.GridKey(ctx, "5"); err != nil {
		t.Fatal(err)
	}
	shown = append(shown, c.GridShown().Active)
	deadline := time.Now().Add(2 * time.Second)
	for c.GridShown().Active && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !shown[0] || c.GridShown().Active {
		t.Fatalf("hint before %v, after %v", shown[0], c.GridShown().Active)
	}
	// The key mode is left by the timer's goroutine: read the calls under
	// the fake's lock, and give it the moment between the hint going and
	// the call.
	for !strings.Contains(strings.Join(fk.CallLog(), ","), "gridkeys end") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if calls := fk.CallLog(); !strings.Contains(strings.Join(calls, ","), "gridkeys end") {
		t.Errorf("the key mode was not left: %v", calls)
	}
}

// Plus and minus: one column wider or narrower, against the edge.
func TestGridWiden(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	fakeGridClock(t)
	ctx := context.Background()
	c.Refresh(ctx)
	for _, k := range []struct{ key, want string }{
		{"9", "move 1 1284 40 636 342"},
		{"add", "move 1 642 40 1278 342"},
		{"add", "move 1 0 40 1920 342"},
		{"sub", "move 1 0 40 1278 342"},
	} {
		if _, err := c.GridKey(ctx, k.key); err != nil {
			t.Fatal(err)
		}
		c.Refresh(ctx)
		if got := lastMove(t, fk); got != k.want {
			t.Errorf("%s: %s, want %s", k.key, got, k.want)
		}
	}
	// A window not on the grid widens from the cell under its center
	// (foot at 100,100 800x500: center 500,350, the top left cell).
	c2, fk2, _ := newCore(t)
	noDock(c2)
	c2.Refresh(ctx)
	if _, err := c2.GridKey(ctx, "add"); err != nil {
		t.Fatal(err)
	}
	if got := lastMove(t, fk2); got != "move 1 0 40 1278 342" {
		t.Errorf("add from a free window: %s", got)
	}
}

// The work area leaves out the panel (top or bottom) and an always shown
// dock at each edge; an auto hidden dock reserves nothing.
func TestGridWorkAreaWithDock(t *testing.T) {
	for _, c := range []struct {
		pos, vis string
		panel    string
		want     string
	}{
		// Dock zone at 48 px icons: 8 + 64 + 8 = 80.
		{dock.Bottom, dock.Always, "top", "move 1 0 40 1920 960"},
		{dock.Left, dock.Always, "top", "move 1 80 40 1840 1040"},
		{dock.Right, dock.Always, "top", "move 1 0 40 1840 1040"},
		{dock.Bottom, dock.AutoHide, "top", "move 1 0 40 1920 1040"},
		{dock.Bottom, dock.Always, "bottom", "move 1 0 0 1920 960"},
		{dock.Left, dock.Always, "bottom", "move 1 80 0 1840 1040"},
	} {
		core, fk, _ := newCore(t)
		setDock(core, c.pos, c.vis, "")
		ctx := context.Background()
		if c.panel == "bottom" {
			if _, err := core.Execute(ctx, "ui", []Call{{Action: "theme.set_tokens", Args: map[string]any{"tokens": map[string]any{"panel.position": "bottom"}}}}); err != nil {
				t.Fatal(err)
			}
		}
		core.Refresh(ctx)
		if _, err := core.Execute(ctx, "ui", []Call{{Action: "window.set_state", Args: map[string]any{"window": "foot", "state": "grid", "cells": "0,0,3,3"}}}); err != nil {
			t.Fatal(err)
		}
		if got := lastMove(t, fk); got != c.want {
			t.Errorf("dock %s %s, panel %s: %s, want %s", c.pos, c.vis, c.panel, got, c.want)
		}
	}
}

// Two displays at different scales side by side (a 2560x1600 panel at
// 150 percent is 1707x1067 logical; an ultrawide 2560x1080 at 100 next
// to it): each window is placed on its own display's grid, in logical
// pixels, and the ultrawide may have its own column count.
func TestGridMixedScalesAndWide(t *testing.T) {
	c, fk, _ := newCore(t)
	setDock(c, dock.Bottom, dock.Always, "eDP-1")
	fk.Outs = []compositor.Output{
		{Name: "eDP-1", Rect: compositor.Rect{X: 0, Y: 0, W: 1707, H: 1067}, Scale: 1.5, Focused: true},
		{Name: "DP-1", Rect: compositor.Rect{X: 1707, Y: 0, W: 2560, H: 1080}, Scale: 1},
	}
	fk.Spaces[1].Output = "DP-1"
	fk.Wins[1].Workspace = "11"
	fk.Wins[1].Rect = compositor.Rect{X: 2000, Y: 200, W: 900, H: 600}
	ctx := context.Background()
	if _, err := c.Execute(ctx, "ui", []Call{{Action: "theme.set_tokens", Args: map[string]any{"tokens": map[string]any{"window.gridWideColumns": 4.0}}}}); err != nil {
		t.Fatal(err)
	}
	c.Refresh(ctx)
	place := func(win, cells string) string {
		t.Helper()
		if _, err := c.Execute(ctx, "ui", []Call{{Action: "window.set_state", Args: map[string]any{"window": win, "state": "grid", "cells": cells}}}); err != nil {
			t.Fatalf("%s %s: %v", win, cells, err)
		}
		return lastMove(t, fk)
	}
	// Laptop: 1707 wide, panel 40, dock 80 at the bottom: 947 high.
	// (1707+6)/3 = 571: the right column starts at 1142 and ends at 1707.
	if got := place("1", "2,0"); got != "move 1 1142 40 565 311" {
		t.Errorf("laptop top right: %s", got)
	}
	if got := place("1", "0,0,3,3"); got != "move 1 0 40 1707 947" {
		t.Errorf("laptop whole: %s", got)
	}
	// Ultrawide, 4 columns, no dock there: (2560+6)/4 = 641.5.
	if got := place("2", "0,0"); got != "move 2 1707 40 635 342" {
		t.Errorf("ultrawide first cell: %s", got)
	}
	if got := place("2", "3,0,1,3"); got != "move 2 3631 40 636 1040" {
		t.Errorf("ultrawide last column: %s", got)
	}
	if _, err := c.Execute(ctx, "ui", []Call{{Action: "window.set_state", Args: map[string]any{"window": "2", "state": "grid", "cells": "4,0"}}}); err == nil {
		t.Error("a cell outside the 4 column grid was accepted")
	}
}

// The grid off: the keys and the action refuse, nothing moves.
func TestGridOff(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	if _, err := c.Execute(ctx, "ui", []Call{{Action: "theme.set_tokens", Args: map[string]any{"tokens": map[string]any{"window.grid": false}}}}); err != nil {
		t.Fatal(err)
	}
	c.Refresh(ctx)
	n := len(fk.CallLog())
	if _, err := c.GridKey(ctx, "7"); err == nil {
		t.Error("key accepted with the grid off")
	}
	for _, call := range fk.CallLog()[n:] {
		if strings.HasPrefix(call, "move ") {
			t.Errorf("moved with the grid off: %v", fk.CallLog()[n:])
		}
	}
	if c.GridShown().Active {
		t.Error("hint shown with the grid off")
	}
}

// Maximize, the snapped halves and the grid share one work area on a
// compositor that reports no workspace area (niri, the fake): the output
// minus the panel and an always shown dock (the dock and grid branches
// meet in windowArea). The maximized window is the whole grid, the
// halves start at the area's edges and reach its other side, and an
// auto hiding dock leaves the whole height.
func TestWorkAreaSharedByMaximizeSnapAndGrid(t *testing.T) {
	for _, c := range []struct {
		pos, vis string
		area     compositor.Rect
	}{
		{dock.Bottom, dock.Always, compositor.Rect{X: 0, Y: 40, W: 1920, H: 960}},
		{dock.Left, dock.Always, compositor.Rect{X: 80, Y: 40, W: 1840, H: 1040}},
		{dock.Right, dock.Always, compositor.Rect{X: 0, Y: 40, W: 1840, H: 1040}},
		{dock.Bottom, dock.AutoHide, compositor.Rect{X: 0, Y: 40, W: 1920, H: 1040}},
	} {
		core, fk, _ := newCore(t)
		setDock(core, c.pos, c.vis, "")
		ctx := context.Background()
		core.Refresh(ctx)
		place := func(state, cells string) compositor.Rect {
			t.Helper()
			args := map[string]any{"window": "foot", "state": state}
			if cells != "" {
				args["cells"] = cells
			}
			if _, err := core.Execute(ctx, "ui", []Call{{Action: "window.set_state", Args: args}}); err != nil {
				t.Fatalf("%s: %v", state, err)
			}
			var r compositor.Rect
			var id string
			if _, err := fmtSscan(lastMove(t, fk), &id, &r); err != nil {
				t.Fatal(err)
			}
			return r
		}
		full := place("grid", "0,0,3,3")
		if full != c.area {
			t.Errorf("%s %s: grid %+v, want %+v", c.pos, c.vis, full, c.area)
		}
		if m := place("maximized", ""); m != full {
			t.Errorf("%s %s: maximized %+v, grid %+v", c.pos, c.vis, m, full)
		}
		l := place("left", "")
		if l.X != c.area.X || l.Y != c.area.Y || l.H != c.area.H || l.W >= c.area.W {
			t.Errorf("%s %s: left %+v in %+v", c.pos, c.vis, l, c.area)
		}
		r := place("right", "")
		if r.X+r.W != c.area.X+c.area.W || r.Y != c.area.Y || r.H != c.area.H || r.X <= l.X {
			t.Errorf("%s %s: right %+v in %+v", c.pos, c.vis, r, c.area)
		}
	}
}

// fmtSscan reads the fake compositor's "move ID X Y W H".
func fmtSscan(s string, id *string, r *compositor.Rect) (int, error) {
	return fmt.Sscanf(s, "move %s %d %d %d %d", id, &r.X, &r.Y, &r.W, &r.H)
}

// A daemon that starts (after basalt-shell-ui restart, or a crash its
// user unit brought back) leaves a grid key mode the one before it left
// behind.
func TestGridModeEndedAtDaemonStart(t *testing.T) {
	c, fk, _ := newCore(t)
	c.EndStaleGridKeys(context.Background())
	if len(fk.CallLog()) == 0 || fk.CallLog()[len(fk.CallLog())-1] != "gridkeys end" {
		t.Fatalf("calls %v", fk.CallLog())
	}
}

// The grid keys reach the daemon through the shell UI; right after agent
// input (an agent in a control session pressing them) they do not move
// or resize the window, and leaving the grid stays possible.
func TestGridKeyAfterAgentInput(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	fakeGridClock(t)
	ctx := context.Background()
	c.Refresh(ctx)
	ui := netSession(c, RoleUI)
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	moves := func() int {
		n := 0
		for _, call := range fk.CallLog() {
			if strings.HasPrefix(call, "move ") || strings.HasPrefix(call, "state ") {
				n++
			}
		}
		return n
	}
	before := moves()
	for _, k := range []string{"7", "enter", "0", "add"} {
		if _, err := netCall(ui, "grid.key", map[string]any{"key": k}); err == nil || !strings.Contains(err.Error(), "agent input") {
			t.Errorf("grid key %s right after agent input: %v", k, err)
		}
	}
	if moves() != before {
		t.Fatalf("the window moved right after agent input: %v", fk.CallLog())
	}
	for _, k := range []string{"escape", "end"} {
		if _, err := netCall(ui, "grid.key", map[string]any{"key": k}); err != nil {
			t.Errorf("leaving the grid with %s: %v", k, err)
		}
	}
	if !strings.Contains(auditText(c), "grid.key refused right after agent input") {
		t.Fatal("the refusal is not in the activity log")
	}
	// Once the input is old enough, the keys work again.
	c.mu.Lock()
	c.lastInput = time.Now().Add(-2 * InputQuiet)
	c.mu.Unlock()
	if _, err := netCall(ui, "grid.key", map[string]any{"key": "7"}); err != nil {
		t.Fatal(err)
	}
	if moves() == before {
		t.Fatal("the key did not move the window")
	}
}

// gridCalls follows the fake compositor's calls from a mark.
type gridCalls struct {
	fk   *fake.Adapter
	from int
}

// mark starts counting from now.
func (g *gridCalls) mark() { g.from = len(g.fk.CallLog()) }

// since is the calls after the mark.
func (g *gridCalls) since() []string {
	all := g.fk.CallLog()
	if g.from > len(all) {
		return nil
	}
	return all[g.from:]
}

// has waits up to 3 s for a call after the mark.
func (g *gridCalls) has(call string) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(g.since(), ","), call) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// A placement slower than the sequence's timeout (a busy compositor)
// still leaves the grid's key mode: before, the key returned with the
// sequence timed out and nobody ended it, and sway stayed in the mode
// (Alt+Tab and the workspace keys unbound) until Super or Escape.
func TestGridSlowPlacementEndsMode(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	ctx := context.Background()
	c.Refresh(ctx)
	c.grid.mu.Lock()
	// Any placement is slower than this.
	c.grid.seq.Timeout = time.Nanosecond
	c.grid.mu.Unlock()
	calls := &gridCalls{fk: fk}
	calls.mark()
	if _, err := c.GridKey(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastMove(t, fk), "move 1 ") {
		t.Fatalf("not placed: %v", fk.CallLog())
	}
	if !calls.has("gridkeys end") {
		t.Fatalf("the key mode was not left: %v", fk.CallLog())
	}
	if c.GridShown().Active {
		t.Fatal("hint still shown")
	}
}

// A grid key the daemon refuses (right after agent input) or cannot use
// (no focused window, an unknown key) leaves the key mode the binding
// entered.
func TestGridRefusedKeyEndsMode(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	fakeGridClock(t)
	ctx := context.Background()
	c.Refresh(ctx)
	ui := netSession(c, RoleUI)
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	calls := &gridCalls{fk: fk}
	calls.mark()
	if _, err := netCall(ui, "grid.key", map[string]any{"key": "1"}); err == nil {
		t.Fatal("not refused")
	}
	if !calls.has("gridkeys end") {
		t.Fatalf("refused key: the key mode was not left: %v", fk.CallLog())
	}
	c.mu.Lock()
	c.lastInput = time.Time{}
	c.mu.Unlock()
	calls.mark()
	if _, err := c.GridKey(ctx, "x"); err == nil {
		t.Fatal("unknown key accepted")
	}
	if !calls.has("gridkeys end") {
		t.Fatalf("unknown key: the key mode was not left: %v", fk.CallLog())
	}
}

// The watchdog: sway reports its grid key mode and no sequence keeps it
// (the key never reached the daemon, or the daemon missed its end): the
// mode is left and the hint hidden within the timeout plus the grace,
// under 2 s, and it counts as a bug. A sequence that goes on is not cut;
// a mode left in time disarms it.
func TestGridWatchdog(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	ctx := context.Background()
	c.Refresh(ctx)
	if wingridTimeout := 1200 * time.Millisecond; wingridTimeout+gridWatchdogGrace >= 2*time.Second {
		t.Fatalf("the watchdog fires %v after the last key, not under 2 s", wingridTimeout+gridWatchdogGrace)
	}
	old := gridWatchdogGrace
	gridWatchdogGrace = 100 * time.Millisecond
	t.Cleanup(func() { gridWatchdogGrace = old })

	// No sequence at all: the mode alone.
	calls := &gridCalls{fk: fk}
	calls.mark()
	start := time.Now()
	c.gridModeChanged("basalt-grid")
	if !calls.has("gridkeys end") {
		t.Fatalf("the watchdog did not leave the mode: %v", fk.CallLog())
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("left after %v", d)
	}
	c.grid.mu.Lock()
	bugs := c.grid.bugs
	c.grid.mu.Unlock()
	if bugs != 1 {
		t.Fatalf("bugs %d", bugs)
	}
	c.gridModeChanged("default")

	// The hint shown with its own timer gone (an end that never came).
	c.grid.mu.Lock()
	c.grid.shown = GridState{Active: true}
	c.grid.mu.Unlock()
	calls.mark()
	c.gridModeChanged("basalt-grid")
	if !calls.has("gridkeys end") || c.GridShown().Active {
		t.Fatalf("hint %v, calls %v", c.GridShown().Active, fk.CallLog())
	}
	c.gridModeChanged("default")

	// The mode left in time: nothing happens.
	calls.mark()
	c.gridModeChanged("basalt-grid")
	c.gridModeChanged("default")
	time.Sleep(1500 * time.Millisecond)
	if strings.Contains(strings.Join(calls.since(), ","), "gridkeys end") {
		t.Fatalf("the watchdog fired after the mode was left: %v", fk.CallLog())
	}
	c.grid.mu.Lock()
	bugs = c.grid.bugs
	c.grid.mu.Unlock()
	if bugs != 2 {
		t.Fatalf("bugs %d", bugs)
	}
}

// The watchdog leaves a sequence that goes on alone: a second digit 1 s
// after the first keeps the mode past the first digit's timeout, and the
// sequence's own end leaves it, not the watchdog.
func TestGridWatchdogWaitsForSequence(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	ctx := context.Background()
	c.Refresh(ctx)
	old := gridWatchdogGrace
	gridWatchdogGrace = 300 * time.Millisecond
	t.Cleanup(func() { gridWatchdogGrace = old })
	calls := &gridCalls{fk: fk}
	calls.mark()
	if _, err := c.GridKey(ctx, "7"); err != nil {
		t.Fatal(err)
	}
	c.gridModeChanged("basalt-grid")
	time.Sleep(time.Second)
	if strings.Contains(strings.Join(calls.since(), ","), "gridkeys end") {
		t.Fatalf("ended during the sequence: %v", calls.since())
	}
	if st, err := c.GridKey(ctx, "9"); err != nil || !st.Active || st.Cells.Cols != 3 {
		t.Fatalf("second digit: %+v %v", st, err)
	}
	if !calls.has("gridkeys end") {
		t.Fatalf("the sequence did not end: %v", calls.since())
	}
	// sway reports the mode it was asked to leave.
	c.gridModeChanged("default")
	time.Sleep(600 * time.Millisecond)
	c.grid.mu.Lock()
	bugs := c.grid.bugs
	c.grid.mu.Unlock()
	if bugs != 0 {
		t.Fatalf("the watchdog intervened in a sequence that went on: %d", bugs)
	}
}
