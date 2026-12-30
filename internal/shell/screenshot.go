package shell

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/agentio"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/host"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/shortcuts"
	"github.com/basalt-os/basalt-shell/internal/shot"
)

// The person's screenshot tool (docs/design.md, Screenshots): Print
// freezes every display (the daemon captures each one at its native
// resolution into its private runtime directory), the shell UI shows the
// frozen frames, the person selects and draws, and the daemon composes
// the image and copies it or saves it. It is the person's tool only:
// every operation needs the shell UI's role, none is refused more
// quietly than a confirmation, and nothing here is reachable from MCP or
// an agent's IPC connection. Agents keep their own, separate path
// (screen.capture, confirmed per screenshot).
//
// The frames stay in $XDG_RUNTIME_DIR/basalt-shell/shot/ID (the daemon's
// directory: agent domains may only reach its socket), are read by the
// shell UI to draw them, and are removed when the screenshot is finished
// or cancelled, after FrameTTL at the latest, and when the daemon starts.

// FrameTTL is how long a frozen screen may wait for the person.
const FrameTTL = 15 * time.Minute

// shotState is the screenshot part of the core.
type shotState struct {
	mu    sync.Mutex
	frame *shot.Frame
	timer *time.Timer
	// Grab and Copy replace grim and wl-copy (tests); Folder replaces
	// ~/Pictures/Screenshots and Now the clock.
	Grab   shot.Grab
	Copy   shot.Copy
	Folder string
	Now    func() time.Time

	scLoaded   bool
	sc         shortcuts.Settings
	scProblems []string
	scApplyErr string
}

// ShotDir is where frozen frames are kept: next to the daemon's socket.
func ShotDir() string { return filepath.Join(filepath.Dir(DefaultSocket()), "shot") }

// shotDir is ShotDir, or the test's directory.
func (c *Core) shotDir() string {
	if c.ShotDirOverride != "" {
		return c.ShotDirOverride
	}
	return ShotDir()
}

func (c *Core) shotFolder() string {
	if c.shot.Folder != "" {
		return c.shot.Folder
	}
	home, _ := os.UserHomeDir()
	return shot.DefaultFolder(home)
}

func (c *Core) shotNow() time.Time {
	if c.shot.Now != nil {
		return c.shot.Now()
	}
	return time.Now()
}

// CleanShots removes frames left by a daemon that stopped with a
// screenshot open.
func (c *Core) CleanShots() { _ = os.RemoveAll(c.shotDir()) }

// shotRefused says why the screenshot tool may not freeze the screen now,
// or "".
func (c *Core) shotRefused() string {
	if c.Locked() {
		return i18n.G("The screen is locked.")
	}
	if c.recentInput() {
		// An agent's control session pressed a key: Print from a virtual
		// keyboard does not open the person's tool.
		return i18n.G("An agent just used the keyboard; press the key again.")
	}
	// The shell UI does not open the tool over its dialogs; the daemon
	// keeps the rule too. A network password or code NetworkManager is
	// waiting for (the secret agent) is known here even before the UI
	// shows its dialog.
	if len(c.NetworkPrompts()) > 0 {
		return i18n.G("Close the password dialog first: the screenshot tool does not open over it.")
	}
	c.mu.Lock()
	modal := c.uiModal
	c.mu.Unlock()
	if modal {
		return i18n.G("Answer the open dialog first, then take the screenshot.")
	}
	return ""
}

// shotOutput is a frozen display as the UI gets it.
type shotOutput struct {
	shot.Output
	URL string `json:"url"`
}

// ShotBegin freezes the displays for the screenshot tool (the shell UI
// only). mode is region, display or window: the UI preselects the whole
// focused display or the focused window for the last two.
func (c *Core) ShotBegin(ctx context.Context, mode string) (map[string]any, error) {
	switch mode {
	case "region", "display", "window":
	default:
		return nil, fmt.Errorf("unknown screenshot mode %q", mode)
	}
	if why := c.shotRefused(); why != "" {
		_, _ = c.Audit.Append(actScreenshot, "refuse", "ui", "screenshot refused: "+why, nil)
		return nil, errors.New(why)
	}
	outs, err := c.Comp.Outputs(ctx)
	if err != nil {
		return nil, err
	}
	grab := c.shot.Grab
	if grab == nil {
		grab = shot.GrimGrab(c.Tools.Grim)
	}
	f, err := shot.Capture(ctx, c.shotDir(), outs, grab)
	if err != nil {
		return nil, fmt.Errorf("%s %v", i18n.G("The screen could not be captured:"), err)
	}
	c.shot.mu.Lock()
	old := c.shot.frame
	c.shot.frame = f
	if c.shot.timer != nil {
		c.shot.timer.Stop()
	}
	id := f.ID
	c.shot.timer = time.AfterFunc(FrameTTL, func() { c.shotDrop(id) })
	c.shot.mu.Unlock()
	old.Remove()

	var focusedOut string
	for _, o := range outs {
		if o.Focused {
			focusedOut = o.Name
		}
	}
	var win *compositor.Rect
	if ws, err := c.Comp.Windows(ctx); err == nil {
		for _, w := range ws {
			if w.Focused && w.State != "minimized" && w.Rect.W > 0 && w.Rect.H > 0 {
				r := w.Rect
				win = &r
			}
		}
	}
	list := make([]shotOutput, len(f.Outputs))
	for i, o := range f.Outputs {
		list[i] = shotOutput{Output: o, URL: "file://" + o.Path}
	}
	return map[string]any{"id": f.ID, "mode": mode, "outputs": list, "focused_output": focusedOut,
		"focused_window": win, "folder": c.shotFolder()}, nil
}

// shotDrop removes the frame id when it is still the open one.
func (c *Core) shotDrop(id string) {
	c.shot.mu.Lock()
	f := c.shot.frame
	if f == nil || (id != "" && f.ID != id) {
		c.shot.mu.Unlock()
		return
	}
	c.shot.frame = nil
	if c.shot.timer != nil {
		c.shot.timer.Stop()
		c.shot.timer = nil
	}
	c.shot.mu.Unlock()
	f.Remove()
}

// openFrame is the open frame when it is id.
func (c *Core) openFrame(id string) (*shot.Frame, error) {
	c.shot.mu.Lock()
	defer c.shot.mu.Unlock()
	if c.shot.frame == nil || c.shot.frame.ID != id {
		return nil, errors.New(i18n.G("This screenshot is no longer open."))
	}
	return c.shot.frame, nil
}

// ShotPlan is the size and grid of the image a selection gives, so the
// UI draws the drawings layer pixel for pixel on it.
func (c *Core) ShotPlan(id string, sel shot.RectF) (shot.Plan, error) {
	f, err := c.openFrame(id)
	if err != nil {
		return shot.Plan{}, err
	}
	return shot.PlanFor(f.Outputs, sel)
}

// ShotFinish is the person's Copy, Save or both.
type ShotFinish struct {
	ID        string      `json:"id"`
	Selection shot.RectF  `json:"selection"`
	Hides     []shot.Hide `json:"hides"`
	Layer     string      `json:"layer"` // base64 PNG of the drawings, the plan's size or a little larger
	Copy      bool        `json:"copy"`
	Save      bool        `json:"save"`
	Kind      string      `json:"kind"` // region, display, window (for the activity log)
}

// ShotDone finishes the open screenshot: compose, hide, draw, then copy
// and save; the frame is removed whatever happens.
func (c *Core) ShotDone(ctx context.Context, r ShotFinish) (map[string]any, error) {
	if !r.Copy && !r.Save {
		return nil, errors.New("copy, save or both")
	}
	f, err := c.openFrame(r.ID)
	if err != nil {
		return nil, err
	}
	defer c.shotDrop(r.ID)
	p, err := shot.PlanFor(f.Outputs, r.Selection)
	if err != nil {
		return nil, err
	}
	layerSize := ""
	frames, err := f.Images(r.Selection)
	if err != nil {
		return nil, err
	}
	img := shot.Compose(f.Outputs, frames, p)
	if err := shot.ApplyHides(img, p, r.Hides); err != nil {
		return nil, err
	}
	if r.Layer != "" {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(r.Layer, "data:image/png;base64,"))
		if err != nil {
			return nil, errors.New("the drawings layer is not base64")
		}
		layer, err := shot.DecodeLayer(raw)
		if err != nil {
			return nil, err
		}
		layerSize = fmt.Sprintf("%dx%d", layer.Bounds().Dx(), layer.Bounds().Dy())
		shot.Over(img, layer)
	}
	data, err := shot.EncodePNG(img)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"width": p.Width, "height": p.Height, "bytes": len(data)}
	// The drawings layer's size says whether the UI drew it on the
	// image's own pixel grid (the plan's size, or a pixel more).
	logData := map[string]any{"width": p.Width, "height": p.Height, "hidden": len(r.Hides), "kind": r.Kind, "layer": layerSize}
	var errs []string
	if r.Save {
		path, err := shot.Save(c.shotFolder(), c.shotNow(), data)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s %v", i18n.G("The file could not be saved:"), err))
		} else {
			out["path"], out["folder"] = path, filepath.Dir(path)
			logData["path"] = path
		}
	}
	if r.Copy {
		cp := c.shot.Copy
		if cp == nil {
			wl, _ := host.LookPath("wl-copy")
			cp = shot.WlCopy(wl)
		}
		if err := cp(ctx, data); err != nil {
			errs = append(errs, fmt.Sprintf("%s %v", i18n.G("The screenshot could not be copied:"), err))
		} else {
			out["copied"] = true
			logData["copied"] = true
		}
	}
	what := "screenshot"
	switch {
	case out["path"] != nil && out["copied"] == true:
		what = "screenshot copied and saved"
	case out["path"] != nil:
		what = "screenshot saved"
	case out["copied"] == true:
		what = "screenshot copied"
	}
	if len(errs) > 0 {
		logData["error"] = strings.Join(errs, "; ")
		_, _ = c.Audit.Append(actScreenshot, "fail", "ui", what, logData)
		if out["path"] == nil && out["copied"] == nil {
			return nil, errors.New(strings.Join(errs, " "))
		}
		out["error"] = strings.Join(errs, " ")
		return out, nil
	}
	_, _ = c.Audit.Append(actScreenshot, "apply", "ui", what, logData)
	return out, nil
}

// --- Shortcuts (Settings, Keyboard, Shortcuts) ---

func (c *Core) shortcutsPath() string { return shortcuts.Path(c.ConfigDir) }

func (c *Core) shortcutSettings() (shortcuts.Settings, []string) {
	c.shot.mu.Lock()
	defer c.shot.mu.Unlock()
	if !c.shot.scLoaded {
		s, problems, err := shortcuts.Load(c.shortcutsPath())
		if err != nil {
			problems = append(problems, err.Error())
		}
		c.shot.sc, c.shot.scProblems, c.shot.scLoaded = s, problems, true
	}
	return c.shot.sc, c.shot.scProblems
}

// ShortcutsInfo is what the Shortcuts section of Settings, Keyboard shows.
func (c *Core) ShortcutsInfo() map[string]any {
	s, problems := c.shortcutSettings()
	c.shot.mu.Lock()
	applyErr := c.shot.scApplyErr
	c.shot.mu.Unlock()
	type row struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Keys    string `json:"keys"`
		Default string `json:"default"`
	}
	rows := make([]row, 0, len(shortcuts.Actions))
	for _, a := range shortcuts.Actions {
		rows = append(rows, row{ID: a.ID, Title: a.Title, Keys: s[a.ID], Default: a.Default})
	}
	_, live := c.Comp.(compositor.Shortcuts)
	info := map[string]any{"shortcuts": rows, "problems": problems, "live": live, "reserved": shortcuts.Reserved()}
	if applyErr != "" {
		info["apply_error"] = applyErr
	}
	return info
}

// applyShortcuts hands the bindings to the compositor.
func (c *Core) applyShortcuts(ctx context.Context, s shortcuts.Settings) error {
	sc, ok := c.Comp.(compositor.Shortcuts)
	if !ok {
		return nil
	}
	err := sc.SetShortcuts(ctx, s.Bindings())
	c.shot.mu.Lock()
	c.shot.scApplyErr = ""
	if err != nil {
		c.shot.scApplyErr = err.Error()
	}
	c.shot.mu.Unlock()
	return err
}

// ApplyShortcuts binds the person's shortcuts when the session starts
// (the compositor's include already has them when nothing changed since).
func (c *Core) ApplyShortcuts(ctx context.Context) {
	s, _ := c.shortcutSettings()
	if err := c.applyShortcuts(ctx, s); err != nil {
		log := map[string]any{"error": err.Error()}
		_, _ = c.Audit.Append(actShortcuts, "fail", "daemon", "key shortcuts not applied", log)
	}
}

// SetShortcuts checks, saves and binds the person's shortcuts (the shell
// UI only, from Settings).
func (c *Core) SetShortcuts(ctx context.Context, s shortcuts.Settings) error {
	s = s.Normalize()
	if err := s.Validate(); err != nil {
		_, _ = c.Audit.Append(actShortcuts, "refuse", "ui", "key shortcuts refused", map[string]any{"error": err.Error()})
		return errors.New(i18n.G("These shortcuts cannot be used: %s", err.Error()))
	}
	if err := shortcuts.Save(c.shortcutsPath(), s); err != nil {
		return err
	}
	c.shot.mu.Lock()
	c.shot.sc, c.shot.scProblems, c.shot.scLoaded = s, nil, true
	c.shot.mu.Unlock()
	data := map[string]any{}
	for k, v := range s {
		data[k] = v
	}
	if err := c.applyShortcuts(ctx, s); err != nil {
		data["error"] = err.Error()
		_, _ = c.Audit.Append(actShortcuts, "fail", "ui", "key shortcuts saved, not applied", data)
		return errors.New(i18n.G("Saved, but the compositor did not take them: %s", err.Error()))
	}
	_, _ = c.Audit.Append(actShortcuts, "apply", "ui", "key shortcuts", data)
	return nil
}

// shotKey reports a key combination that would start the screenshot tool:
// the Print key in any combination, or one of the person's shortcuts. An
// agent's synthetic input never presses them.
func (c *Core) shotKey(combo string) bool {
	mods, key, err := agentio.ParseCombo(combo)
	if err != nil {
		return false
	}
	switch strings.ToLower(key) {
	case "print", "sys_req":
		return true
	}
	parsed, err := shortcuts.Parse(strings.Join(append(append([]string(nil), mods...), key), "+"))
	if err != nil || parsed.Key == "" {
		return false
	}
	s, _ := c.shortcutSettings()
	for _, keys := range s {
		if keys != "" && keys == parsed.String() {
			return true
		}
	}
	return false
}

// shotOp serves the screenshot tool's and the shortcuts' operations.
// Every one that does something is the shell UI's alone.
func (ss *session) shotOp(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	if req.Op == "shortcuts.state" {
		if !ss.person() {
			// Agents: which shortcuts have a key, not the keys.
			return shortcutsForAgents(c.ShortcutsInfo()), nil
		}
		return c.ShortcutsInfo(), nil
	}
	check := ss.requireUI
	if req.Op == "shortcuts.set" {
		// Settings, Keyboard, Shortcuts.
		check = ss.requirePerson
	}
	if err := check(); err != nil {
		_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), req.Op+" refused: not the shell UI", map[string]any{"pid": ss.pid})
		return nil, err
	}
	switch req.Op {
	case "shot.begin":
		var a struct {
			Mode string `json:"mode"`
		}
		_ = decode(req.Args, &a)
		return c.ShotBegin(ctx, a.Mode)
	case "shot.plan":
		var a struct {
			ID        string     `json:"id"`
			Selection shot.RectF `json:"selection"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return c.ShotPlan(a.ID, a.Selection)
	case "shot.finish":
		var r ShotFinish
		if err := json.Unmarshal(req.Args, &r); err != nil {
			return nil, err
		}
		if c.recentInput() {
			c.shotDrop(r.ID)
			return nil, errors.New(i18n.G("An agent just used the keyboard; press the key again."))
		}
		return c.ShotDone(ctx, r)
	case "shot.cancel":
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		c.shotDrop(a.ID)
		return nil, nil
	case "shortcuts.set":
		if c.recentInput() {
			return nil, errors.New("a change right after agent input is not accepted; choose again")
		}
		var s shortcuts.Settings
		if err := decode(req.Args, &s); err != nil {
			return nil, err
		}
		if err := c.SetShortcuts(ctx, s); err != nil {
			return nil, err
		}
		return c.ShortcutsInfo(), nil
	}
	return nil, fmt.Errorf("unknown op %q", req.Op)
}
