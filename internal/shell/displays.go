package shell

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Settings, Displays: scale, resolution, refresh rate, orientation, which
// displays are on and how they are arranged, applied to the running
// session through the compositor adapter (sway IPC, niri IPC). A change
// that can leave a screen dark or unreadable (a display turned on or off,
// a new mode, scale or orientation) is applied at once and waits for the
// person to keep it; without an answer within DisplaysKeepTimeout the
// previous configuration comes back, as in GNOME. Kept configurations go
// to ~/.config/basalt/displays.json, keyed by the set of monitors
// connected (each monitor by make, model and serial), and come back when
// the session starts and whenever that set of monitors is connected
// again. A monitor never configured that the compositor starts at scale 1
// gets a readable default scale from its density (display.DefaultScale).

// DisplaysKeepTimeout is how long a risky change waits to be kept.
const DisplaysKeepTimeout = 20 * time.Second

// dispState is the displays part of the core.
type dispState struct {
	// apply serializes every change of the displays (the page, the timer,
	// a monitor connected).
	apply sync.Mutex

	mu       sync.Mutex
	loaded   bool
	file     display.File
	problems []string
	lastSet  string
	// chosenMain is the person's main display for the monitors connected
	// now (the kept layout's Main), "" for the rule.
	chosenMain string
	applyErr   string
	source     string             // how the current set was configured (display.Plan)
	defaults   map[string]float64 // displays given a default scale this session
	pending    *dispPending
	gen        int
	// The login screen's copy (greeterlayout.go): one helper at a time,
	// and the note that this person cannot set it, logged once.
	greeterMu   sync.Mutex
	greeterTold bool
}

// dispPending is an applied change waiting to be kept.
type dispPending struct {
	gen      int
	before   []compositor.DisplayConfig // the complete configuration before
	layout   display.Layout             // what keeping it saves
	deadline time.Time
	timer    *time.Timer
	summary  string
}

// displaysAdapter is the compositor's displays, or nil.
func (c *Core) displaysAdapter() compositor.Displays {
	d, _ := c.Comp.(compositor.Displays)
	return d
}

func (c *Core) dispPath() string { return display.Path(c.ConfigDir) }

func (c *Core) dispKeep() time.Duration {
	if c.DisplaysKeep > 0 {
		return c.DisplaysKeep
	}
	return DisplaysKeepTimeout
}

// dispFile is the person's kept configurations (read once; written only here).
func (c *Core) dispFile() (display.File, []string) {
	c.disp.mu.Lock()
	defer c.disp.mu.Unlock()
	if !c.disp.loaded {
		f, problems, err := display.Load(c.dispPath())
		if err != nil {
			problems = append(problems, err.Error())
		}
		c.disp.file, c.disp.problems, c.disp.loaded = f, problems, true
	}
	return c.disp.file, c.disp.problems
}

// physicalSize gives a connector's physical size (the EDID; tests replace it).
func (c *Core) physicalSize(name string) (int, int) {
	if c.DisplayPhysicalSize != nil {
		return c.DisplayPhysicalSize(name)
	}
	return display.PhysicalSize(name)
}

// displays lists the connected displays with their physical size.
func (c *Core) displays(ctx context.Context) ([]compositor.Display, error) {
	a := c.displaysAdapter()
	if a == nil {
		return nil, compositor.ErrUnsupported
	}
	ds, err := a.Displays(ctx)
	if err != nil {
		return nil, err
	}
	for i := range ds {
		if ds[i].PhysWidth <= 0 || ds[i].PhysHeight <= 0 {
			ds[i].PhysWidth, ds[i].PhysHeight = c.physicalSize(ds[i].Name)
		}
	}
	return ds, nil
}

// summary is a short description of the displays for the activity log.
func dispSummary(ds []compositor.Display) string {
	var parts []string
	for _, d := range ds {
		if !d.Enabled {
			parts = append(parts, d.Name+" off")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s scale %s %s at %d,%d", d.Name, display.ModeString(d.Mode),
			trimFloat(d.Scale), d.Transform, d.X, d.Y))
	}
	return strings.Join(parts, "; ")
}

func trimFloat(f float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
}

// ApplyDisplays puts the kept configuration (or the readable default
// scales) on the displays when the session starts.
func (c *Core) ApplyDisplays(ctx context.Context) { c.displaysCheck(ctx) }

// displaysCheck follows the monitors connected: when the set changed (or
// on the first call), a change waiting to be kept is undone and the
// configuration of the new set is applied.
func (c *Core) displaysCheck(ctx context.Context) {
	a := c.displaysAdapter()
	if a == nil {
		return
	}
	c.disp.apply.Lock()
	defer c.disp.apply.Unlock()
	ds, err := c.displays(ctx)
	if err != nil || len(ds) == 0 {
		return
	}
	set := display.SetKey(display.Keys(ds))
	c.disp.mu.Lock()
	if set == c.disp.lastSet {
		c.disp.mu.Unlock()
		return
	}
	first := c.disp.lastSet == ""
	c.disp.lastSet = set
	p := c.disp.pending
	c.disp.pending = nil
	c.disp.mu.Unlock()
	if p != nil {
		// The monitors changed while a change waited to be kept: the
		// displays still connected go back to how they were.
		p.timer.Stop()
		if cfgs := display.Minimize(p.before, ds); len(cfgs) > 0 {
			if err := a.ConfigureDisplays(ctx, cfgs); err != nil {
				log.Printf("displays: undo: %v", err)
			}
		}
		_, _ = c.Audit.Append(actDisplays, "apply", "ui", "display settings undone: the monitors connected changed", map[string]any{"change": p.summary})
		if ds, err = c.displays(ctx); err != nil {
			return
		}
	}
	f, _ := c.dispFile()
	plan := display.Resolve(ds, f, nil)
	var applyErr error
	if len(plan.Configs) > 0 {
		applyErr = a.ConfigureDisplays(ctx, plan.Configs)
		after, _ := c.displays(ctx)
		data := map[string]any{"source": plan.Source, "displays": dispSummary(after), "first": first}
		if applyErr != nil {
			data["error"] = applyErr.Error()
			_, _ = c.Audit.Append(actDisplays, "fail", "ui", "display settings not restored", data)
		} else {
			_, _ = c.Audit.Append(actDisplays, "apply", "ui", "display settings restored", data)
		}
	}
	if plan.Source == "saved" {
		// A layout kept before the login screen had a copy of it.
		if l, ok := f.Find(display.Keys(ds)); ok {
			c.syncGreeterLayout(ctx, l)
		}
	}
	chosen := ""
	if l, ok := f.Find(display.Keys(ds)); ok {
		chosen = l.Main
	}
	c.disp.mu.Lock()
	c.disp.chosenMain = chosen
	c.disp.source, c.disp.defaults = plan.Source, plan.Defaults
	c.disp.applyErr = ""
	if applyErr != nil {
		c.disp.applyErr = applyErr.Error()
	}
	c.disp.mu.Unlock()
	if !first {
		c.Broadcast("displays", c.DisplaysInfo(ctx))
	}
}

// DisplaysInfo is what Settings, Displays shows.
func (c *Core) DisplaysInfo(ctx context.Context) map[string]any {
	f, problems := c.dispFile()
	info := map[string]any{
		"live":        c.displaysAdapter() != nil,
		"compositor":  c.Comp.Name(),
		"timeout":     int(c.dispKeep() / time.Second),
		"mirror":      false,
		"displays":    []any{},
		"arrangement": display.Arrangement{Direction: display.Row, Order: []string{}},
		"problems":    problems,
	}
	c.disp.mu.Lock()
	if p := c.disp.pending; p != nil {
		left := time.Until(p.deadline)
		if left < 0 {
			left = 0
		}
		info["pending"] = map[string]any{"seconds": int((left + time.Second - 1) / time.Second), "change": p.summary}
	} else {
		info["pending"] = nil
	}
	if c.disp.applyErr != "" {
		info["apply_error"] = c.disp.applyErr
	}
	defaults := c.disp.defaults
	c.disp.mu.Unlock()
	if c.displaysAdapter() == nil {
		return info
	}
	ds, err := c.displays(ctx)
	if err != nil {
		info["error"] = err.Error()
		return info
	}
	keys := display.Keys(ds)
	ms := make([]display.Monitor, len(ds))
	for i, d := range ds {
		ms[i] = display.MonitorOf(d)
	}
	labels := display.Labels(ms)
	cands := display.CandidatesOf(ds)
	chosen := ""
	if l, ok := f.Find(keys); ok {
		chosen = l.Main
	}
	main := display.ChooseMain(cands, chosen)
	nums := display.Numbers(display.Order(cands, main))
	list := make([]any, 0, len(ds))
	for i, d := range ds {
		mode := d.Mode
		if mode.Width == 0 && len(d.Modes) > 0 {
			mode = d.Modes[0]
			for _, m := range d.Modes {
				if m.Preferred {
					mode = m
					break
				}
			}
		}
		internal := display.Internal(d.Name)
		_, saved := f.Latest(keys[i])
		_, auto := defaults[d.Name]
		list = append(list, map[string]any{
			"name": d.Name, "key": keys[i], "label": labels[i], "make": d.Make, "model": d.Model, "serial": d.Serial,
			"internal": internal, "enabled": d.Enabled, "focused": d.Focused,
			"mode": mode, "resolutions": display.Resolutions(d.Modes, mode),
			"scale": d.Scale, "scales": display.Scales(mode, d.Scale),
			"default_scale": display.DefaultScale(mode, d.PhysWidth, d.PhysHeight, internal),
			"auto_scale":    auto,
			"transform":     d.Transform,
			"x":             d.X, "y": d.Y, "width": d.Width, "height": d.Height,
			"phys_width": d.PhysWidth, "phys_height": d.PhysHeight,
			"ppi": display.PPI(mode, d.PhysWidth, d.PhysHeight), "diagonal": display.Diagonal(d.PhysWidth, d.PhysHeight),
			"saved":  saved,
			"number": nums[keys[i]], "main": keys[i] == main,
		})
	}
	// By number: 1 is the main display (internal/display ChooseMain).
	sort.SliceStable(list, func(a, b int) bool {
		return list[a].(map[string]any)["number"].(int) < list[b].(map[string]any)["number"].(int)
	})
	info["main"] = main
	info["main_choice"] = chosen
	info["displays"] = list
	info["arrangement"] = display.Detect(ds)
	return info
}

// displaysForAgents is DisplaysInfo without the monitors' identities:
// their make, model and serial number (a serial is a stable hardware
// identifier) and the keys built from them, as compositor.Output hides
// them from clients. The label, connector, number, modes and arrangement
// stay. The problems of the saved file and an apply error, which quote
// those keys, are left out.
func displaysForAgents(info map[string]any) map[string]any {
	out := make(map[string]any, len(info))
	for k, v := range info {
		switch k {
		case "main", "main_choice", "problems", "apply_error":
			continue
		case "error":
			// The compositor's message can name monitors: a fixed text.
			v = agentDisplaysError
		case "pending":
			if p, ok := v.(map[string]any); ok {
				v = map[string]any{"seconds": p["seconds"]}
			}
		case "displays":
			if list, ok := v.([]any); ok {
				reduced := make([]any, 0, len(list))
				for _, d := range list {
					m, ok := d.(map[string]any)
					if !ok {
						continue
					}
					r := make(map[string]any, len(m))
					for dk, dv := range m {
						switch dk {
						case "make", "model", "serial", "key":
							continue
						}
						r[dk] = dv
					}
					reduced = append(reduced, r)
				}
				v = reduced
			}
		}
		out[k] = v
	}
	return out
}

// SetDisplays checks and applies a configuration from the page (the shell
// UI only). A risky change waits to be kept (KeepDisplays) and goes back
// by itself after the timeout; an arrangement alone is kept at once.
func (c *Core) SetDisplays(ctx context.Context, req display.Request) (map[string]any, error) {
	a := c.displaysAdapter()
	if a == nil {
		return nil, errors.New(i18n.G("This compositor (%s) cannot change displays from Settings.", c.Comp.Name()))
	}
	c.disp.apply.Lock()
	defer c.disp.apply.Unlock()
	ds, err := c.displays(ctx)
	if err != nil {
		return nil, errors.New(i18n.G("The displays could not be read: %s", err.Error()))
	}
	if err := req.Check(ds); err != nil {
		_, _ = c.Audit.Append(actDisplays, "refuse", "ui", "display settings refused", map[string]any{"error": err.Error()})
		return nil, errors.New(i18n.G("These display settings cannot be used: %s", err.Error()))
	}
	c.disp.mu.Lock()
	p := c.disp.pending
	c.disp.mu.Unlock()
	before := display.Snapshot(ds)
	if p != nil {
		before = p.before
	}
	cfgs := req.Configs()
	risky := p != nil || display.Risky(cfgs, ds)
	undo := func(cause error) error {
		now, err := c.displays(ctx)
		if err == nil {
			if back := display.Minimize(before, now); len(back) > 0 {
				if err := a.ConfigureDisplays(ctx, back); err != nil {
					log.Printf("displays: undo: %v", err)
				}
			}
		}
		c.disp.mu.Lock()
		if c.disp.pending != nil {
			c.disp.pending.timer.Stop()
			c.disp.pending = nil
		}
		c.disp.mu.Unlock()
		_, _ = c.Audit.Append(actDisplays, "fail", "ui", "display settings not applied", map[string]any{"error": cause.Error()})
		c.Broadcast("displays", c.DisplaysInfo(ctx))
		return errors.New(i18n.G("The compositor did not take these display settings, so nothing changed: %s", cause.Error()))
	}
	// First what each display uses, then the positions that follow from
	// the sizes they have now.
	if step := display.Minimize(cfgs, ds); len(step) > 0 {
		if err := a.ConfigureDisplays(ctx, step); err != nil {
			return nil, undo(err)
		}
	}
	mid, err := c.displays(ctx)
	if err != nil {
		return nil, undo(err)
	}
	pos := display.Place(req.Arrangement, mid)
	var place []compositor.DisplayConfig
	for _, d := range mid {
		if pt, ok := pos[d.Name]; ok && d.Enabled {
			pt := pt
			place = append(place, compositor.DisplayConfig{Name: d.Name, Enabled: true, Position: &pt})
		}
	}
	if step := display.Minimize(place, mid); len(step) > 0 {
		if err := a.ConfigureDisplays(ctx, step); err != nil {
			return nil, undo(err)
		}
	}
	now, err := c.displays(ctx)
	if err != nil {
		return nil, undo(err)
	}
	layout := display.LayoutOf(now)
	summary := dispSummary(now)
	if !risky {
		if err := c.keepLayout(layout); err != nil {
			return nil, err
		}
		_, _ = c.Audit.Append(actDisplays, "apply", "ui", "display arrangement", map[string]any{"displays": summary})
		info := c.DisplaysInfo(ctx)
		c.Broadcast("displays", info)
		return info, nil
	}
	c.disp.mu.Lock()
	if p := c.disp.pending; p != nil {
		p.timer.Stop()
	}
	c.disp.gen++
	gen := c.disp.gen
	keep := c.dispKeep()
	c.disp.pending = &dispPending{gen: gen, before: before, layout: layout, deadline: time.Now().Add(keep), summary: summary,
		timer: time.AfterFunc(keep, func() { c.revertDisplays(context.Background(), gen, "timeout") })}
	c.disp.mu.Unlock()
	_, _ = c.Audit.Append(actDisplays, "apply", "ui", "display settings, waiting to be kept", map[string]any{"displays": summary, "seconds": int(keep / time.Second)})
	info := c.DisplaysInfo(ctx)
	c.Broadcast("displays", info)
	return info, nil
}

// keepLayout saves a layout and the compositor's start-up file. The
// person's main display of that set of monitors stays as it was.
func (c *Core) keepLayout(l display.Layout) error {
	if l.Main == "" {
		f, _ := c.dispFile()
		if old, ok := f.Find(l.Keys()); ok {
			if _, has := l.Get(old.Main); has {
				l.Main = old.Main
			}
		}
	}
	return c.saveLayout(l)
}

// saveLayout writes a layout as it is (the main display included).
func (c *Core) saveLayout(l display.Layout) error {
	c.dispFile()
	c.disp.mu.Lock()
	f := c.disp.file
	f.Layouts = append([]display.Layout(nil), f.Layouts...)
	f.Put(l)
	err := display.Save(c.dispPath(), f)
	if err == nil {
		c.disp.file, c.disp.problems = f, nil
		if c.disp.lastSet == display.SetKey(l.Keys()) {
			c.disp.chosenMain = l.Main
		}
	}
	c.disp.mu.Unlock()
	if err != nil {
		return errors.New(i18n.G("The display settings could not be saved: %s", err.Error()))
	}
	// The login screen's copy, for an administrator (in the background).
	c.syncGreeterLayout(context.Background(), l)
	if s, ok := c.Comp.(compositor.DisplaysStartup); ok {
		var list []compositor.DisplayStartup
		for _, m := range f.Monitors() {
			e := compositor.DisplayStartup{ID: m.Key, Scale: m.Scale, Transform: m.Transform}
			if m.Width > 0 {
				mode := m.Mode()
				e.Mode = &mode
			}
			list = append(list, e)
		}
		if err := s.SetDisplaysStartup(list); err != nil {
			log.Printf("displays: start-up file: %v", err)
		}
	}
	return nil
}

// KeepDisplays keeps the change waiting to be kept.
func (c *Core) KeepDisplays(ctx context.Context) (map[string]any, error) {
	c.disp.apply.Lock()
	c.disp.mu.Lock()
	p := c.disp.pending
	c.disp.pending = nil
	c.disp.mu.Unlock()
	if p == nil {
		c.disp.apply.Unlock()
		return nil, errors.New(i18n.G("No display change is waiting to be kept."))
	}
	p.timer.Stop()
	err := c.keepLayout(p.layout)
	c.disp.apply.Unlock()
	if err != nil {
		return nil, err
	}
	_, _ = c.Audit.Append(actDisplays, "apply", "ui", "display settings kept", map[string]any{"displays": p.summary})
	info := c.DisplaysInfo(ctx)
	c.Broadcast("displays", info)
	return info, nil
}

// RevertDisplays brings back the configuration from before the change
// waiting to be kept.
func (c *Core) RevertDisplays(ctx context.Context) (map[string]any, error) {
	c.disp.mu.Lock()
	p := c.disp.pending
	c.disp.mu.Unlock()
	if p == nil {
		return nil, errors.New(i18n.G("No display change is waiting to be kept."))
	}
	c.revertDisplays(ctx, p.gen, "person")
	return c.DisplaysInfo(ctx), nil
}

// revertDisplays undoes the pending change gen (the person's Revert, or
// the timeout).
func (c *Core) revertDisplays(ctx context.Context, gen int, why string) {
	c.disp.apply.Lock()
	defer c.disp.apply.Unlock()
	c.disp.mu.Lock()
	p := c.disp.pending
	if p == nil || p.gen != gen {
		c.disp.mu.Unlock()
		return
	}
	c.disp.pending = nil
	c.disp.mu.Unlock()
	p.timer.Stop()
	data := map[string]any{"change": p.summary, "why": why}
	if a := c.displaysAdapter(); a != nil {
		if ds, err := c.displays(ctx); err == nil {
			if cfgs := display.Minimize(p.before, ds); len(cfgs) > 0 {
				if err := a.ConfigureDisplays(ctx, cfgs); err != nil {
					data["error"] = err.Error()
				}
			}
			if after, err := c.displays(ctx); err == nil {
				data["displays"] = dispSummary(after)
			}
		}
	}
	text := "display settings reverted"
	if why == "timeout" {
		text = "display settings reverted: not kept in time"
	}
	_, _ = c.Audit.Append(actDisplays, "apply", "ui", text, data)
	c.Broadcast("displays", c.DisplaysInfo(ctx))
}

// SetMainDisplay keeps the person's main display for the monitors
// connected now (Settings, Displays; the shell UI only): key is one of
// them, or "" for the rule (the built-in panel, else the largest). It is
// kept with the layout of this set of monitors, by monitor identity, and
// copied for the login screen, which shows its card there.
func (c *Core) SetMainDisplay(ctx context.Context, key string) (map[string]any, error) {
	c.disp.apply.Lock()
	ds, err := c.displays(ctx)
	if err != nil {
		c.disp.apply.Unlock()
		return nil, err
	}
	keys := display.Keys(ds)
	if len(ds) < 2 {
		c.disp.apply.Unlock()
		return nil, errors.New(i18n.G("A main display is chosen among two or more displays."))
	}
	known := key == ""
	for _, k := range keys {
		known = known || k == key
	}
	if !known {
		c.disp.apply.Unlock()
		return nil, errors.New(i18n.G("That display is not connected."))
	}
	f, _ := c.dispFile()
	l, ok := f.Find(keys)
	if !ok {
		l = display.LayoutOf(ds)
	}
	l.Main = key
	err = c.saveLayout(l)
	c.disp.mu.Lock()
	c.disp.chosenMain = key
	c.disp.mu.Unlock()
	c.disp.apply.Unlock()
	if err != nil {
		return nil, err
	}
	what := key
	if what == "" {
		what = "automatic"
	}
	_, _ = c.Audit.Append(actDisplays, "apply", "ui", "main display chosen", map[string]any{"main": what})
	c.Refresh(ctx)
	info := c.DisplaysInfo(ctx)
	c.Broadcast("displays", info)
	return info, nil
}

// numberOutputs numbers the desktop state's outputs (the panel's choice,
// the dock's page, the window menu): 1 is the main display, the others
// left to right (internal/display Order), the same as Settings, Displays.
func (c *Core) numberOutputs(outs []compositor.Output) {
	if len(outs) == 0 {
		return
	}
	ds := make([]compositor.Display, len(outs))
	for i, o := range outs {
		w, h := c.physicalSize(o.Name)
		ds[i] = compositor.Display{Name: o.Name, Make: o.Make, Model: o.Model, Serial: o.Serial, Enabled: true,
			Scale: o.Scale, X: o.Rect.X, Y: o.Rect.Y, Width: o.Rect.W, Height: o.Rect.H, PhysWidth: w, PhysHeight: h}
	}
	cands := display.CandidatesOf(ds)
	c.disp.mu.Lock()
	chosen := c.disp.chosenMain
	c.disp.mu.Unlock()
	main := display.ChooseMain(cands, chosen)
	nums := display.Numbers(display.Order(cands, main))
	for i := range outs {
		outs[i].Number = nums[cands[i].Key]
		outs[i].Main = cands[i].Key == main
	}
}
