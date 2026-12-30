// Package compositor is the window-management seam of the shell: one
// interface that the rest of the shell (actions, MCP tools, the panel)
// uses, and one backend per compositor. Backends speak the compositor's
// own IPC (sway: the i3 JSON IPC; niri: its JSON socket), so the
// compositor can be swapped without touching the shell.
package compositor

import (
	"context"
	"errors"
	"os"
	"strconv"
)

// Rect is a rectangle in global layout coordinates (logical pixels).
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"width"`
	H int `json:"height"`
}

// Window is a toplevel as the shell sees it.
type Window struct {
	ID        string `json:"id"`
	AppID     string `json:"app_id"`
	Title     string `json:"title"`
	PID       int    `json:"pid,omitempty"`
	Workspace string `json:"workspace"`
	Focused   bool   `json:"focused"`
	Floating  bool   `json:"floating"`
	XWayland  bool   `json:"xwayland,omitempty"`
	// Instance is an X11 window's WM_CLASS instance (AppID holds its
	// class), when the compositor reports it; desktop entries may name
	// either in StartupWMClass.
	Instance string `json:"instance,omitempty"`
	Rect     Rect   `json:"rect"`
	// ForeignID is the window's ext-foreign-toplevel-list identifier, when
	// the compositor reports it (sway 1.11+): screen capture of exactly
	// this window (grim -T), without the windows on top of it.
	ForeignID string `json:"foreign_id,omitempty"`
	// State is "" (normal), "minimized" (hidden; the panel's window list
	// restores it), "maximized", "left" or "right" (snapped halves) or
	// "grid" (on cells of the window grid).
	State string `json:"state,omitempty"`
	// Shown is how the shell names the window on a confirmation sheet when
	// it was fixed earlier (a plan's steps keep the words the person
	// approved); set by the daemon, never by a compositor.
	Shown string `json:"-"`
	// Parent is the window this one is a dialog of, when the compositor
	// reports it.
	Parent string `json:"parent,omitempty"`
	// Decoration is who draws the title bar: "client" (the app's own
	// headerbar), "server" (the compositor's themed title bar) or "".
	Decoration string `json:"decoration,omitempty"`
	// App is the desktop id of the window's application, as the dock's
	// matcher finds it ("" when no installed entry names it): the same
	// answer for the dock, the panel's window list and agents. Set by
	// the daemon, never by a compositor.
	App string `json:"app,omitempty"`
}

// Workspace is one workspace. ID is what Switch takes; Index is the
// number people use ("workspace 2").
type Workspace struct {
	ID      string `json:"id"`
	Index   int    `json:"index"`
	Name    string `json:"name"`
	Output  string `json:"output"`
	Focused bool   `json:"focused"`
	Visible bool   `json:"visible"`
	Windows int    `json:"windows"`
	// Rect is the usable area (the output minus panels), when known.
	Rect Rect `json:"rect"`
}

// Output is a monitor with its usable area.
type Output struct {
	Name    string  `json:"name"`
	Rect    Rect    `json:"rect"`
	Scale   float64 `json:"scale"`
	Focused bool    `json:"focused"`
	// Make, Model and Serial are what the monitor reports (its EDID), as
	// the compositor's IPC gives them; the shell names displays from them
	// (internal/display Labels). Clients see Label instead.
	Make   string `json:"-"`
	Model  string `json:"-"`
	Serial string `json:"-"`
	// Label is the display's human name, the same on every page
	// ("LG ULTRAWIDE", "Built-in display"), set by the daemon.
	Label string `json:"label,omitempty"`
	// Internal is a laptop's built-in panel (eDP, LVDS, DSI).
	Internal bool `json:"internal,omitempty"`
	// Number is the display's number, the same on every page (1 is the
	// main display: internal/display ChooseMain and Order), and Main says
	// it is the main display; set by the daemon.
	Number int  `json:"number,omitempty"`
	Main   bool `json:"main,omitempty"`
}

// Caps says what a backend can do, so tools can be honest about it.
type Caps struct {
	Floating        bool `json:"floating"`         // windows can float
	MoveResize      bool `json:"move_resize"`      // floating windows can be placed exactly
	FloatByDefault  bool `json:"float_by_default"` // the shipped config floats new windows
	LiveCorners     bool `json:"live_corners"`     // window corner radius changes at runtime
	LiveShadows     bool `json:"live_shadows"`     // window shadows change at runtime
	LiveBorders     bool `json:"live_borders"`     // border colors and width change at runtime
	Animations      bool `json:"animations"`       // the compositor animates windows
	ConfigReload    bool `json:"config_reload"`    // style is applied by rewriting a watched config file
	Events          bool `json:"events"`           // event stream for live updates
	WorkspaceByName bool `json:"workspace_by_name"`
	Pointer         bool `json:"pointer"`          // absolute pointer moves and clicks (Pointer interface)
	ToplevelCapture bool `json:"toplevel_capture"` // windows carry a foreign-toplevel identifier
	Minimize        bool `json:"minimize"`         // windows can be minimized and restored (Minimizer)
	// ClientMaximize: the maximize button of client-side decorations
	// works (xdg-shell requests): the compositor honors it, or hands it
	// to the shell (Basalt OS's SwayFX). Plain sway does neither (it
	// advertises only fullscreen): there the shell offers maximize and
	// minimize through the panel, the window menu and keys only, and asks
	// GTK to show only the close button.
	ClientMaximize bool `json:"client_maximize"`
	// ClientMinimize: the minimize button works.
	ClientMinimize bool `json:"client_minimize"`
	// TitleBars: the compositor draws title bars for windows that do not
	// draw their own.
	TitleBars bool `json:"title_bars"`
}

// Style is the part of the theme the compositor draws (window borders,
// corners, shadows, gaps, animations).
type Style struct {
	CornerRadius  int    `json:"corner_radius"`
	BorderWidth   int    `json:"border_width"`
	Gaps          int    `json:"gaps"`
	FocusColor    string `json:"focus_color"`    // #RRGGBB
	Accent        string `json:"accent"`         // #RRGGBB: niri's focus ring
	InactiveColor string `json:"inactive_color"` // #RRGGBB
	UrgentColor   string `json:"urgent_color"`
	Shadows       bool   `json:"shadows"`
	ShadowColor   string `json:"shadow_color"` // #RRGGBBAA
	ShadowBlur    int    `json:"shadow_blur"`
	// ShadowOffsetY drops the shadow below the window (px); the inactive
	// windows' shadow is lighter (ShadowInactive, #RRGGBBAA).
	ShadowOffsetY  int    `json:"shadow_offset_y"`
	ShadowInactive string `json:"shadow_inactive_color,omitempty"`
	Blur           bool   `json:"blur"`
	// LayerBlur blurs what is behind the shell's translucent surfaces (the
	// panel and the popovers), where the compositor can; never behind
	// windows (Blur), and off without a GPU.
	LayerBlur   bool    `json:"layer_blur"`
	DimInactive float64 `json:"dim_inactive"`
	Animations  bool    `json:"animations"`
	CursorTheme string  `json:"cursor_theme"`
	CursorSize  int     `json:"cursor_size"`
	// Title bars (drawn by the compositor for windows without their own).
	Title TitleStyle `json:"title"`
}

// TitleStyle is the compositor's title bar, from the theme tokens.
type TitleStyle struct {
	Font        string  `json:"font"`         // family
	Size        float64 `json:"size"`         // points
	Align       string  `json:"align"`        // left, center
	PadX        int     `json:"pad_x"`        // horizontal padding (px)
	PadY        int     `json:"pad_y"`        // vertical padding (px)
	FocusedBg   string  `json:"focused_bg"`   // #RRGGBB, also the focused frame
	FocusedText string  `json:"focused_text"` // #RRGGBB
	InactiveBg  string  `json:"inactive_bg"`
	InactiveTxt string  `json:"inactive_text"`
	UrgentBg    string  `json:"urgent_bg"`
	UrgentText  string  `json:"urgent_text"`
	Radius      int     `json:"radius"` // corner radius, where the compositor draws one
	ColorScheme string  `json:"color_scheme"`
}

// Event is a change notification. Kind is "windows", "workspaces",
// "outputs", "keyboard" (the layouts or the active layout changed),
// "pointer" (a touchpad or a mouse came, went or changed its settings),
// "mode" (the compositor's key binding mode changed to Mode: sway) or
// "request" (an application asked something for its own window: Window
// and Request); consumers refetch what they need.
type Event struct {
	Kind string `json:"kind"`
	Mode string `json:"mode,omitempty"`
	// Window asked for Request: one of the Request constants below.
	Window  string `json:"window,omitempty"`
	Request string `json:"request,omitempty"`
	// X and Y are where RequestMenu wants the menu, in the layout.
	X int `json:"x,omitempty"`
	Y int `json:"y,omitempty"`
}

// What an application asks for its own window, with the buttons or the
// menu of the title bar it draws.
const (
	RequestMaximize   = "maximize"
	RequestUnmaximize = "unmaximize"
	RequestMinimize   = "minimize"
	RequestUnminimize = "unminimize"
	RequestMenu       = "menu"
)

// Maximizer is implemented by backends that can tell an application that
// the shell holds its window maximized, or no longer does: it then draws
// its title bar's buttons and its edges accordingly.
type Maximizer interface {
	// SetMaximized tells it without changing the window's size.
	SetMaximized(ctx context.Context, id string, on bool) error
	// MoveResizeMaximized is MoveResize that tells it at the same time.
	// Two steps would not do: an application drops or grows the shadow
	// around its window as soon as it is told, and the compositor takes
	// that change, still at the old size, for the size it wants.
	MoveResizeMaximized(ctx context.Context, id string, r Rect, on bool) error
}

// Adapter is one compositor backend.
type Adapter interface {
	Name() string
	Version(ctx context.Context) string
	Caps() Caps
	Windows(ctx context.Context) ([]Window, error)
	Workspaces(ctx context.Context) ([]Workspace, error)
	Outputs(ctx context.Context) ([]Output, error)
	Focus(ctx context.Context, id string) error
	Close(ctx context.Context, id string) error
	SetFloating(ctx context.Context, id string, on bool) error
	// MoveResize makes the window floating and places it at r.
	MoveResize(ctx context.Context, id string, r Rect) error
	MoveToWorkspace(ctx context.Context, id string, ws Workspace) error
	SwitchWorkspace(ctx context.Context, ws Workspace) error
	Spawn(ctx context.Context, argv []string) error
	ApplyStyle(ctx context.Context, s Style) error
	// Subscribe delivers events until ctx ends. The channel closes when
	// the connection drops.
	Subscribe(ctx context.Context) (<-chan Event, error)
}

// Pointer is implemented by backends that can move the pointer and
// click, for the agents' last-resort input (after the person granted a
// control session). Coordinates are global layout coordinates.
type Pointer interface {
	PointerMove(ctx context.Context, x, y int) error
	// PointerButton presses, releases or clicks (press then release)
	// "left", "right" or "middle".
	PointerButton(ctx context.Context, button, action string) error
	// PointerScroll scrolls by steps (positive dy is down, dx is right).
	PointerScroll(ctx context.Context, dx, dy int) error
}

// Framer is implemented by backends that draw title bars and frames
// around windows and can take them away from one window and give them
// back (sway: "border none" and "border normal"). The shell uses it for
// maximized windows: the whole work area goes to the app, and the panel
// entry carries the title and the close button.
type Framer interface {
	// SetFrame gives a window the compositor's title bar and frame (on)
	// or takes them away (off). Windows that draw their own decorations
	// are never changed.
	SetFrame(ctx context.Context, id string, on bool) error
}

// Minimizer is implemented by backends that can hide a window and bring
// it back (sway: the scratchpad).
type Minimizer interface {
	Minimize(ctx context.Context, id string) error
	// Unminimize shows the window on the current workspace and focuses it.
	Unminimize(ctx context.Context, id string) error
}

// VoiceKeys is implemented by backends that can bind keys only while
// the microphone is open in "press to start and stop": Escape cancels
// the utterance, and Super+V keeps working. Outside of it Escape belongs
// to the apps. sway does it with a binding mode ("basalt-voice" in the
// shell's sway config); niri cannot change its bindings at run time.
type VoiceKeys interface {
	SetVoiceKeys(ctx context.Context, on bool) error
}

// GridKeys is implemented by backends that hold a binding mode while a
// window grid key sequence goes on (sway: "basalt-grid", entered by the
// key binding itself and left by sway on Super's release). EndGridKeys
// leaves that mode when the sequence ends by its timeout; it does nothing
// when the compositor is in another mode.
type GridKeys interface {
	EndGridKeys(ctx context.Context) error
}

// GridLetterKeys is implemented by backends whose window grid keys
// without a keypad (Super+Ctrl with letters) can be turned on and off
// (Settings, Windows): sway.
type GridLetterKeys interface {
	SetGridLetterKeys(ctx context.Context, on bool) error
}

// GridKeysMode is the binding mode of the window grid's key sequence in
// the shell's sway config. Backends with mode events report it as an
// Event of Kind "mode": the daemon's watchdog leaves the mode when no key
// sequence keeps it (internal/shell/grid.go).
const GridKeysMode = "basalt-grid"

// PointerRefresher is implemented by backends that can send the
// pointer's position again to the surface under it without moving it
// (sway: "seat - cursor move 0 0"). A shell surface that maps under a
// still pointer gets no pointer event otherwise; the window menu opened
// by a right click on a sway title bar learns where the pointer is from
// it.
type PointerRefresher interface {
	RefreshPointer(ctx context.Context) error
}

// KeyboardConfig is the keyboard of the session, in XKB names already
// checked against the system's registry (internal/keyboard). Zero repeat
// values leave the compositor's defaults.
type KeyboardConfig struct {
	Layout      string `json:"layout"`  // "br,us"
	Variant     string `json:"variant"` // ",intl"
	Model       string `json:"model"`
	Options     string `json:"options"` // "grp:alt_shift_toggle,compose:ralt"
	RepeatDelay int    `json:"repeat_delay"`
	RepeatRate  int    `json:"repeat_rate"`
	// SystemLayouts: the layouts are the system's. They are set on the
	// running session, but the file the next session starts with does
	// not name them, so it follows the system's layouts as they are then.
	SystemLayouts bool `json:"system_layouts"`
}

// KeyboardState is what the seat's keyboards use now.
type KeyboardState struct {
	Names   []string `json:"names"`   // the layouts, in the compositor's words
	Current int      `json:"current"` // index of the active one
	// Live: a keyboard reported them. Virtual keyboards (an agent's, wtype)
	// keep their own keymap, so a session with only those reports none.
	Live bool `json:"live"`
}

// Keyboard is implemented by backends that set the keyboard layouts of
// the running session and switch between them.
type Keyboard interface {
	SetKeyboard(ctx context.Context, kb KeyboardConfig) error
	KeyboardState(ctx context.Context) (KeyboardState, error)
	// SwitchLayout goes to the layout at index, or the next one when
	// index is negative.
	SwitchLayout(ctx context.Context, index int) error
}

// DisplayMode is one mode of a display: its size in pixels and its
// refresh rate in mHz (0: unknown).
type DisplayMode struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Refresh   int  `json:"refresh"`
	Preferred bool `json:"preferred,omitempty"`
}

// Display is a connected output with everything Settings, Displays
// shows: its identity (make, model, serial), its modes, and what it uses
// now. A disabled display keeps its identity and modes; its position and
// logical size are then zero.
type Display struct {
	Name    string        `json:"name"` // connector: eDP-1, DP-2, HEADLESS-1
	Make    string        `json:"make"`
	Model   string        `json:"model"`
	Serial  string        `json:"serial"`
	Enabled bool          `json:"enabled"`
	Mode    DisplayMode   `json:"mode"`
	Modes   []DisplayMode `json:"modes"`
	Scale   float64       `json:"scale"`
	// Transform: normal, 90, 180, 270, flipped, flipped-90, flipped-180,
	// flipped-270 (wl_output's transforms, in sway's words).
	Transform string `json:"transform"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	// Width and Height are the logical size (after scale and transform).
	Width  int `json:"width"`
	Height int `json:"height"`
	// PhysWidth and PhysHeight are the physical size in millimeters, as
	// the display reports it (0: unknown).
	PhysWidth  int  `json:"phys_width"`
	PhysHeight int  `json:"phys_height"`
	Focused    bool `json:"focused"`
}

// DisplayPoint is a position in the global layout (logical pixels).
type DisplayPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// DisplayConfig is what to set on one display. Zero values leave the
// display's current value: a nil Mode or Position, a zero Scale, an
// empty Transform. Enabled is always applied.
type DisplayConfig struct {
	Name      string        `json:"name"`
	Enabled   bool          `json:"enabled"`
	Mode      *DisplayMode  `json:"mode,omitempty"`
	Scale     float64       `json:"scale,omitempty"`
	Transform string        `json:"transform,omitempty"`
	Position  *DisplayPoint `json:"position,omitempty"`
}

// Displays is implemented by backends that list the connected displays
// with their modes and configure them at run time.
type Displays interface {
	Displays(ctx context.Context) ([]Display, error)
	// ConfigureDisplays applies the configs in order; enabling ones come
	// before disabling ones, so the session is never left without a
	// display in between.
	ConfigureDisplays(ctx context.Context, cfgs []DisplayConfig) error
}

// DisplayStartup is a monitor's settings for the start of a session,
// before the daemon runs: by identity ("Make Model Serial"), never a
// position or "off" (the monitors connected then are not known yet).
type DisplayStartup struct {
	ID        string       `json:"id"`
	Mode      *DisplayMode `json:"mode,omitempty"`
	Scale     float64      `json:"scale"`
	Transform string       `json:"transform"`
}

// DisplaysStartup is implemented by backends whose configuration file can
// carry the monitors' settings (sway: a managed include), so the session's
// first frame already uses them.
type DisplaysStartup interface {
	SetDisplaysStartup(list []DisplayStartup) error
}

// KeyBinding is one of the person's key shortcuts (internal/shortcuts):
// keys written "Super+Shift+S" (modifiers Super, Ctrl, Alt, Shift, then an
// XKB key name) and the program and arguments it runs.
type KeyBinding struct {
	Keys    string   `json:"keys"`
	Command []string `json:"command"`
}

// Shortcuts is implemented by backends that bind the person's shortcuts
// in the running session and in the file the next session starts with.
type Shortcuts interface {
	SetShortcuts(ctx context.Context, list []KeyBinding) error
}

// ErrUnsupported is returned for an operation a backend cannot do.
var ErrUnsupported = errors.New("not supported by this compositor")

// ErrNoCompositor means no supported compositor was found.
var ErrNoCompositor = errors.New("no supported compositor (set SWAYSOCK or NIRI_SOCKET)")

// Factory builds an adapter from the environment, or returns nil.
type Factory func() Adapter

type named struct {
	name string
	f    Factory
}

var factories []named

// Register adds a backend factory under a name; backends call it from init.
func Register(name string, f Factory) { factories = append(factories, named{name, f}) }

// Detect returns the backend named by BASALT_SHELL_COMPOSITOR (set by
// basalt-session; "none" for no compositor), else the first backend whose
// compositor is running, or a stub that answers every call with
// ErrNoCompositor.
func Detect() Adapter {
	want := os.Getenv("BASALT_SHELL_COMPOSITOR")
	if want == "none" {
		return None{}
	}
	for _, f := range factories {
		if want != "" && f.name != want {
			continue
		}
		if a := f.f(); a != nil {
			return a
		}
	}
	return None{}
}

// FindWorkspace resolves a reference (index number, id or name) against
// the current workspaces.
func FindWorkspace(list []Workspace, ref string) (Workspace, bool) {
	for _, w := range list {
		if w.ID == ref || w.Name == ref {
			return w, true
		}
	}
	for _, w := range list {
		if strconv.Itoa(w.Index) == ref {
			return w, true
		}
	}
	return Workspace{}, false
}

// InputDevice is a pointing device of the seat (a touchpad or a mouse),
// as the compositor reports it. The libinput fields are nil (or empty)
// when the device does not support the setting, so Settings shows only
// what a device can do; their values are what it uses now.
type InputDevice struct {
	// ID is the compositor's identifier ("2362:597:UNIW0001:00_093A:0255_Touchpad").
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is "touchpad" or "mouse" (any other relative pointer: a mouse,
	// a trackball, a trackpoint, a touchpad's own buttons).
	Kind string `json:"kind"`
	// Vendor and Product are the USB or bus ids (0: unknown): a touchpad's
	// own pointer interfaces share them and are not an external mouse.
	Vendor  int `json:"-"`
	Product int `json:"-"`
	// SendEvents is "enabled", "disabled" or "disabled_on_external_mouse"
	// ("" when not reported).
	SendEvents    string   `json:"send_events,omitempty"`
	Tap           *bool    `json:"tap,omitempty"`
	NaturalScroll *bool    `json:"natural_scroll,omitempty"`
	Speed         *float64 `json:"speed,omitempty"`
	AccelProfile  string   `json:"accel_profile,omitempty"`
	LeftHanded    *bool    `json:"left_handed,omitempty"`
	DWT           *bool    `json:"dwt,omitempty"`
	ScrollMethod  string   `json:"scroll_method,omitempty"`
	ClickMethod   string   `json:"click_method,omitempty"`
}

// PointerInfo is the pointing devices of the seat. Detailed: the
// compositor reports each device's settings and capabilities (sway);
// without it (niri, whose IPC lists no input devices) the list comes from
// the kernel and carries no settings.
type PointerInfo struct {
	Devices  []InputDevice `json:"devices"`
	Detailed bool          `json:"detailed"`
}

// TouchpadConfig is what to set on every touchpad. Nil or empty fields
// leave the device's own default.
type TouchpadConfig struct {
	// Events: "enabled", "disabled" or "disabled_on_external_mouse".
	Events        string   `json:"events"`
	Tap           *bool    `json:"tap,omitempty"`
	NaturalScroll *bool    `json:"natural_scroll,omitempty"`
	Speed         *float64 `json:"speed,omitempty"`
	DWT           *bool    `json:"dwt,omitempty"`
	ScrollMethod  string   `json:"scroll_method,omitempty"` // two_finger, edge
	ClickMethod   string   `json:"click_method,omitempty"`  // button_areas, clickfinger
}

// MouseConfig is what to set on every other pointing device.
type MouseConfig struct {
	NaturalScroll *bool    `json:"natural_scroll,omitempty"`
	Speed         *float64 `json:"speed,omitempty"`
	AccelProfile  string   `json:"accel_profile,omitempty"` // flat, adaptive
	LeftHanded    *bool    `json:"left_handed,omitempty"`
}

// PointerConfig is the person's mouse and touchpad settings for the
// compositor, already checked (internal/pointer).
type PointerConfig struct {
	Touchpad TouchpadConfig `json:"touchpad"`
	Mouse    MouseConfig    `json:"mouse"`
}

// PointerDevices is implemented by backends that list the seat's
// pointing devices and set them at run time (sway: input commands over
// IPC, which also hold for devices plugged in later; niri: a managed
// include it reloads). Neither touches the person's own config.
type PointerDevices interface {
	PointerDevices(ctx context.Context) (PointerInfo, error)
	SetPointer(ctx context.Context, cfg PointerConfig) error
}
