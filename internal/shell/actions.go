package shell

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/dock"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/theme"
	"github.com/basalt-os/basalt-shell/internal/wingrid"
)

// Param describes one action parameter (rendered as JSON Schema for MCP).
type Param struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"` // string, integer, number, boolean, object, array
	Description string   `json:"description"`
	Enum        []string `json:"enum,omitempty"`
	Required    bool     `json:"required,omitempty"`
}

// ActionDef is one typed action of the closed set. Nothing outside this
// set can be asked of the desktop: an agent, the command bar and the UI
// all go through the same definitions and validators.
type ActionDef struct {
	Name        string  `json:"name"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Params      []Param `json:"params"`
	// Agent marks actions only an agent connection may propose (control
	// sessions, screenshots); the command bar never produces them.
	Agent bool `json:"agent,omitempty"`
	// Person marks actions planned only from the person's own words (the
	// command bar or push to talk): sending mail, typing dictated text,
	// moving files. Agent connections cannot propose them.
	Person bool `json:"person,omitempty"`
	// UI marks Person actions the shell UI may also run directly, after
	// its own confirmation (the power menu): never an agent.
	UI bool `json:"ui,omitempty"`
	// Editable lists the parameters the person may change on the
	// confirmation itself (the text of an e-mail draft); the action is
	// planned again with the edited values before it runs.
	Editable []string `json:"editable,omitempty"`
	plan     func(ctx context.Context, p *planner, args map[string]any) (step, error)
}

// step is one planned action: a human summary and, for actions that are
// not theme changes, a function that performs it. Theme actions change
// the planner's working settings instead; the proposal commits them once.
type step struct {
	Summary string
	// Preview is what the person must see before confirming, exactly as
	// it will be done (an e-mail's recipient, subject and text; the list
	// of file moves). Shown by the shell UI, recorded in the activity log.
	Preview map[string]any
	run     func(ctx context.Context) (any, error)
	// Quote and Detail are an agent's own words the sheet shows with the
	// step, apart and quoted (StepInfo); Destructive marks a step that
	// closes or discards something.
	Quote, Detail string
	Destructive   bool
	// end runs when the proposal ends without being applied (declined,
	// expired, failed): undo what the preview put on screen.
	end func(status string)
}

// launchWords are a launch's words on a sheet: the exact desktop id first
// (it cannot be pushed out of sight by a long name), then the entry's name,
// cleaned and cut, and whether the entry is the person's own (in the home
// folder, where any program of theirs can write one).
func launchWords(app apps.App, ws string) string {
	id, name := shownText(app.ID, 80), shownText(app.Name, 60)
	home := appFromHome(app)
	ws = shownText(ws, 30)
	switch {
	case ws == "" && !home:
		return i18n.G("Launch %s (named \"%s\")", id, name)
	case ws == "":
		return i18n.G("Launch %s (named \"%s\", from your home folder)", id, name)
	case !home:
		return i18n.G("Launch %s (named \"%s\") on workspace %s", id, name, ws)
	}
	return i18n.G("Launch %s (named \"%s\", from your home folder) on workspace %s", id, name, ws)
}

// appFromHome reports a desktop entry in the person's home folder.
func appFromHome(app apps.App) bool {
	if app.Path == "" {
		return false
	}
	for _, dir := range []string{os.Getenv("XDG_DATA_HOME"), os.Getenv("HOME")} {
		if dir != "" && strings.HasPrefix(filepath.Clean(app.Path), filepath.Clean(dir)+"/") {
			return true
		}
	}
	return false
}

// detailOf is the start of an agent's longer text as a sheet shows it on
// one line: line breaks as a visible mark, cut with a count of what is not
// shown.
func detailOf(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " \u21b5 ")
	const max = 160
	if n := utf8.RuneCountInString(s); n > max {
		r := []rune(s)
		return string(r[:max]) + " " + i18n.G("(%d more characters)", n-max)
	}
	return s
}

// personError is a planning error written for the person, in their
// language: shown as it is, without the action's name in front
// ("app.launch: ...").
type personError struct{ msg string }

func (e personError) Error() string { return e.msg }

// planner carries what planning needs and the working theme settings,
// so that several theme actions in one proposal compose.
type planner struct {
	c        *Core
	windows  []compositor.Window
	spaces   []compositor.Workspace
	outputs  []compositor.Output
	settings theme.Settings
	touched  bool // settings changed
	meta     Meta // who asks
	// desk maps a window to its application's desktop id (deskID).
	desk func(compositor.Window) string
	// plan: planning a step of a plan (plan.go): stricter texts; strict:
	// window references are exact ids (or a launched window, bound).
	plan, strict bool
	// keepFocus: a launch gives the keyboard back to the window that had
	// it when its own window takes it (a plan's launches).
	keepFocus bool
	// launchWait: app.launch waits this long for the new window (agents'
	// requests and plans; 0: the person's own launch returns at once).
	launchWait time.Duration
	// bound resolves the references of a plan's steps to the windows its
	// earlier steps launched ("$1"; plan.go); ok false: not such a reference.
	bound func(ref string) (w compositor.Window, ok bool, err error)
}

// window resolves a window reference: "focused", a window id, the
// window's app id, the desktop id of its application (the dock's mapping
// between desktop entries and windows: an agent launches
// com.google.Chrome and gets a window whose app id is google-chrome), or
// a fragment of an app id or title. When several windows match, an agent
// gets an error that lists them (it picks one by id); the person's own
// requests (the command bar, the voice) take the focused one, else the
// first.
func (p *planner) window(ref any) (compositor.Window, error) {
	s := strings.TrimSpace(fmt.Sprint(ref))
	if s == "" || s == "<nil>" {
		return compositor.Window{}, errors.New("window: missing")
	}
	if p.bound != nil {
		if w, ok, err := p.bound(s); ok || err != nil {
			return w, err
		}
	}
	if p.strict && s == "focused" {
		return compositor.Window{}, errors.New("a plan names windows by id")
	}
	if s == "focused" {
		for _, w := range p.windows {
			if w.Focused {
				return w, nil
			}
		}
		return compositor.Window{}, errors.New("no focused window")
	}
	for _, w := range p.windows {
		if w.ID == s {
			return w, nil
		}
	}
	if p.strict {
		// A plan's pinned reference: that window or none.
		return compositor.Window{}, fmt.Errorf("window %s is gone", shownText(s, 20))
	}
	ls := strings.ToLower(strings.TrimSuffix(s, ".desktop"))
	pick := func(match func(compositor.Window) bool) []compositor.Window {
		var out []compositor.Window
		for _, w := range p.windows {
			if match(w) {
				out = append(out, w)
			}
		}
		return out
	}
	// The window's app id, exactly (case aside).
	cands := pick(func(w compositor.Window) bool { return strings.ToLower(w.AppID) == ls })
	if len(cands) == 0 {
		// The desktop id of the window's application.
		if desk := p.deskID(); desk != nil {
			cands = pick(func(w compositor.Window) bool { return strings.ToLower(desk(w)) == ls })
		}
	}
	if len(cands) == 0 {
		cands = pick(func(w compositor.Window) bool {
			return strings.Contains(strings.ToLower(w.AppID), ls) || strings.Contains(strings.ToLower(w.Title), ls)
		})
	}
	switch {
	case len(cands) == 1:
		return cands[0], nil
	case len(cands) > 1 && (p.meta.Origin == "mcp" || p.meta.Origin == "ipc"):
		names := make([]string, 0, len(cands))
		for _, w := range cands {
			names = append(names, label(w))
		}
		return compositor.Window{}, fmt.Errorf("%d windows match %q: %s; give the window id", len(cands), s, strings.Join(names, ", "))
	case len(cands) > 1:
		for _, w := range cands {
			if w.Focused {
				return w, nil
			}
		}
		return cands[0], nil
	}
	return compositor.Window{}, fmt.Errorf("no window matches %q (give a window id from desktop_state, an app id or the desktop id the app was launched with)", s)
}

// deskID maps a window to the desktop id of its application (the dock's
// matcher), computed once per plan.
func (p *planner) deskID() func(compositor.Window) string {
	if p.desk == nil && p.c != nil {
		match := p.c.dockMatcher(dock.NewIndex(p.c.Apps()), p.windows)
		cache := map[string]string{}
		p.desk = func(w compositor.Window) string {
			id, ok := cache[w.ID]
			if !ok {
				id = match(w)
				cache[w.ID] = id
			}
			return id
		}
	}
	return p.desk
}

func (p *planner) workspace(ref any) (compositor.Workspace, error) {
	s := strings.TrimSpace(fmt.Sprint(ref))
	if id, ok := strings.CutPrefix(s, "#"); ok {
		// A plan's pinned workspace: by its stable id only (niri numbers
		// its workspaces by position, and the numbers change).
		for _, w := range p.spaces {
			if w.ID == id {
				return w, nil
			}
		}
		return compositor.Workspace{}, fmt.Errorf("workspace %s is gone", shownText(s, 20))
	}
	if w, ok := compositor.FindWorkspace(p.spaces, s); ok {
		return w, nil
	}
	// A new numbered workspace is fine on sway (created on demand).
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 100 {
		return compositor.Workspace{Index: n, Name: s}, nil
	}
	return compositor.Workspace{}, fmt.Errorf("no workspace %q", s)
}

func label(w compositor.Window) string {
	if w.Shown != "" {
		// Fixed earlier: a plan's step keeps the words approved.
		return w.Shown
	}
	if strings.HasPrefix(w.ID, "$") {
		// The window an earlier step of a plan opens (plan.go).
		return i18n.G("the new %s window of step %s", shownText(w.AppID, 60), strings.TrimPrefix(w.ID, "$"))
	}
	// The app id and the title are the app's words: cleaned and cut
	// (steptext.go), so a title cannot fake lines of a sheet.
	name := shownText(w.AppID, 60)
	if name == "" {
		name = "window"
	}
	t := shownText(w.Title, 40)
	if t != "" && t != name {
		return fmt.Sprintf("%s \"%s\" (id %s)", name, t, shownText(w.ID, 20))
	}
	return fmt.Sprintf("%s (id %s)", name, shownText(w.ID, 20))
}

func argInt(args map[string]any, k string) (int, bool) {
	switch v := args[k].(type) {
	case float64:
		return int(math.Round(v)), true
	case int:
		return v, true
	case string:
		n, err := strconv.Atoi(v)
		return n, err == nil
	}
	return 0, false
}

func argStr(args map[string]any, k string) string {
	if v, ok := args[k]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return ""
}

func argBool(args map[string]any, k string) (bool, bool) {
	switch v := args[k].(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(v) {
		case "true", "yes", "on":
			return true, true
		case "false", "no", "off":
			return false, true
		}
	}
	return false, false
}

func oneOf(v string, opts ...string) bool {
	for _, o := range opts {
		if v == o {
			return true
		}
	}
	return false
}

var windowStates = []string{"normal", "minimized", "maximized", "left", "right", "grid"}

var layouts = []string{"grid", "columns", "rows", "cascade", "center", "tile", "float"}
var surfaces = []string{"launcher", "commandbar", "quicksettings", "activity", "notifications", "settings"}

// pages are the settings pages settings.open can show: every page of
// shell/Settings.qml (a test keeps them in step), plus "panel" and
// "apps", older names kept for callers that still send them.
var pages = []string{"appearance", "tokens", "motion", "panel", "windows", "dock", "displays", "keyboard", "pointer", "network", "bluetooth", "datetime", "screenlock", "apps", "ai", "voice", "updates", "snapshots", "drivers", "about"}

// Actions is the closed set, in display order.
var Actions = []*ActionDef{
	{
		Name: "window.focus", Title: "Focus a window",
		Description: "Bring a window to the front and focus it (switches to its workspace).",
		Params:      []Param{{Name: "window", Type: "string", Required: true, Description: "window id from desktop_state, an app id, the desktop id the app was launched with, a title fragment, or \"focused\""}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			w, err := p.window(a["window"])
			if err != nil {
				return step{}, err
			}
			return step{Summary: i18n.G("Focus %s", label(w)), run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.Focus(ctx, w.ID)
			}}, nil
		},
	},
	{
		Name: "window.close", Title: "Close a window",
		Description: "Ask a window to close (the app may ask to save first).",
		Params:      []Param{{Name: "window", Type: "string", Required: true, Description: "window id, app id, the desktop id the app was launched with, title fragment or \"focused\""}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			w, err := p.window(a["window"])
			if err != nil {
				return step{}, err
			}
			return step{Summary: i18n.G("Close %s", label(w)), Destructive: true, run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.Close(ctx, w.ID)
			}}, nil
		},
	},
	{
		Name: "window.move", Title: "Move and resize a window",
		Description: "Float a window and place it at x, y with a size, in global logical pixels (see outputs in desktop_state).",
		Params: []Param{
			{Name: "window", Type: "string", Required: true, Description: "window id, app id, the desktop id the app was launched with, title fragment or \"focused\""},
			{Name: "x", Type: "integer", Required: true, Description: "left edge"},
			{Name: "y", Type: "integer", Required: true, Description: "top edge"},
			{Name: "width", Type: "integer", Description: "width (default: current)"},
			{Name: "height", Type: "integer", Description: "height (default: current)"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			w, err := p.window(a["window"])
			if err != nil {
				return step{}, err
			}
			x, okx := argInt(a, "x")
			y, oky := argInt(a, "y")
			if !okx || !oky {
				return step{}, errors.New("x and y are required integers")
			}
			wd, ok := argInt(a, "width")
			if !ok || wd <= 0 {
				wd = w.Rect.W
			}
			ht, ok := argInt(a, "height")
			if !ok || ht <= 0 {
				ht = w.Rect.H
			}
			if wd < 120 || ht < 80 || wd > 16384 || ht > 16384 {
				return step{}, fmt.Errorf("size %dx%d is out of range", wd, ht)
			}
			r := compositor.Rect{X: x, Y: y, W: wd, H: ht}
			return step{Summary: fmt.Sprintf("Move %s to %d,%d size %dx%d", label(w), x, y, wd, ht), run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.MoveResize(ctx, w.ID, r)
			}}, nil
		},
	},
	{
		Name: "window.set_floating", Title: "Float or tile a window",
		Description: "Make a window floating (free placement) or tiled.",
		Params: []Param{
			{Name: "window", Type: "string", Required: true, Description: "window id, app id, the desktop id the app was launched with, title fragment or \"focused\""},
			{Name: "floating", Type: "boolean", Required: true, Description: "true to float, false to tile"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			w, err := p.window(a["window"])
			if err != nil {
				return step{}, err
			}
			on, ok := argBool(a, "floating")
			if !ok {
				return step{}, errors.New("floating must be true or false")
			}
			sum := i18n.G("Tile %s", label(w))
			if on {
				sum = i18n.G("Float %s", label(w))
			}
			return step{Summary: sum, run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.SetFloating(ctx, w.ID, on)
			}}, nil
		},
	},
	{
		Name: "window.set_state", Title: "Minimize, maximize, snap or restore a window",
		Description: "Minimize a window (hidden; the panel's window list brings it back), maximize it to the usable area, snap it to the left or right half, place it on cells of its display's window grid (grid, with cells), or restore it (normal: back from minimized, or to its size before maximize, snap or grid).",
		Params: []Param{
			{Name: "window", Type: "string", Required: true, Description: "window id, app id, the desktop id the app was launched with, title fragment or \"focused\""},
			{Name: "state", Type: "string", Required: true, Enum: windowStates, Description: "normal, minimized, maximized, left, right or grid"},
			{Name: "cells", Type: "string", Description: "grid only: \"column,row\" or \"column,row,width,height\" in cells of the display's grid (3x3 unless Settings say otherwise), from the top left cell 0,0"},
		},
		plan: planSetState,
	},
	{
		Name: "window.to_workspace", Title: "Send a window to a workspace",
		Description: "Move a window to another workspace without following it.",
		Params: []Param{
			{Name: "window", Type: "string", Required: true, Description: "window id, app id, the desktop id the app was launched with, title fragment or \"focused\""},
			{Name: "workspace", Type: "string", Required: true, Description: "workspace number, id or name"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			w, err := p.window(a["window"])
			if err != nil {
				return step{}, err
			}
			ws, err := p.workspace(a["workspace"])
			if err != nil {
				return step{}, err
			}
			return step{Summary: i18n.G("Send %s to workspace %s", label(w), ws.Name), run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.MoveToWorkspace(ctx, w.ID, ws)
			}}, nil
		},
	},
	{
		Name: "windows.arrange", Title: "Arrange windows",
		Description: "Arrange the windows of a workspace: grid, columns, rows, cascade, center (floating placements), tile (hand them to the compositor's tiling) or float (all floating, cascaded).",
		Params: []Param{
			{Name: "layout", Type: "string", Required: true, Enum: layouts, Description: "layout"},
			{Name: "workspace", Type: "string", Description: "workspace (default: the focused one)"},
			{Name: "windows", Type: "array", Description: "window ids to arrange, all on that workspace (default: every window of the workspace)"},
		},
		plan: planArrange,
	},
	{
		Name: "workspace.switch", Title: "Switch workspace",
		Description: "Show a workspace.",
		Params:      []Param{{Name: "workspace", Type: "string", Required: true, Description: "workspace number, id or name"}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			ws, err := p.workspace(a["workspace"])
			if err != nil {
				return step{}, err
			}
			return step{Summary: i18n.G("Switch to workspace %s", ws.Name), run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.SwitchWorkspace(ctx, ws)
			}}, nil
		},
	},
	{
		Name: "app.launch", Title: "Launch an application",
		Description: "Start an installed application by desktop id or name (see apps_list). Only installed desktop entries can be started; there is no free-form command. Its window opens on the workspace the person is on (the focused one when you ask), or on the workspace you name; the result gives the window's id when it appeared in time.",
		Params: []Param{
			{Name: "app", Type: "string", Required: true, Description: "desktop id (org.gnome.TextEditor) or name (Text Editor)"},
			{Name: "workspace", Type: "string", Description: "workspace number, id or name for its window (default: the focused one when you ask)"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			app, ws, err := p.launchTarget(a)
			if err != nil {
				return step{}, err
			}
			argv, err := app.Argv()
			if err != nil {
				return step{}, err
			}
			wsName := ""
			if argStr(a, "workspace") != "" {
				wsName = ws.Name
			}
			sum := launchWords(app, wsName)
			wait, keep := p.launchWait, p.keepFocus
			return step{Summary: sum, run: func(ctx context.Context) (any, error) {
				if wait <= 0 {
					// The person's own launch (the launcher, the command
					// bar): it opens where they are.
					err := p.c.Launch(ctx, app.ID, argv)
					if err == nil {
						// The launcher's "frequently used" (dock.go).
						p.c.dockNoteLaunch(app.ID)
					}
					return map[string]any{"app": app.ID}, err
				}
				// An agent's: wait for the window, keep it where the person
				// is (or where the agent said), give its id back.
				return p.c.launchPlaced(ctx, app, argv, ws, wait, keep)
			}}, nil
		},
	},
	{
		Name: "theme.set_tokens", Title: "Change theme tokens",
		Description: "Set one or more design tokens (see theme_get for keys, ranges and current values). Color tokens apply to the current mode unless mode is given.",
		Params: []Param{
			{Name: "tokens", Type: "object", Required: true, Description: "map of token key to value, e.g. {\"radius.md\": 14, \"color.accent\": \"#2f7d6d\"}"},
			{Name: "mode", Type: "string", Enum: []string{"current", "light", "dark"}, Description: "which mode color tokens apply to (default current)"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			tok, ok := a["tokens"].(map[string]any)
			if !ok || len(tok) == 0 {
				return step{}, errors.New("tokens must be a non-empty object")
			}
			mode := argStr(a, "mode")
			if mode == "" || mode == "current" {
				mode = p.settings.Mode
			}
			if !oneOf(mode, "light", "dark") {
				return step{}, errors.New("mode must be current, light or dark")
			}
			keys := make([]string, 0, len(tok))
			for k := range tok {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				spec, ok := theme.Lookup(k)
				if !ok {
					return step{}, fmt.Errorf("unknown token %q", k)
				}
				v, err := theme.Normalize(k, tok[k])
				if err != nil {
					return step{}, err
				}
				p.setToken(spec, mode, v)
			}
			return step{Summary: i18n.G("Set %s", strings.Join(keys, ", "))}, nil
		},
	},
	{
		Name: "theme.switch", Title: "Switch theme or mode",
		Description: "Switch to another theme and/or between light and dark mode. A new theme starts from its own values (the person's token overrides are dropped unless keep_overrides is true); a mode switch keeps them.",
		Params: []Param{
			{Name: "theme", Type: "string", Description: "theme id (see theme_get)"},
			{Name: "mode", Type: "string", Enum: []string{"light", "dark", "toggle"}, Description: "mode"},
			{Name: "keep_overrides", Type: "boolean", Description: "keep the person's token overrides when switching theme"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			id, mode := argStr(a, "theme"), argStr(a, "mode")
			if id == "" && mode == "" {
				return step{}, errors.New("give a theme, a mode or both")
			}
			var parts []string
			if id != "" {
				if _, ok := p.c.Themes.Theme(id); !ok {
					return step{}, fmt.Errorf("unknown theme %q", id)
				}
				if id != p.settings.Theme {
					if keep, _ := argBool(a, "keep_overrides"); !keep {
						p.settings.Overrides, p.settings.Light, p.settings.Dark = nil, nil, nil
					}
				}
				p.settings.Theme = id
				parts = append(parts, i18n.G("theme %s", id))
			}
			switch mode {
			case "":
			case "toggle":
				if p.settings.Mode == "dark" {
					p.settings.Mode = "light"
				} else {
					p.settings.Mode = "dark"
				}
				parts = append(parts, modeName(p.settings.Mode))
			case "light", "dark":
				p.settings.Mode = mode
				parts = append(parts, modeName(mode))
			default:
				return step{}, errors.New("mode must be light, dark or toggle")
			}
			p.touched = true
			return step{Summary: i18n.G("Switch to %s", strings.Join(parts, ", "))}, nil
		},
	},
	{
		Name: "theme.reset", Title: "Reset tokens",
		Description: "Drop the user's overrides (all, or the listed token keys) so the theme's values apply again.",
		Params:      []Param{{Name: "tokens", Type: "array", Description: "token keys to reset (default: all)"}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			list, _ := a["tokens"].([]any)
			if len(list) == 0 {
				p.settings.Overrides, p.settings.Light, p.settings.Dark = nil, nil, nil
				p.touched = true
				return step{Summary: i18n.G("Reset every token to the theme's values")}, nil
			}
			var keys []string
			for _, x := range list {
				k := fmt.Sprint(x)
				if _, ok := theme.Lookup(k); !ok {
					return step{}, fmt.Errorf("unknown token %q", k)
				}
				delete(p.settings.Overrides, k)
				delete(p.settings.Light, k)
				delete(p.settings.Dark, k)
				keys = append(keys, k)
			}
			p.touched = true
			return step{Summary: i18n.G("Reset %s", strings.Join(keys, ", "))}, nil
		},
	},
	{
		Name: "motion.set", Title: "Set motion",
		Description: "Animations: auto (off on weak hardware), full, or reduced (no animations).",
		Params:      []Param{{Name: "motion", Type: "string", Required: true, Enum: []string{"auto", "full", "reduced"}, Description: "motion preference"}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			m := argStr(a, "motion")
			if !oneOf(m, "auto", "full", "reduced") {
				return step{}, errors.New("motion must be auto, full or reduced")
			}
			p.settings.Motion = m
			p.touched = true
			return step{Summary: motionSummary(m)}, nil
		},
	},
	{
		Name: "notification.show", Title: "Show a notification",
		Description: "Show a desktop notification from the assistant.",
		Params: []Param{
			{Name: "summary", Type: "string", Required: true, Description: "one line"},
			{Name: "body", Type: "string", Description: "details"},
			{Name: "urgency", Type: "string", Enum: []string{"low", "normal", "critical"}, Description: "urgency (default normal)"},
		},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			sum, body, urg := argStr(a, "summary"), argStr(a, "body"), argStr(a, "urgency")
			if !p.plan {
				// A single request's texts as pasted: carriage returns and
				// tabs become line breaks and spaces (a plan takes its texts
				// as they are, and refuses these).
				sum, body = strings.TrimSpace(plainText(sum, true)), plainText(body, false)
			}
			if sum == "" || len(sum) > 200 || len(body) > 2000 {
				return step{}, errors.New("summary is required (at most 200 characters), body at most 2000")
			}
			// The agent's words go on the sheet quoted, apart from the
			// shell's (steptext.go): one line, nothing that fakes a step.
			if why := quoteRefused("summary", sum, 200); why != "" {
				return step{}, errors.New(why)
			}
			bodyCheck := strings.ReplaceAll(body, "\n", " ")
			if p.plan {
				bodyCheck = body // a plan's texts hold no line breaks at all
			}
			if why := quoteRefused("body", bodyCheck, 2000); why != "" {
				return step{}, errors.New(why)
			}
			if urg == "" {
				urg = "normal"
			}
			if !oneOf(urg, "low", "normal", "critical") {
				return step{}, errors.New("urgency must be low, normal or critical")
			}
			if p.plan && urg == "critical" {
				return step{}, errors.New("a plan cannot show a critical notification (ask for it on its own)")
			}
			return step{Summary: i18n.G("Show a notification"), Quote: sum, Detail: detailOf(body), run: func(ctx context.Context) (any, error) {
				p.c.Broadcast("notify", map[string]any{"summary": sum, "body": body, "urgency": urg, "app": "Basalt assistant"})
				return nil, nil
			}}, nil
		},
	},
	{
		Name: "settings.open", Title: "Open a settings page",
		Description: "Open the shell's settings on a page.",
		Params:      []Param{{Name: "page", Type: "string", Enum: pages, Description: "page (default appearance)"}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			pg := argStr(a, "page")
			if pg == "" {
				pg = "appearance"
			}
			if !oneOf(pg, pages...) {
				return step{}, fmt.Errorf("unknown page %q", pg)
			}
			return step{Summary: i18n.G("Open settings: %s", pg), run: func(ctx context.Context) (any, error) {
				// Settings is its own program (settingsapp.go).
				return nil, p.c.OpenSettings(ctx, pg)
			}}, nil
		},
	},
	{
		Name: "shell.open", Title: "Open a shell surface",
		Description: "Open the launcher, command bar, quick settings, activity feed or notification center.",
		Params:      []Param{{Name: "surface", Type: "string", Required: true, Enum: surfaces, Description: "surface"}},
		plan: func(ctx context.Context, p *planner, a map[string]any) (step, error) {
			s := argStr(a, "surface")
			if !oneOf(s, surfaces...) {
				return step{}, fmt.Errorf("unknown surface %q", s)
			}
			return step{Summary: i18n.G("Open %s", s), run: func(ctx context.Context) (any, error) {
				p.c.Broadcast("ui", map[string]any{"open": s})
				return nil, nil
			}}, nil
		},
	},
}

// ActionByName finds a definition.
func ActionByName(name string) (*ActionDef, bool) {
	for _, a := range Actions {
		if a.Name == name {
			return a, true
		}
	}
	return nil, false
}

// setToken writes a token into the working settings as an override.
func (p *planner) setToken(spec theme.Spec, mode string, v any) {
	put := func(m *map[string]any) {
		if *m == nil {
			*m = map[string]any{}
		}
		(*m)[spec.Key] = v
	}
	if spec.PerMode {
		if mode == "light" {
			put(&p.settings.Light)
		} else {
			put(&p.settings.Dark)
		}
	} else {
		put(&p.settings.Overrides)
	}
	p.touched = true
}

// usable returns the area of an output minus the panel's exclusive zone
// (theme.PanelZone). Gaps separate windows from each other, not from the
// screen edges, so the area is not inset by them.
func (p *planner) usable(o compositor.Output, t theme.Tokens) compositor.Rect {
	r := o.Rect
	ph := theme.PanelZone(t)
	if t.Str("panel.position") != "bottom" {
		r.Y += ph
	}
	r.H -= ph
	return r
}

func planArrange(ctx context.Context, p *planner, a map[string]any) (step, error) {
	layout := argStr(a, "layout")
	if !oneOf(layout, layouts...) {
		return step{}, fmt.Errorf("layout must be one of %s", strings.Join(layouts, ", "))
	}
	var ws compositor.Workspace
	if ref := argStr(a, "workspace"); ref != "" {
		w, err := p.workspace(ref)
		if err != nil {
			return step{}, err
		}
		ws = w
	} else {
		for _, w := range p.spaces {
			if w.Focused {
				ws = w
			}
		}
	}
	var wins []compositor.Window
	if list, ok := a["windows"].([]any); ok && len(list) > 0 {
		// The windows named (a plan pins them): each one, on that
		// workspace, in the order given.
		seen := map[string]bool{}
		for _, ref := range list {
			w, err := p.window(ref)
			if err != nil {
				return step{}, err
			}
			if w.Workspace != ws.ID {
				return step{}, fmt.Errorf("%s is not on workspace %s", label(w), ws.Name)
			}
			if !seen[w.ID] {
				seen[w.ID] = true
				wins = append(wins, w)
			}
		}
	} else {
		for _, w := range p.windows {
			// Dialogs stay over the window they belong to.
			if w.Workspace == ws.ID && w.Parent == "" {
				wins = append(wins, w)
			}
		}
		sort.Slice(wins, func(i, j int) bool { return wins[i].ID < wins[j].ID })
	}
	if len(wins) == 0 {
		return step{}, fmt.Errorf("workspace %s has no windows", ws.Name)
	}
	var out compositor.Output
	for _, o := range p.outputs {
		if o.Name == ws.Output || (ws.Output == "" && o.Focused) {
			out = o
		}
	}
	if out.Rect.W == 0 && len(p.outputs) > 0 {
		out = p.outputs[0]
	}
	tok, err := p.c.Themes.Resolve(p.settings, p.c.HW.Weak)
	if err != nil {
		return step{}, err
	}
	area := p.usable(out, tok)
	gap := int(tok.Num("window.gaps"))
	if gap < 4 {
		gap = 4
	}
	n := len(wins)
	rects := make([]compositor.Rect, n)
	switch layout {
	case "tile", "float":
	case "grid", "columns", "rows":
		cols, rows := 1, 1
		switch layout {
		case "grid":
			cols = int(math.Ceil(math.Sqrt(float64(n))))
			rows = int(math.Ceil(float64(n) / float64(cols)))
		case "columns":
			cols = n
		case "rows":
			rows = n
		}
		cw := (area.W - gap*(cols-1)) / cols
		rh := (area.H - gap*(rows-1)) / rows
		for i := range wins {
			c, r := i%cols, i/cols
			rects[i] = compositor.Rect{X: area.X + c*(cw+gap), Y: area.Y + r*(rh+gap), W: cw, H: rh}
		}
	case "cascade":
		w, h := area.W*3/5, area.H*3/4
		for i := range wins {
			off := 40 * i
			rects[i] = compositor.Rect{X: area.X + off, Y: area.Y + off, W: w, H: h}
		}
	case "center":
		w, h := area.W*3/5, area.H*4/5
		for i := range wins {
			rects[i] = compositor.Rect{X: area.X + (area.W-w)/2, Y: area.Y + (area.H-h)/2, W: w, H: h}
		}
	}
	// The windows it moves, by app, so the sheet says which.
	var names []string
	for i, w := range wins {
		if i == 3 {
			break
		}
		names = append(names, shownText(w.AppID, 30))
	}
	which := strings.Join(names, ", ")
	if n > 3 {
		which += " " + i18n.G("and %d more", n-3)
	}
	summary := i18n.G("Arrange %d windows of workspace %s (%s): %s", n, shownText(ws.Name, 30), which, layout)
	return step{Summary: summary, run: func(ctx context.Context) (any, error) {
		for i, w := range wins {
			var err error
			switch layout {
			case "tile":
				err = p.c.Comp.SetFloating(ctx, w.ID, false)
			case "float":
				err = p.c.Comp.MoveResize(ctx, w.ID, compositor.Rect{X: area.X + 40*i, Y: area.Y + 40*i, W: area.W * 3 / 5, H: area.H * 3 / 4})
			default:
				err = p.c.Comp.MoveResize(ctx, w.ID, rects[i])
			}
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"windows": n}, nil
	}}, nil
}

// planSetState plans window.set_state. Minimizing needs a compositor that
// can hide windows (sway: the scratchpad); maximize and snap are floating
// placements on the usable area of the window's output, remembered so
// that "normal" puts the window back.
func planSetState(ctx context.Context, p *planner, a map[string]any) (step, error) {
	w, err := p.window(a["window"])
	if err != nil {
		return step{}, err
	}
	// A plan's placement, and one an application asks for its own window,
	// leave the keyboard where it is.
	plan := p.plan || p.meta.own
	state := argStr(a, "state")
	if !oneOf(state, windowStates...) {
		return step{}, fmt.Errorf("state must be one of %s", strings.Join(windowStates, ", "))
	}
	min, canMin := p.c.Comp.(compositor.Minimizer)
	canMin = canMin && p.c.Comp.Caps().Minimize
	switch state {
	case "minimized":
		if !canMin {
			return step{}, fmt.Errorf("%s cannot minimize windows", p.c.Comp.Name())
		}
		if w.State == "minimized" {
			return step{}, fmt.Errorf("%s is already minimized", label(w))
		}
		return step{Summary: i18n.G("Minimize %s", label(w)), run: func(ctx context.Context) (any, error) {
			return nil, min.Minimize(ctx, w.ID)
		}}, nil
	case "normal":
		if w.State == "minimized" {
			if !canMin {
				return step{}, fmt.Errorf("%s cannot restore minimized windows", p.c.Comp.Name())
			}
			return step{Summary: i18n.G("Restore %s", label(w)), run: func(ctx context.Context) (any, error) {
				return nil, min.Unminimize(ctx, w.ID)
			}}, nil
		}
		p.c.mu.Lock()
		pl, ok := p.c.placed[w.ID]
		p.c.mu.Unlock()
		if !ok {
			return step{Summary: i18n.G("Focus %s (already in its normal state)", label(w)), run: func(ctx context.Context) (any, error) {
				return nil, p.c.Comp.Focus(ctx, w.ID)
			}}, nil
		}
		return step{Summary: i18n.G("Restore the size of %s", label(w)), run: func(ctx context.Context) (any, error) {
			p.c.mu.Lock()
			delete(p.c.placed, w.ID)
			p.c.mu.Unlock()
			// The title bar and frame come back before the window takes
			// its old size, so the old frame fits exactly.
			if f, ok := p.c.Comp.(compositor.Framer); ok && pl.Unframed {
				if err := f.SetFrame(ctx, w.ID, true); err != nil {
					return nil, err
				}
			}
			if err := p.c.place(ctx, w.ID, pl.Before, pl.State == "maximized", false); err != nil {
				return nil, err
			}
			if plan {
				return nil, nil // a plan's placement leaves the keyboard where it is
			}
			return nil, p.c.Comp.Focus(ctx, w.ID)
		}}, nil
	}
	// maximized, left, right, grid: a floating placement on the usable
	// area.
	if !p.c.Comp.Caps().MoveResize {
		return step{}, fmt.Errorf("%s cannot place windows", p.c.Comp.Name())
	}
	// A dialog keeps the size its application gave it, unless the
	// application itself asks (the maximize button of its title bar).
	if w.Parent != "" && !p.meta.own {
		return step{}, fmt.Errorf("%s is a dialog: it keeps its size", label(w))
	}
	area, err := p.windowArea(w)
	if err != nil {
		return step{}, err
	}
	gap := 0
	if tok, err := p.c.Themes.Resolve(p.settings, p.c.HW.Weak); err == nil {
		gap = int(tok.Num("window.gaps"))
	}
	r := area
	var cells wingrid.Span
	switch state {
	case "left":
		r.W = (area.W - gap) / 2
	case "right":
		r.W = (area.W - gap) / 2
		r.X = area.X + area.W - r.W
	case "grid":
		g, err := p.gridOf(area)
		if err != nil {
			return step{}, err
		}
		if cells, err = wingrid.Parse(argStr(a, "cells"), g.Cols, g.Rows); err != nil {
			return step{}, err
		}
		r = g.place(cells)
	}
	// A maximized window with the compositor's title bar loses the bar and
	// the frame while maximized: the panel entry carries its title and
	// close. Windows that draw their own header keep it (their header is
	// the app's content), and so do snapped halves.
	framer, canFrame := p.c.Comp.(compositor.Framer)
	unframe := canFrame && state == "maximized" && w.Decoration == "server"
	sum := i18n.G("Maximize %s", label(w))
	switch state {
	case "left":
		sum = i18n.G("Snap to the left half: %s", label(w))
	case "right":
		sum = i18n.G("Snap to the right half: %s", label(w))
	case "grid":
		// Where on the grid, counted from 1 as the person reads it.
		if cells.Cols == 1 && cells.Rows == 1 {
			sum = i18n.G("Place %s on the window grid at column %d, row %d", label(w), cells.Col+1, cells.Row+1)
		} else {
			sum = i18n.G("Place %s on the window grid at column %d, row %d, %d by %d cells", label(w), cells.Col+1, cells.Row+1, cells.Cols, cells.Rows)
		}
	}
	return step{Summary: sum, run: func(ctx context.Context) (any, error) {
		p.c.mu.Lock()
		before := w.Rect
		old, had := p.c.placed[w.ID]
		if had {
			before = old.Before // keep the size from before the first placement
		}
		unframed := unframe || (had && old.Unframed && state == "maximized")
		p.c.placed[w.ID] = placement{State: state, Before: before, At: r, Since: time.Now(), Unframed: unframed, Cells: cells}
		p.c.mu.Unlock()
		if w.State == "minimized" {
			if canMin {
				if err := min.Unminimize(ctx, w.ID); err != nil {
					return nil, err
				}
			}
		}
		// The frame changes first, so the placement covers the window
		// as it will be drawn (with or without its title bar).
		if canFrame && had && old.Unframed && !unframed {
			if err := framer.SetFrame(ctx, w.ID, true); err != nil {
				return nil, err
			}
		}
		if unframe {
			if err := framer.SetFrame(ctx, w.ID, false); err != nil {
				return nil, err
			}
		}
		if err := p.c.place(ctx, w.ID, r, had && old.State == "maximized", state == "maximized"); err != nil {
			return nil, err
		}
		if plan {
			// A plan's placement leaves the keyboard where it is (the
			// person may be typing elsewhere while it runs).
			return nil, nil
		}
		return nil, p.c.Comp.Focus(ctx, w.ID)
	}}, nil
}

// windowArea is the usable area (output minus panels) where a window is:
// its workspace's area when the compositor reports one, else its output
// minus the panel and the dock when it is always shown there. It is not inset by the gaps: a maximized window
// reaches the screen edges and the panel, and snapped halves keep the
// gap only between them.
func (p *planner) windowArea(w compositor.Window) (compositor.Rect, error) {
	tok, err := p.c.Themes.Resolve(p.settings, p.c.HW.Weak)
	if err != nil {
		return compositor.Rect{}, err
	}
	var ws compositor.Workspace
	for _, s := range p.spaces {
		if s.ID == w.Workspace || (w.Workspace == "" && s.Focused) {
			ws = s
		}
	}
	if ws.Rect.W > 0 && ws.Rect.H > 0 {
		// sway reports the workspace inset by its gaps (none with smart
		// gaps around a lone tiled window): grow it back by the gap and
		// keep it inside the output minus the panel, so the placement
		// reaches the screen edges either way. Other exclusive zones
		// (another dock) stay out.
		gap := int(tok.Num("window.gaps"))
		r := compositor.Rect{X: ws.Rect.X - gap, Y: ws.Rect.Y - gap, W: ws.Rect.W + 2*gap, H: ws.Rect.H + 2*gap}
		for _, o := range p.outputs {
			if o.Name == ws.Output {
				r = intersect(r, p.usable(o, tok))
			}
		}
		return r, nil
	}
	cx, cy := w.Rect.X+w.Rect.W/2, w.Rect.Y+w.Rect.H/2
	var out compositor.Output
	for _, o := range p.outputs {
		if cx >= o.Rect.X && cx < o.Rect.X+o.Rect.W && cy >= o.Rect.Y && cy < o.Rect.Y+o.Rect.H {
			out = o
		}
	}
	if out.Rect.W == 0 {
		for _, o := range p.outputs {
			if o.Focused || out.Rect.W == 0 {
				out = o
			}
		}
	}
	if out.Rect.W == 0 {
		return compositor.Rect{}, errors.New("no output to place the window on")
	}
	return p.workArea(out, tok), nil
}

// intersect is the overlap of two rectangles (empty when they do not
// overlap).
func intersect(a, b compositor.Rect) compositor.Rect {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return compositor.Rect{}
	}
	return compositor.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// Step summaries are shown to the person in the session's language (the
// command bar's proposal, the activity feed); agents get them the same
// way, as the other translated summaries (skills, files, voice).

// modeName names a color mode in a step ("light mode", "dark mode").
func modeName(m string) string {
	if m == "light" {
		return i18n.G("light mode")
	}
	return i18n.G("dark mode")
}

// motionSummary is the step of motion.set.
func motionSummary(m string) string {
	switch m {
	case "reduced":
		return i18n.G("Motion: reduced")
	case "full":
		return i18n.G("Motion: full")
	}
	return i18n.G("Motion: auto")
}
