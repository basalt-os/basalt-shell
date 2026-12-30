package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/dock"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// The dock (shell/Dock.qml): the person's pinned applications and the
// running ones, one strip per display. The daemon owns its model
// (internal/dock): settings and pins in ~/.config/basalt/dock.json, which
// window belongs to which application, and what a click does, so the
// rules are tested in Go and agents can read the same state (dock.state).
// Only the shell UI changes the settings and the pins, and it runs what a
// click decides as the typed actions the panel uses (app.launch,
// window.focus, window.set_state, window.close), written to the activity
// log like those.

// dockState is the dock part of the core.
type dockState struct {
	mu       sync.Mutex
	loaded   bool
	settings dock.Settings
	problems []string
	// seq and recent order windows by their last focus (a click on an app
	// goes to its window used last); focused is the window focused at the
	// last refresh.
	seq     int64
	recent  map[string]int64
	focused string
	// cgroups caches what the dock's matcher reads of window processes
	// (by pid): the systemd unit's app id and the program.
	cgroups map[int]procInfo
	// last is the dock state last sent to the UI.
	last []byte
}

// procInfo is what a window's process tells the matcher.
type procInfo struct{ unit, program string }

// exeOf reads the program a process runs (the target of /proc/PID/exe);
// tests replace it.
var exeOf = func(pid int) string {
	t, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return t
}

// cgroupOf reads a process's cgroup line ("0::/user.slice/..."); tests
// replace it.
var cgroupOf = func(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "0::") {
			return line
		}
	}
	return ""
}

func (c *Core) dockPath() string { return dock.Path(c.ConfigDir) }

// dockSettings are the person's settings (read once; written only here).
func (c *Core) dockSettings() (dock.Settings, []string) {
	c.dock.mu.Lock()
	defer c.dock.mu.Unlock()
	c.dockLoadLocked()
	return c.dock.settings, append([]string(nil), c.dock.problems...)
}

func (c *Core) dockLoadLocked() {
	if c.dock.loaded {
		return
	}
	s, problems, err := dock.Load(c.dockPath())
	if err != nil {
		problems = append(problems, err.Error())
	}
	c.dock.settings, c.dock.problems, c.dock.loaded = s, problems, true
}

// dockMatcher matches windows to applications: by the names a window
// goes by, then by the systemd unit its process runs in and the program
// it runs (dock.Index). The process is read only when a desktop id does
// not already name the window.
func (c *Core) dockMatcher(x *dock.Index, wins []compositor.Window) dock.Matcher {
	c.dock.mu.Lock()
	if c.dock.cgroups == nil {
		c.dock.cgroups = map[int]procInfo{}
	}
	live := map[int]bool{}
	for _, w := range wins {
		live[w.PID] = true
	}
	for pid := range c.dock.cgroups {
		if !live[pid] {
			delete(c.dock.cgroups, pid)
		}
	}
	c.dock.mu.Unlock()
	return func(w compositor.Window) string {
		if id, sure := x.Certain(w); sure || w.PID <= 0 {
			return id
		}
		c.dock.mu.Lock()
		p, ok := c.dock.cgroups[w.PID]
		c.dock.mu.Unlock()
		if !ok {
			p = procInfo{unit: dock.UnitApp(cgroupOf(w.PID)), program: dock.ProgramName(exeOf(w.PID))}
			c.dock.mu.Lock()
			c.dock.cgroups[w.PID] = p
			c.dock.mu.Unlock()
		}
		return x.MatchProc(w, p.unit, p.program)
	}
}

// attributeWindows sets each window's App: the dock's matcher, so the
// panel's window list, the power menu and agents name a window's
// application as the dock does.
func (c *Core) attributeWindows(wins []compositor.Window) {
	if len(wins) == 0 {
		return
	}
	match := c.dockMatcher(dock.NewIndex(c.Apps()), wins)
	for i := range wins {
		wins[i].App = match(wins[i])
	}
}

// dockItems are the dock's icons for these windows.
func (c *Core) dockItems(wins []compositor.Window) ([]dock.Item, dock.Settings, []string) {
	s, problems := c.dockSettings()
	list := c.Apps()
	x := dock.NewIndex(list)
	pins := s.EffectivePins(list)
	return dock.Items(pins, list, wins, c.dockMatcher(x, wins)), s, problems
}

// DockState is the dock as the UI draws it and agents read it: the
// settings, the pins in use, the items. The shell UI also gets the
// launch counts behind the launcher's "frequently used" (full).
func (c *Core) DockState(ctx context.Context, full bool) map[string]any {
	return c.dockStateOf(c.Refresh(ctx), full)
}

func (c *Core) dockStateOf(d Desktop, full bool) map[string]any {
	items, s, problems := c.dockItems(d.Windows)
	if items == nil {
		items = []dock.Item{}
	}
	pins := s.EffectivePins(c.Apps())
	out := map[string]any{
		"position": s.Position, "icon_size": s.IconSize, "edge_gap": s.Gap(), "display": s.Display, "visibility": s.Visibility,
		"pins": pins, "default_pins": s.Pins == nil, "items": items,
		"can_minimize": d.Caps.Minimize, "problems": problems,
	}
	if problems == nil {
		out["problems"] = []string{}
	}
	if full {
		freq := dock.Frequent(s.Usage, 12)
		if freq == nil {
			freq = []string{}
		}
		out["frequent"] = freq
	}
	return out
}

// dockObserve follows a new desktop state: the windows' focus order, and
// the dock's items sent to the UI when they changed.
func (c *Core) dockObserve(d Desktop) {
	c.dock.mu.Lock()
	if c.dock.recent == nil {
		c.dock.recent = map[string]int64{}
	}
	live := map[string]bool{}
	for _, w := range d.Windows {
		live[w.ID] = true
		if w.Focused && w.ID != c.dock.focused {
			c.dock.seq++
			c.dock.recent[w.ID] = c.dock.seq
			c.dock.focused = w.ID
		}
	}
	for id := range c.dock.recent {
		if !live[id] {
			delete(c.dock.recent, id)
		}
	}
	c.dock.mu.Unlock()
	c.dockPublish(d)
}

// dockPublish sends the dock state to the UI when it changed.
func (c *Core) dockPublish(d Desktop) {
	st := c.dockStateOf(d, true)
	b, _ := json.Marshal(st)
	c.dock.mu.Lock()
	same := string(b) == string(c.dock.last)
	c.dock.last = b
	c.dock.mu.Unlock()
	if !same {
		c.Broadcast("dock", st)
	}
}

func (c *Core) dockRepublish() {
	c.mu.Lock()
	d := c.desktop
	c.mu.Unlock()
	c.dockPublish(d)
}

// dockSave writes new settings and tells the UI.
func (c *Core) dockSave(s dock.Settings, summary string, data map[string]any) error {
	if c.ConfigDir == "" {
		return errors.New("no configuration directory")
	}
	c.dock.mu.Lock()
	c.dockLoadLocked()
	// Launch counts are the daemon's own: never replaced by a change.
	s.Usage = c.dock.settings.Usage
	err := dock.Save(c.dockPath(), s)
	if err == nil {
		c.dock.settings = s.Normalize()
		c.dock.problems = nil
	}
	c.dock.mu.Unlock()
	if err != nil {
		_, _ = c.Audit.Append(actDock, "fail", "ui", summary+": not saved", map[string]any{"error": err.Error()})
		return err
	}
	_, _ = c.Audit.Append(actDock, "apply", "ui", summary, data)
	c.dockRepublish()
	return nil
}

// SetDock changes the dock's placement settings (Settings, Dock).
func (c *Core) SetDock(ch dock.Change) error {
	s, _ := c.dockSettings()
	n, err := s.Apply(ch)
	if err != nil {
		return err
	}
	return c.dockSave(n, "dock settings", map[string]any{"position": n.Position, "icon_size": n.IconSize, "edge_gap": n.Gap(),
		"display": n.Display, "visibility": n.Visibility})
}

// DockPins changes the pins: op is "pin" (at a position, -1 for the
// end), "unpin" or "move". Only installed applications are pinned.
func (c *Core) DockPins(op, id string, at int) error {
	s, _ := c.dockSettings()
	list := c.Apps()
	pins := s.EffectivePins(list)
	switch op {
	case "pin":
		if _, ok := dock.NewIndex(list).App(id); !ok {
			return fmt.Errorf("no installed application has the id %q", id)
		}
		pins = dock.Pin(pins, id, at)
	case "unpin":
		pins = dock.Unpin(pins, id)
	case "move":
		var ok bool
		if pins, ok = dock.Move(pins, id, at); !ok {
			return fmt.Errorf("%s is not pinned", id)
		}
	default:
		return fmt.Errorf("unknown pin operation %q", op)
	}
	s.Pins = pins
	return c.dockSave(s, "dock: "+op+" "+id, map[string]any{"pins": pins})
}

// dockNoteLaunch counts a launch for the launcher's "frequently used".
func (c *Core) dockNoteLaunch(id string) {
	if id == "" || c.ConfigDir == "" {
		return
	}
	c.dock.mu.Lock()
	c.dockLoadLocked()
	s := c.dock.settings
	u := make(map[string]int, len(s.Usage)+1)
	for k, v := range s.Usage {
		u[k] = v
	}
	u[id]++
	s.Usage = u
	s = s.Normalize()
	c.dock.settings = s
	err := dock.Save(c.dockPath(), s)
	c.dock.mu.Unlock()
	if err == nil {
		go c.dockRepublish()
	}
}

// dockItem finds an item by id or 1-based position, in the current state.
func (c *Core) dockItem(ctx context.Context, ref string) (dock.Item, Desktop, error) {
	d := c.Refresh(ctx)
	items, _, _ := c.dockItems(d.Windows)
	it, ok := dock.Find(items, ref)
	if !ok {
		return dock.Item{}, d, fmt.Errorf("the dock has no item %q", ref)
	}
	return it, d, nil
}

// DockActivate runs a click on a dock item (dock.Plan) through the typed
// actions, as the person's own: it returns what was done.
func (c *Core) DockActivate(ctx context.Context, ref string) (dock.Step, error) {
	it, d, err := c.dockItem(ctx, ref)
	if err != nil {
		return dock.Step{}, err
	}
	c.dock.mu.Lock()
	recent := make(map[string]int64, len(c.dock.recent))
	for k, v := range c.dock.recent {
		recent[k] = v
	}
	c.dock.mu.Unlock()
	st := dock.Plan(it, recent, d.Caps.Minimize)
	var call Call
	switch st.Op {
	case "launch":
		call = Call{Action: "app.launch", Args: map[string]any{"app": it.ID}}
	case "focus":
		call = Call{Action: "window.focus", Args: map[string]any{"window": st.Window}}
	case "restore":
		call = Call{Action: "window.set_state", Args: map[string]any{"window": st.Window, "state": "normal"}}
	case "minimize":
		call = Call{Action: "window.set_state", Args: map[string]any{"window": st.Window, "state": "minimized"}}
	default:
		return st, nil
	}
	_, err = c.Execute(ctx, "ui", []Call{call})
	return st, err
}

// DockLaunch starts an item's application again (a new window), or one
// of its desktop actions ("New Private Window"). A new window uses the
// app's own "new-window" action when it has one: apps that keep a single
// instance (GNOME's Text Editor, Files) only raise their window when
// started again.
func (c *Core) DockLaunch(ctx context.Context, id, action string) error {
	a, ok := dock.NewIndex(c.Apps()).App(id)
	if !ok {
		return fmt.Errorf("no installed application has the id %q", id)
	}
	if action == "" {
		for _, x := range a.Actions {
			if x.ID == dock.NewWindowAction {
				action = x.ID
			}
		}
	}
	if action == "" {
		_, err := c.Execute(ctx, "ui", []Call{{Action: "app.launch", Args: map[string]any{"app": id}}})
		return err
	}
	var act apps.Action
	for _, x := range a.Actions {
		if x.ID == action {
			act = x
		}
	}
	argv, err := a.ActionArgv(action)
	if err != nil {
		return err
	}
	summary := i18n.G("Launch %s: %s", a.Name, act.Name)
	data := map[string]any{"app": a.ID, "action": action}
	if err := c.Launch(ctx, a.ID, argv); err != nil {
		data["error"] = err.Error()
		_, _ = c.Audit.Append(actDockLaunch, "fail", "ui", summary, data)
		return err
	}
	_, _ = c.Audit.Append(actDockLaunch, "apply", "ui", summary, data)
	c.dockNoteLaunch(a.ID)
	return nil
}

// DockClose closes every window of an item.
func (c *Core) DockClose(ctx context.Context, ref string) error {
	it, _, err := c.dockItem(ctx, ref)
	if err != nil {
		return err
	}
	if len(it.Windows) == 0 {
		return errors.New("no window to close")
	}
	calls := make([]Call, 0, len(it.Windows))
	for _, w := range it.Windows {
		calls = append(calls, Call{Action: "window.close", Args: map[string]any{"window": w.ID}})
	}
	_, err = c.Execute(ctx, "ui", calls)
	return err
}

// dockOp answers the dock's IPC requests. Anyone may read the state
// (agents too: it holds nothing the desktop state does not show, without
// the launch counts); only the shell UI changes it or acts from it.
func (c *Core) dockOp(ctx context.Context, op string, ui bool, actor string, raw json.RawMessage) (any, error) {
	if op == "dock.state" {
		return c.DockState(ctx, ui), nil
	}
	if !ui {
		_, _ = c.Audit.Append(actNotUI, "refuse", actor, op+" refused: not the shell UI", nil)
		return nil, errors.New("only the shell UI may do this (agents propose, the person confirms)")
	}
	var a struct {
		App    string `json:"app"`
		Index  *int   `json:"index"`
		Action string `json:"action"`
		dock.Change
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	ref := a.App
	if ref == "" && a.Index != nil {
		ref = strconv.Itoa(*a.Index)
	}
	// The person's own choices and actions: not right after an agent typed
	// into the session (the keyboard and displays settings do the same).
	// That covers the launches too: the compositor's Super+Alt+N bindings
	// reach the daemon through the shell UI, so an agent in a control
	// session pressing them would otherwise start an app recorded as the
	// person's.
	if err := c.refuseAfterInput(op); err != nil {
		return nil, err
	}
	switch op {
	case "dock.set":
		if err := c.SetDock(a.Change); err != nil {
			return nil, err
		}
	case "dock.pin", "dock.unpin", "dock.move":
		at := -1
		if a.Index != nil {
			at = *a.Index
		}
		if err := c.DockPins(strings.TrimPrefix(op, "dock."), a.App, at); err != nil {
			return nil, err
		}
	case "dock.activate":
		st, err := c.DockActivate(ctx, ref)
		if err != nil {
			return nil, err
		}
		return st, nil
	case "dock.launch":
		if err := c.DockLaunch(ctx, a.App, a.Action); err != nil {
			return nil, err
		}
	case "dock.close":
		if err := c.DockClose(ctx, ref); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown dock request %q", op)
	}
	return c.DockState(ctx, true), nil
}
