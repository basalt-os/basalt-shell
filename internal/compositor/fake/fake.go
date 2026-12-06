// Package fake is an in-memory compositor for tests and for running the
// daemon without a compositor (BASALT_SHELL_COMPOSITOR=fake).
package fake

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

func init() {
	compositor.Register("fake", func() compositor.Adapter {
		if os.Getenv("BASALT_SHELL_COMPOSITOR") != "fake" {
			return nil
		}
		return New()
	})
}

// Adapter keeps windows and workspaces in memory and records calls.
type Adapter struct {
	mu     sync.Mutex
	Wins   []compositor.Window
	Spaces []compositor.Workspace
	Outs   []compositor.Output
	Style  compositor.Style
	Calls  []string
	// Told is what the applications were told about being maximized
	// ("ID true").
	Told   []string
	nextID int
	// Kbd is the keyboard last set; KbdIndex its active layout.
	Kbd      compositor.KeyboardConfig
	KbdIndex int
	// Disps are the connected displays (Settings, Displays); DispFail
	// fails the next ConfigureDisplays; Startup is the last start-up list.
	Disps    []compositor.Display
	DispFail error
	Startup  []compositor.DisplayStartup
	// Pointers are the touchpads and mice (nil: a touchpad alone, or
	// BASALT_SHELL_FAKE_POINTERS); PointerCfg the last configuration set
	// and PointerSets how many times one was.
	Pointers    []compositor.InputDevice
	PointerCfg  compositor.PointerConfig
	PointerSets int
	// SpawnWorkspace is the workspace a spawned window maps on ("" : the
	// first one, "10").
	SpawnWorkspace string
	// Niri: behave as niri does with workspaces (Name "niri"): one that a
	// window leaves empty, and is not shown, goes away, and the ones after
	// it on the same output move up by one (their numbers change).
	Niri bool
	subs []chan compositor.Event
}

// Lock and Unlock guard the fields for a test that changes the desktop
// while the daemon reads it.
func (a *Adapter) Lock()   { a.mu.Lock() }
func (a *Adapter) Unlock() { a.mu.Unlock() }

// New returns a desktop with two workspaces and two windows.
func New() *Adapter {
	return &Adapter{
		Spaces: []compositor.Workspace{
			{ID: "10", Index: 1, Name: "1", Output: "Virtual-1", Focused: true, Visible: true},
			{ID: "11", Index: 2, Name: "2", Output: "Virtual-1"},
		},
		Outs: []compositor.Output{{Name: "Virtual-1", Rect: compositor.Rect{W: 1920, H: 1080}, Scale: 1, Focused: true}},
		Wins: []compositor.Window{
			{ID: "1", AppID: "foot", Title: "foot", Workspace: "10", Focused: true, Floating: true, Rect: compositor.Rect{X: 100, Y: 100, W: 800, H: 500}},
			{ID: "2", AppID: "org.gnome.TextEditor", Title: "Text Editor", Workspace: "10", Floating: true, Rect: compositor.Rect{X: 300, Y: 200, W: 900, H: 600}},
		},
		nextID: 3,
	}
}

func (a *Adapter) rec(s string) { a.mu.Lock(); a.Calls = append(a.Calls, s); a.mu.Unlock() }

// CallLog is a copy of Calls, safe while the daemon still records calls
// from its own goroutines.
func (a *Adapter) CallLog() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.Calls...)
}

// SetMaximized records what an application was told.
func (a *Adapter) SetMaximized(_ context.Context, id string, on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Told = append(a.Told, id+" "+strconv.FormatBool(on))
	return nil
}

// ToldLog is a copy of Told.
func (a *Adapter) ToldLog() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.Told...)
}

// MoveResizeMaximized records both.
func (a *Adapter) MoveResizeMaximized(ctx context.Context, id string, r compositor.Rect, on bool) error {
	_ = a.SetMaximized(ctx, id, on)
	return a.MoveResize(ctx, id, r)
}

// EndGridKeys records the end of the window grid's key mode.
func (a *Adapter) EndGridKeys(_ context.Context) error {
	a.rec("gridkeys end")
	return nil
}

// RefreshPointer records a pointer refresh.
func (a *Adapter) RefreshPointer(_ context.Context) error {
	a.rec("pointer refresh")
	return nil
}

// SetVoiceKeys records the voice key mode (sway's "basalt-voice").
func (a *Adapter) SetVoiceKeys(_ context.Context, on bool) error {
	a.rec(fmt.Sprintf("voicekeys %v", on))
	return nil
}

func (a *Adapter) Name() string {
	if a.Niri {
		return "niri"
	}
	return "fake"
}
func (a *Adapter) Version(context.Context) string { return "fake 1" }
func (a *Adapter) Caps() compositor.Caps {
	return compositor.Caps{Floating: true, MoveResize: true, FloatByDefault: true, LiveCorners: true, LiveBorders: true, Events: true, Pointer: true, Minimize: true, TitleBars: true}
}
func (a *Adapter) Windows(context.Context) ([]compositor.Window, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]compositor.Window(nil), a.Wins...), nil
}
func (a *Adapter) Workspaces(context.Context) ([]compositor.Workspace, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]compositor.Workspace(nil), a.Spaces...)
	for i := range out {
		for _, w := range a.Wins {
			if w.Workspace == out[i].ID {
				out[i].Windows++
			}
		}
	}
	return out, nil
}

// Outputs returns a copy, as the real adapters return a new list each
// time: the daemon labels and numbers the list it gets in place.
func (a *Adapter) Outputs(context.Context) ([]compositor.Output, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]compositor.Output(nil), a.Outs...), nil
}
func (a *Adapter) find(id string) (int, error) {
	for i, w := range a.Wins {
		if w.ID == id {
			return i, nil
		}
	}
	return -1, fmt.Errorf("no window %s", id)
}
func (a *Adapter) Focus(_ context.Context, id string) error {
	a.rec("focus " + id)
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	for j := range a.Wins {
		a.Wins[j].Focused = j == i
	}
	return nil
}
func (a *Adapter) Close(_ context.Context, id string) error {
	a.rec("close " + id)
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	a.Wins = append(a.Wins[:i], a.Wins[i+1:]...)
	return nil
}
func (a *Adapter) SetFloating(_ context.Context, id string, on bool) error {
	a.rec("floating " + id + " " + strconv.FormatBool(on))
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	a.Wins[i].Floating = on
	return nil
}
func (a *Adapter) MoveResize(_ context.Context, id string, r compositor.Rect) error {
	a.rec(fmt.Sprintf("move %s %d %d %d %d", id, r.X, r.Y, r.W, r.H))
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	a.Wins[i].Floating, a.Wins[i].Rect = true, r
	return nil
}
func (a *Adapter) MoveToWorkspace(_ context.Context, id string, ws compositor.Workspace) error {
	a.rec("to_workspace " + id + " " + ws.Name)
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	from := a.Wins[i].Workspace
	if ws.ID == "" {
		// By name or number (a workspace created on demand).
		for _, s := range a.Spaces {
			if s.Name == ws.Name || ws.Index > 0 && s.Index == ws.Index {
				ws = s
			}
		}
		if ws.ID == "" {
			ws.ID = "n" + strconv.Itoa(len(a.Spaces)+20)
			if ws.Name == "" {
				ws.Name = strconv.Itoa(ws.Index)
			}
			a.Spaces = append(a.Spaces, ws)
		}
	}
	a.Wins[i].Workspace = ws.ID
	if a.Niri {
		a.dropEmpty(from)
	}
	return nil
}

// dropEmpty removes a workspace no window is on and that is not shown, and
// numbers the ones after it on its output again (niri).
func (a *Adapter) dropEmpty(id string) {
	at := -1
	for j, s := range a.Spaces {
		if s.ID == id && !s.Focused && !s.Visible {
			at = j
		}
	}
	if at < 0 {
		return
	}
	for _, w := range a.Wins {
		if w.Workspace == id {
			return
		}
	}
	gone := a.Spaces[at]
	a.Spaces = append(a.Spaces[:at], a.Spaces[at+1:]...)
	for j := range a.Spaces {
		s := &a.Spaces[j]
		if s.Output == gone.Output && s.Index > gone.Index {
			s.Index--
			s.Name = strconv.Itoa(s.Index)
		}
	}
}
func (a *Adapter) SwitchWorkspace(_ context.Context, ws compositor.Workspace) error {
	a.rec("workspace " + ws.Name)
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.Spaces {
		a.Spaces[i].Focused = a.Spaces[i].ID == ws.ID || a.Spaces[i].Name == ws.Name
	}
	return nil
}
func (a *Adapter) Spawn(_ context.Context, argv []string) error {
	a.rec(fmt.Sprintf("spawn %q", argv))
	a.mu.Lock()
	defer a.mu.Unlock()
	ws := a.SpawnWorkspace
	if ws == "" {
		ws = "10"
	}
	a.Wins = append(a.Wins, compositor.Window{ID: strconv.Itoa(a.nextID), AppID: argv[0], Title: argv[0], Workspace: ws, Floating: true})
	a.nextID++
	return nil
}
func (a *Adapter) ApplyStyle(_ context.Context, s compositor.Style) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Style = s
	a.Calls = append(a.Calls, fmt.Sprintf("style radius=%d", s.CornerRadius))
	return nil
}
func (a *Adapter) Subscribe(ctx context.Context) (<-chan compositor.Event, error) {
	ch := make(chan compositor.Event, 8)
	a.mu.Lock()
	a.subs = append(a.subs, ch)
	a.mu.Unlock()
	go func() {
		<-ctx.Done()
		a.mu.Lock()
		for i, c := range a.subs {
			if c == ch {
				a.subs = append(a.subs[:i], a.subs[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
		close(ch)
	}()
	return ch, nil
}

// emit sends an event to the subscribers (dropped when one is behind, as
// the real adapters do).
func (a *Adapter) emit(kind string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.subs {
		select {
		case c <- compositor.Event{Kind: kind}:
		default:
		}
	}
}

// SetFrame records a frame change and sets the window's decoration
// ("server" with the frame, "none" without; client-side windows keep
// theirs).
func (a *Adapter) SetFrame(_ context.Context, id string, on bool) error {
	a.rec(fmt.Sprintf("frame %s %v", id, on))
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	if a.Wins[i].Decoration == "client" {
		return nil
	}
	if on {
		a.Wins[i].Decoration = "server"
	} else {
		a.Wins[i].Decoration = "none"
	}
	return nil
}

// PointerMove records a pointer move.
func (a *Adapter) PointerMove(_ context.Context, x, y int) error {
	a.rec(fmt.Sprintf("pointer move %d %d", x, y))
	return nil
}

// PointerButton records a button action.
func (a *Adapter) PointerButton(_ context.Context, button, action string) error {
	a.rec("pointer " + action + " " + button)
	return nil
}

// PointerScroll records a scroll.
func (a *Adapter) PointerScroll(_ context.Context, dx, dy int) error {
	a.rec(fmt.Sprintf("pointer scroll %d %d", dx, dy))
	return nil
}

// Minimize hides a window (no workspace, state minimized).
func (a *Adapter) Minimize(_ context.Context, id string) error {
	a.rec("minimize " + id)
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	a.Wins[i].Workspace, a.Wins[i].State, a.Wins[i].Focused = "", "minimized", false
	return nil
}

// Unminimize shows a window on the focused workspace and focuses it.
func (a *Adapter) Unminimize(_ context.Context, id string) error {
	a.rec("unminimize " + id)
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.find(id)
	if err != nil {
		return err
	}
	ws := ""
	for _, s := range a.Spaces {
		if s.Focused {
			ws = s.ID
		}
	}
	for j := range a.Wins {
		a.Wins[j].Focused = j == i
	}
	a.Wins[i].Workspace, a.Wins[i].State = ws, ""
	return nil
}

// SetKeyboard records the keyboard.
func (a *Adapter) SetKeyboard(_ context.Context, kb compositor.KeyboardConfig) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Kbd, a.KbdIndex = kb, 0
	a.Calls = append(a.Calls, fmt.Sprintf("keyboard %s (%s) %s", kb.Layout, kb.Variant, kb.Options))
	return nil
}

// KeyboardState reports the layouts last set, by their XKB names.
func (a *Adapter) KeyboardState(context.Context) (compositor.KeyboardState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Kbd.Layout == "" {
		return compositor.KeyboardState{}, nil
	}
	names := strings.Split(a.Kbd.Layout, ",")
	return compositor.KeyboardState{Names: names, Current: a.KbdIndex % len(names), Live: true}, nil
}

// SwitchLayout moves the active layout.
func (a *Adapter) SwitchLayout(_ context.Context, index int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if index < 0 {
		a.KbdIndex++
	} else {
		a.KbdIndex = index
	}
	a.Calls = append(a.Calls, fmt.Sprintf("switch layout %d", index))
	return nil
}

// fakeLogical is the logical size of a display (truncated, as wlroots).
func fakeLogical(d *compositor.Display) {
	if !d.Enabled {
		d.X, d.Y, d.Width, d.Height = 0, 0, 0, 0
		return
	}
	w, h := d.Mode.Width, d.Mode.Height
	if strings.HasSuffix(d.Transform, "90") || strings.HasSuffix(d.Transform, "270") {
		w, h = h, w
	}
	s := d.Scale
	if s <= 0 {
		s = 1
	}
	d.Width, d.Height = int(float64(w)/s), int(float64(h)/s)
}

// Displays lists the connected displays (Disps); nil Disps: one 1920x1080
// virtual display.
func (a *Adapter) Displays(context.Context) ([]compositor.Display, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Disps == nil {
		m := compositor.DisplayMode{Width: 1920, Height: 1080, Refresh: 60000}
		a.Disps = []compositor.Display{{Name: "Virtual-1", Make: "Basalt", Model: "Virtual", Serial: "0001", Enabled: true,
			Mode: m, Modes: []compositor.DisplayMode{m}, Scale: 1, Transform: "normal", Width: 1920, Height: 1080}}
	}
	out := make([]compositor.Display, len(a.Disps))
	for i, d := range a.Disps {
		d.Modes = append([]compositor.DisplayMode(nil), d.Modes...)
		out[i] = d
	}
	return out, nil
}

// ConfigureDisplays applies configs to Disps and records them; FailNext
// makes the next call fail (after applying nothing).
func (a *Adapter) ConfigureDisplays(_ context.Context, cfgs []compositor.DisplayConfig) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.DispFail != nil {
		err := a.DispFail
		a.DispFail = nil
		return err
	}
	for _, c := range cfgs {
		found := false
		for i := range a.Disps {
			d := &a.Disps[i]
			if d.Name != c.Name {
				continue
			}
			found = true
			d.Enabled = c.Enabled
			if c.Enabled {
				if c.Mode != nil {
					d.Mode = *c.Mode
				}
				if c.Scale > 0 {
					d.Scale = c.Scale
				}
				if c.Transform != "" {
					d.Transform = c.Transform
				}
				if c.Position != nil {
					d.X, d.Y = c.Position.X, c.Position.Y
				}
			}
			x, y := d.X, d.Y
			fakeLogical(d)
			if d.Enabled {
				d.X, d.Y = x, y
			}
		}
		if !found {
			return fmt.Errorf("fake: no display %s", c.Name)
		}
		a.Calls = append(a.Calls, fmt.Sprintf("display %s on=%v", c.Name, c.Enabled))
	}
	return nil
}

// SetDisplaysStartup records the start-up list.
func (a *Adapter) SetDisplaysStartup(list []compositor.DisplayStartup) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Startup = append([]compositor.DisplayStartup(nil), list...)
	return nil
}
