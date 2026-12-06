package shell

import (
	"context"
	"log"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Applications that draw their own title bar ask the compositor to
// maximize or minimize their window, or to show its window menu. sway has
// none of these; Basalt OS's SwayFX hands the request to the shell, which
// does it as from its own keys and menu. An application can only act on
// the window that asked, and it never gets the keyboard that way.

// An application gets at most askedMax requests through in askedWindow:
// every one that is acted upon is written to the activity log.
const (
	askedMax    = 10
	askedWindow = 10 * time.Second
)

// requestAllowed counts a request of window id against that bound.
func (c *Core) requestAllowed(id string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var recent []time.Time
	for _, t := range c.asked[id] {
		if now.Sub(t) < askedWindow {
			recent = append(recent, t)
		}
	}
	ok := len(recent) < askedMax
	if ok {
		recent = append(recent, now)
	}
	if c.asked == nil {
		c.asked = map[string][]time.Time{}
	}
	c.asked[id] = recent
	return ok
}

// windowRequest acts on what an application asked for its own window.
func (c *Core) windowRequest(ctx context.Context, ev compositor.Event) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var win *compositor.Window
	for _, w := range c.Refresh(ctx).Windows {
		if w.ID == ev.Window {
			win = &w
			break
		}
	}
	if win == nil {
		return
	}
	state := ""
	switch ev.Request {
	case compositor.RequestMenu:
		if c.requestAllowed(win.ID, time.Now()) {
			c.Broadcast("window-menu", map[string]any{"window": win.ID, "x": ev.X, "y": ev.Y})
		}
		return
	case compositor.RequestMaximize:
		if win.State == "maximized" {
			c.setMaximized(ctx, win.ID, true)
		} else {
			state = "maximized"
		}
	case compositor.RequestUnmaximize:
		// Only out of maximized: a snapped window, or one on the grid,
		// is not, whatever its application thinks.
		if win.State == "maximized" {
			state = "normal"
		} else {
			// It thinks it is: the daemon was restarted since.
			c.setMaximized(ctx, win.ID, false)
		}
	case compositor.RequestMinimize:
		if win.State != "minimized" {
			state = "minimized"
		}
	case compositor.RequestUnminimize:
		if win.State == "minimized" {
			state = "normal"
		}
	}
	if state == "" || !c.requestAllowed(win.ID, time.Now()) {
		return
	}
	m := Meta{Origin: "ui", Actor: "window", own: true}
	call := Call{Action: "window.set_state", Args: map[string]any{"window": win.ID, "state": state}}
	if _, err := c.executeNow(ctx, m, []Call{call}); err != nil {
		log.Printf("window request %s: %v", ev.Request, err)
	}
}

// place moves window id to r; its application is told when it was (was)
// or becomes (is) maximized, where the compositor can.
func (c *Core) place(ctx context.Context, id string, r compositor.Rect, was, is bool) error {
	if m, ok := c.Comp.(compositor.Maximizer); ok && (was || is) {
		return m.MoveResizeMaximized(ctx, id, r, is)
	}
	return c.Comp.MoveResize(ctx, id, r)
}

// setMaximized tells the application of window id whether the shell
// holds it maximized, where the compositor can.
func (c *Core) setMaximized(ctx context.Context, id string, on bool) {
	m, ok := c.Comp.(compositor.Maximizer)
	if !ok {
		return
	}
	if err := m.SetMaximized(ctx, id, on); err != nil {
		log.Printf("maximized state: %v", err)
	}
}
