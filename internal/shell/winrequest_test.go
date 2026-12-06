package shell

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

func ask(c *Core, id, req string) {
	c.windowRequest(context.Background(), compositor.Event{Kind: "request", Window: id, Request: req})
}

// The buttons of an application's own title bar: the window that asked
// changes its state, its application is told, and the keyboard stays
// where it is.
func TestWindowRequests(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	c.Refresh(context.Background())
	// Window 2 is not the focused one.
	ask(c, "2", compositor.RequestMaximize)
	c.Refresh(context.Background())
	if got := lastMove(t, fk); got != "move 2 0 40 1920 1040" {
		t.Errorf("maximize: %s", got)
	}
	if s := stateOfWin(c, "2"); s != "maximized" {
		t.Errorf("state %q after maximize", s)
	}
	if !slices.Contains(fk.ToldLog(), "2 true") {
		t.Errorf("the application was not told: %v", fk.ToldLog())
	}
	ask(c, "2", compositor.RequestUnmaximize)
	c.Refresh(context.Background())
	if got := lastMove(t, fk); got != "move 2 300 200 900 600" {
		t.Errorf("unmaximize: %s", got)
	}
	if s := stateOfWin(c, "2"); s != "" {
		t.Errorf("state %q after unmaximize", s)
	}
	if !slices.Contains(fk.ToldLog(), "2 false") {
		t.Errorf("the application was not told: %v", fk.ToldLog())
	}
	if slices.Contains(fk.CallLog(), "focus 2") {
		t.Errorf("a request took the keyboard: %v", fk.CallLog())
	}
	// A window that is gone, and one that is not maximized.
	n := len(moves(fk))
	ask(c, "99", compositor.RequestMaximize)
	ask(c, "2", compositor.RequestUnmaximize)
	if len(moves(fk)) != n {
		t.Errorf("moved: %v", moves(fk)[n:])
	}
}

func moves(fk interface{ CallLog() []string }) []string {
	var out []string
	for _, s := range fk.CallLog() {
		if strings.HasPrefix(s, "move ") {
			out = append(out, s)
		}
	}
	return out
}

// A snapped window does not restore because its application thinks it is
// maximized, and a window moved out of the maximized state tells it.
func TestWindowLeavesMaximized(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	ctx := context.Background()
	c.Refresh(ctx)
	ask(c, "2", compositor.RequestMaximize)
	c.Refresh(ctx)
	// The person drags it away.
	fk.Lock()
	fk.Wins[1].Rect.X += 200
	fk.Unlock()
	c.mu.Lock()
	p := c.placed["2"]
	p.Since = time.Now().Add(-time.Minute)
	c.placed["2"] = p
	c.mu.Unlock()
	c.Refresh(ctx)
	if !slices.Contains(fk.ToldLog(), "2 false") {
		t.Errorf("the application was not told: %v", fk.ToldLog())
	}
	if _, err := c.Execute(ctx, "test", []Call{{Action: "window.set_state", Args: map[string]any{"window": "2", "state": "left"}}}); err != nil {
		t.Fatal(err)
	}
	c.Refresh(ctx)
	n := len(moves(fk))
	ask(c, "2", compositor.RequestUnmaximize)
	if len(moves(fk)) != n {
		t.Errorf("a snapped window moved: %v", moves(fk)[n:])
	}
}

// An application cannot flood the desktop (or the activity log).
func TestWindowRequestsBounded(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	c.Refresh(context.Background())
	for i := range 40 {
		req := compositor.RequestMaximize
		if i%2 == 1 {
			req = compositor.RequestUnmaximize
		}
		ask(c, "2", req)
	}
	if n := len(moves(fk)); n > askedMax {
		t.Errorf("%d moves, at most %d", n, askedMax)
	}
	// The bound is per window, and it passes.
	ask(c, "1", compositor.RequestMaximize)
	if got := lastMove(t, fk); !strings.HasPrefix(got, "move 1 ") {
		t.Errorf("another window: %s", got)
	}
	if !c.requestAllowed("2", time.Now().Add(2*askedWindow)) {
		t.Error("still refused later")
	}
}

// The window menu an application asks for goes to the shell UI.
func TestWindowMenuRequest(t *testing.T) {
	c, _, _ := newCore(t)
	c.Refresh(context.Background())
	ch, stop := c.Subscribe()
	defer stop()
	c.windowRequest(context.Background(), compositor.Event{Kind: "request", Window: "2", Request: compositor.RequestMenu, X: 320, Y: 240})
	for {
		select {
		case ev := <-ch:
			if ev.Event != "window-menu" {
				continue
			}
			if got := fmt.Sprint(ev.Data); got != "map[window:2 x:320 y:240]" {
				t.Errorf("window-menu %s", got)
			}
			return
		case <-time.After(2 * time.Second):
			t.Fatal("no window-menu event")
		}
	}
}

// A dialog keeps its size: no maximize, snap or grid from the shell, and
// arranging a workspace leaves it alone. Its own maximize button works.
func TestDialogsKeepTheirSize(t *testing.T) {
	c, fk, _ := newCore(t)
	noDock(c)
	fk.Lock()
	fk.Wins[1].Parent = "1"
	fk.Unlock()
	ctx := context.Background()
	c.Refresh(ctx)
	for _, st := range []string{"maximized", "left", "right", "grid"} {
		args := map[string]any{"window": "2", "state": st}
		if st == "grid" {
			args["cells"] = "0,0"
		}
		if _, err := c.Execute(ctx, "test", []Call{{Action: "window.set_state", Args: args}}); err == nil {
			t.Errorf("%s: a dialog was placed", st)
		}
	}
	if _, err := c.Execute(ctx, "test", []Call{{Action: "windows.arrange", Args: map[string]any{"layout": "grid"}}}); err != nil {
		t.Fatal(err)
	}
	for _, m := range moves(fk) {
		if strings.HasPrefix(m, "move 2 ") {
			t.Errorf("arrange moved the dialog: %s", m)
		}
	}
	ask(c, "2", compositor.RequestMaximize)
	if got := lastMove(t, fk); got != "move 2 0 40 1920 1040" {
		t.Errorf("its own maximize button: %s", got)
	}
}
