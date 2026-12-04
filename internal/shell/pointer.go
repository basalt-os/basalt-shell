package shell

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/pointer"
	"github.com/basalt-os/basalt-shell/internal/shortcuts"
)

// Mouse and touchpad: Settings, Mouse and touchpad (the Settings
// program), quick settings' touchpad tile, the touchpad keys
// (XF86TouchpadToggle, On, Off) and the "Turn the touchpad on or off"
// shortcut. The person's settings live in ~/.config/basalt/pointer.json
// (internal/pointer, written only here) and reach the session at run time
// through the compositor adapter: when the daemon starts, when the person
// changes them, and for devices plugged in later (sway keeps its type
// settings for them; niri reads its managed include).
//
// The way back. A touchpad turned off while it is the only pointing
// device leaves the keyboard ways to turn it on (the tile under Super+S,
// the touchpad key, the shortcut), and a notification says so; so does
// unplugging the last mouse while the touchpad is off. A session that
// starts with the touchpad off and no mouse keeps it on (KeepOnAtStart):
// the saved choice is unchanged, and the next toggle applies again.
//
// Who may do what: the person (the shell UI, Settings) changes them, not
// right after agent input; agents read the coarse pointer.status only
// (a touchpad, and whether it is on), and no typed action or MCP tool
// changes them.

type ptrState struct {
	mu       sync.Mutex
	loaded   bool
	settings pointer.Settings
	problems []string
	// keepOn: this session started with the touchpad off and no mouse,
	// so it was left on (cleared by the person's next change).
	keepOn bool
	// stranded: the last check found the touchpad off and no mouse (the
	// notification goes out once per time it happens).
	stranded bool
	applyErr string
	// timer debounces the compositor's input events.
	timer *time.Timer
}

func (c *Core) pointerAdapter() compositor.PointerDevices {
	p, _ := c.Comp.(compositor.PointerDevices)
	return p
}

func (c *Core) ptrPath() string { return pointer.Path(c.ConfigDir) }

func (c *Core) ptrSettings() pointer.Settings {
	c.ptr.mu.Lock()
	defer c.ptr.mu.Unlock()
	if !c.ptr.loaded {
		s, problems, err := pointer.Load(c.ptrPath())
		if err != nil {
			problems = append(problems, err.Error())
		}
		c.ptr.settings, c.ptr.problems, c.ptr.loaded = s, problems, true
	}
	return c.ptr.settings
}

func (c *Core) ptrDevices(ctx context.Context) compositor.PointerInfo {
	p := c.pointerAdapter()
	if p == nil {
		return compositor.PointerInfo{Devices: []compositor.InputDevice{}}
	}
	info, err := p.PointerDevices(ctx)
	if err != nil || info.Devices == nil {
		info.Devices = []compositor.InputDevice{}
	}
	return info
}

// ApplyPointer puts the person's settings on the session when the daemon
// starts, keeping the touchpad on when it is the only pointing device.
func (c *Core) ApplyPointer(ctx context.Context) {
	p := c.pointerAdapter()
	if p == nil {
		return
	}
	s := c.ptrSettings()
	info := c.ptrDevices(ctx)
	keep := pointer.KeepOnAtStart(s, info)
	err := p.SetPointer(ctx, pointer.Config(s, keep))
	c.ptr.mu.Lock()
	c.ptr.keepOn = keep
	c.ptr.applyErr = ""
	if err != nil {
		c.ptr.applyErr = err.Error()
	}
	c.ptr.mu.Unlock()
	if keep {
		log.Printf("pointer: the touchpad was turned off, but no mouse is connected: left on for this session")
		_, _ = c.Audit.Append(actPointer, "apply", "daemon", "touchpad left on: no other pointing device at the start", map[string]any{"touchpad_on": true})
		c.Broadcast("notify", map[string]any{"summary": i18n.G("The touchpad is on"),
			"body":    i18n.G("You turned it off, but no mouse is connected. Turn it off again in quick settings (Super+S) or with the touchpad key."),
			"urgency": "normal", "app": "Basalt", "page": "pointer"})
	}
	c.ptrCheck(ctx, false)
}

// PointerChanged follows the compositor's input events (a device plugged
// in or out), debounced.
func (c *Core) pointerChanged(ctx context.Context) {
	c.ptr.mu.Lock()
	if c.ptr.timer != nil {
		c.ptr.timer.Stop()
	}
	c.ptr.timer = time.AfterFunc(300*time.Millisecond, func() { c.ptrCheck(ctx, true) })
	c.ptr.mu.Unlock()
}

// ptrCheck sends the state to the shell UI and Settings, and tells the
// person when the touchpad is off and no other pointing device is left
// (notify: only for a change of devices or of the setting, not at start
// where KeepOnAtStart already decided).
func (c *Core) ptrCheck(ctx context.Context, notify bool) {
	if c.pointerAdapter() == nil {
		return
	}
	s := c.ptrSettings()
	info := c.ptrDevices(ctx)
	c.ptr.mu.Lock()
	keep := c.ptr.keepOn
	c.ptr.mu.Unlock()
	on := pointer.TouchpadOn(pointer.Config(s, keep), info)
	stranded := pointer.Touchpads(info) > 0 && !on && pointer.ExternalMice(info) == 0
	c.ptr.mu.Lock()
	was := c.ptr.stranded
	c.ptr.stranded = stranded
	c.ptr.mu.Unlock()
	if stranded && !was && notify {
		c.ptrStrandedNotice()
	}
	c.Broadcast("pointer", c.PointerState(ctx))
}

// ptrStrandedNotice tells the person how to turn the touchpad on again
// without a pointer.
func (c *Core) ptrStrandedNotice() {
	log.Printf("pointer: the touchpad is off and no mouse is left; told the person how to turn it on")
	body := i18n.G("No mouse is connected. Turn the touchpad on with the touchpad key, or in quick settings: Super+S, then the Touchpad tile.")
	if keys := c.touchpadShortcut(); keys != "" {
		body = i18n.G("No mouse is connected. Turn the touchpad on with %s, the touchpad key, or in quick settings: Super+S, then the Touchpad tile.", keys)
	}
	c.Broadcast("notify", map[string]any{"summary": i18n.G("The touchpad is off"), "body": body, "urgency": "critical", "app": "Basalt", "page": "pointer"})
}

// touchpadShortcut is the person's recorded "Turn the touchpad on or off"
// key, or "".
func (c *Core) touchpadShortcut() string {
	s, _ := c.shortcutSettings()
	return s.Normalize()[shortcuts.TouchpadToggle]
}

// PointerState is what Settings and the shell UI show: the person's
// settings, the devices (names included: the person's own view) and the
// touchpad's state.
func (c *Core) PointerState(ctx context.Context) map[string]any {
	s := c.ptrSettings()
	info := c.ptrDevices(ctx)
	c.ptr.mu.Lock()
	keep, problems, applyErr, stranded := c.ptr.keepOn, append([]string{}, c.ptr.problems...), c.ptr.applyErr, c.ptr.stranded
	c.ptr.mu.Unlock()
	cfg := pointer.Config(s, keep)
	return map[string]any{
		"available":   c.pointerAdapter() != nil,
		"settings":    s,
		"devices":     info.Devices,
		"detailed":    info.Detailed,
		"compositor":  c.Comp.Name(),
		"touchpads":   pointer.Touchpads(info),
		"mice":        pointer.ExternalMice(info),
		"touchpad_on": pointer.TouchpadOn(cfg, info),
		"kept_on":     keep,
		"stranded":    stranded,
		"shortcut":    c.touchpadShortcut(),
		"problems":    problems,
		"error":       applyErr,
	}
}

// PointerStatus is the coarse view any connection may read.
func (c *Core) PointerStatus(ctx context.Context) pointer.Status {
	if c.pointerAdapter() == nil {
		return pointer.Status{}
	}
	s := c.ptrSettings()
	info := c.ptrDevices(ctx)
	c.ptr.mu.Lock()
	keep := c.ptr.keepOn
	c.ptr.mu.Unlock()
	n := pointer.Touchpads(info)
	return pointer.Status{Touchpad: n > 0, TouchpadOn: n > 0 && pointer.TouchpadOn(pointer.Config(s, keep), info)}
}

// SetPointer applies a change of the person's settings (a JSON object of
// the fields that change), saves it and applies it. what names the
// change in the activity log ("pointer.set", "touchpad.toggle").
func (c *Core) SetPointer(ctx context.Context, change json.RawMessage, what string) (map[string]any, error) {
	p := c.pointerAdapter()
	if p == nil {
		return nil, errors.New(i18n.G("This compositor does not offer mouse and touchpad settings."))
	}
	old := c.ptrSettings()
	n, err := old.Merge(change)
	if err != nil {
		_, _ = c.Audit.Append(actPointer, "refuse", "ui", "mouse and touchpad settings refused", map[string]any{"error": err.Error()})
		return nil, errors.New(i18n.G("These settings cannot be used: %s", err.Error()))
	}
	if err := pointer.Save(c.ptrPath(), n); err != nil {
		return nil, err
	}
	c.ptr.mu.Lock()
	c.ptr.settings, c.ptr.problems, c.ptr.loaded = n, nil, true
	// The person chose again: the start's "kept on" no longer holds.
	c.ptr.keepOn = false
	c.ptr.mu.Unlock()
	err = p.SetPointer(ctx, pointer.Config(n, false))
	c.ptr.mu.Lock()
	c.ptr.applyErr = ""
	if err != nil {
		c.ptr.applyErr = err.Error()
	}
	c.ptr.mu.Unlock()
	info := c.ptrDevices(ctx)
	on := pointer.TouchpadOn(pointer.Config(n, false), info)
	data := map[string]any{"touchpad_on": on, "ok": err == nil}
	if what == "touchpad" {
		_, _ = c.Audit.Append(actPointerTouchpad, "apply", "ui", "touchpad turned on or off", data)
	} else {
		_, _ = c.Audit.Append(actPointer, "apply", "ui", "mouse and touchpad settings", data)
	}
	// Turned off with no other pointing device: say how to come back.
	// The state is kept for every change, so a mouse unplugged later is
	// told again after the touchpad was on in between.
	stranded := !on && pointer.Touchpads(info) > 0 && pointer.ExternalMice(info) == 0
	c.ptr.mu.Lock()
	c.ptr.stranded = stranded
	c.ptr.mu.Unlock()
	if stranded && old.Touchpad.Off != n.Touchpad.Off {
		c.ptrStrandedNotice()
	}
	st := c.PointerState(ctx)
	c.Broadcast("pointer", st)
	if err != nil {
		return st, errors.New(i18n.G("Saved, but the compositor did not take every setting: %s", err.Error()))
	}
	return st, nil
}

// Touchpad turns the touchpad on, off, or the other way ("toggle"): the
// tile, the touchpad keys and the shortcut.
func (c *Core) Touchpad(ctx context.Context, op string) (map[string]any, error) {
	var off bool
	switch op {
	case "on":
		off = false
	case "off":
		off = true
	case "toggle", "":
		// What the person sees decides: a touchpad that is on now goes off.
		off = c.PointerStatus(ctx).TouchpadOn
	default:
		return nil, errors.New("touchpad: on, off or toggle")
	}
	tp := map[string]any{"off": off}
	if !off && c.ptrSettings().Touchpad.OffWithMouse && pointer.ExternalMice(c.ptrDevices(ctx)) > 0 {
		// "On" while a mouse keeps it off would change nothing the person
		// sees: it also ends "off while a mouse is connected".
		tp["off_with_mouse"] = false
	}
	change, _ := json.Marshal(map[string]any{"touchpad": tp})
	return c.SetPointer(ctx, change, "touchpad")
}
