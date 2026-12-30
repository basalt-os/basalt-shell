package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/compositor/fake"
	"github.com/basalt-os/basalt-shell/internal/dock"
)

// dockCore is a core whose installed applications are fixed and whose
// launches go to the fake compositor (a new window with the program as
// its app id).
func dockCore(t *testing.T) (*Core, string) {
	t.Helper()
	t.Setenv("BASALT_SHELL_NO_UNIT", "1")
	c, _, dir := newCore(t)
	c.appsCache = []apps.App{
		{ID: "org.mozilla.firefox", Name: "Firefox", Icon: "org.mozilla.firefox", Exec: "firefox %u", Categories: []string{"WebBrowser"},
			Actions: []apps.Action{{ID: "new-private-window", Name: "New Private Window", Exec: "firefox --private-window %u"}}},
		{ID: "foot", Name: "Foot", Icon: "foot", Exec: "foot", Categories: []string{"TerminalEmulator"}},
		{ID: "org.gnome.TextEditor", Name: "Text Editor", Icon: "org.gnome.TextEditor", Exec: "gnome-text-editor", Categories: []string{"TextEditor"},
			Actions: []apps.Action{{ID: "new-window", Name: "New Window", Exec: "gnome-text-editor --new-window"}}},
		{ID: "org.basalt.Settings", Name: "Settings", Icon: "preferences-system", Exec: "basalt-shell-ui ipc call shell settingsPage appearance"},
	}
	c.appsTime = time.Now().Add(time.Hour)
	return c, dir
}

func itemIDs(st map[string]any) []string {
	var out []string
	for _, it := range st["items"].([]dock.Item) {
		out = append(out, it.ID)
	}
	return out
}

func TestDockStateAndClicks(t *testing.T) {
	c, dir := dockCore(t)
	ctx := context.Background()
	fk := c.Comp.(interface {
		Windows(context.Context) ([]compositor.Window, error)
	})
	st := c.DockState(ctx, true)
	// Default pins from what is installed, then the running Text Editor.
	if got := itemIDs(st); !reflect.DeepEqual(got, []string{"org.mozilla.firefox", "foot", "org.basalt.Settings", "org.gnome.TextEditor"}) {
		t.Fatalf("items %v", got)
	}
	if st["default_pins"] != true || st["position"] != dock.Bottom || st["visibility"] != dock.Always {
		t.Fatalf("state %+v", st)
	}
	// foot has the focus and one window: a click minimizes it, the next
	// brings it back.
	step, err := c.DockActivate(ctx, "foot")
	if err != nil || step.Op != "minimize" || step.Window != "1" {
		t.Fatalf("click on the focused app: %+v %v", step, err)
	}
	wins, _ := fk.Windows(ctx)
	if wins[0].State != "minimized" {
		t.Fatalf("not minimized: %+v", wins[0])
	}
	if step, err = c.DockActivate(ctx, "foot"); err != nil || step.Op != "restore" {
		t.Fatalf("click on the minimized app: %+v %v", step, err)
	}
	// Super+Alt+4: the fourth icon (Text Editor) gets the focus.
	if step, err = c.DockActivate(ctx, "4"); err != nil || step.Op != "focus" || step.Window != "2" {
		t.Fatalf("by position: %+v %v", step, err)
	}
	// Firefox is not running: the click starts it, the launch is counted.
	if step, err = c.DockActivate(ctx, "org.mozilla.firefox"); err != nil || step.Op != "launch" {
		t.Fatalf("launch: %+v %v", step, err)
	}
	wins, _ = fk.Windows(ctx)
	if wins[len(wins)-1].AppID != "firefox" {
		t.Fatalf("no firefox window: %+v", wins)
	}
	st = c.DockState(ctx, true)
	ff := st["items"].([]dock.Item)[0]
	if !ff.Running || len(ff.Windows) != 1 {
		t.Fatalf("firefox window not matched to its entry: %+v", ff)
	}
	if got := st["frequent"].([]string); len(got) != 1 || got[0] != "org.mozilla.firefox" {
		t.Fatalf("frequent %v", got)
	}
	// A new window of an app with its own new-window action runs it.
	if err := c.DockLaunch(ctx, "org.gnome.TextEditor", ""); err != nil {
		t.Fatal(err)
	}
	b0, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if !strings.Contains(string(b0), "Launch Text Editor: New Window") {
		t.Fatal("the new window did not use the app's new-window action")
	}
	if err := c.DockClose(ctx, "org.gnome.TextEditor"); err != nil {
		t.Fatal(err)
	}
	// A desktop action, and closing the app's windows.
	if err := c.DockLaunch(ctx, "org.mozilla.firefox", "new-private-window"); err != nil {
		t.Fatal(err)
	}
	wins, _ = fk.Windows(ctx)
	// foot and two Firefox windows (Text Editor's were closed above).
	if len(wins) != 3 {
		t.Fatalf("windows after the action: %+v", wins)
	}
	if err := c.DockClose(ctx, "org.mozilla.firefox"); err != nil {
		t.Fatal(err)
	}
	wins, _ = fk.Windows(ctx)
	if len(wins) != 1 {
		t.Fatalf("firefox windows left: %+v", wins)
	}
	// The activity log has each step, as the person's.
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	for _, want := range []string{`Launch org.mozilla.firefox (named \"Firefox\")`, "Launch Firefox: New Private Window", `"actor":"ui"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("activity log lacks %q", want)
		}
	}
}

func TestDockPinsAndSettings(t *testing.T) {
	c, dir := dockCore(t)
	ctx := context.Background()
	ev, cancel := c.Subscribe()
	defer cancel()
	call := func(op string, ui bool, args string) (any, error) {
		return c.dockOp(ctx, op, ui, "agent:test", json.RawMessage(args))
	}
	// Agents read the state, without the launch counts; they never change it.
	st, err := call("dock.state", false, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.(map[string]any)["frequent"]; ok {
		t.Fatal("an agent reads the launch counts")
	}
	for _, op := range []string{"dock.pin", "dock.unpin", "dock.move", "dock.set", "dock.activate", "dock.launch", "dock.close"} {
		if _, err := call(op, false, `{"app":"foot"}`); err == nil {
			t.Errorf("%s accepted from an agent", op)
		}
	}
	// Pin Text Editor first, move foot to the end, unpin Settings.
	if _, err := call("dock.pin", true, `{"app":"org.gnome.TextEditor","index":0}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call("dock.move", true, `{"app":"foot","index":9}`); err != nil {
		t.Fatal(err)
	}
	res, err := call("dock.unpin", true, `{"app":"org.basalt.Settings"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"org.gnome.TextEditor", "org.mozilla.firefox", "foot"}
	if got := res.(map[string]any)["pins"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("pins %v", got)
	}
	if _, err := call("dock.pin", true, `{"app":"not.Installed"}`); err == nil {
		t.Fatal("pinned an app that is not installed")
	}
	if _, err := call("dock.move", true, `{"app":"org.basalt.Settings","index":0}`); err == nil {
		t.Fatal("moved an app that is not pinned")
	}
	// Placement.
	if _, err := call("dock.set", true, `{"position":"left","icon_size":40,"visibility":"autohide","display":"DP-2"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call("dock.set", true, `{"position":"top"}`); err == nil {
		t.Fatal("accepted the top edge (the panel's)")
	}
	s, _, _ := dock.Load(filepath.Join(dir, "xdg", "basalt", "dock.json"))
	if !reflect.DeepEqual(s.Pins, want) || s.Position != dock.Left || s.IconSize != 40 || s.Visibility != dock.AutoHide || s.Display != "DP-2" {
		t.Fatalf("saved %+v", s)
	}
	// The UI heard about it.
	got := false
	for !got {
		select {
		case e := <-ev:
			got = e.Event == "dock" && e.Data.(map[string]any)["position"] == dock.Left
		case <-time.After(2 * time.Second):
			t.Fatal("no dock event for the UI")
		}
	}
	// A new daemon reads the same settings.
	c2, _ := dockCore(t)
	c2.ConfigDir = c.ConfigDir
	if st := c2.DockState(ctx, true); st["position"] != dock.Left || !reflect.DeepEqual(st["pins"], want) {
		t.Fatalf("new daemon: %+v", st)
	}
	// Right after an agent typed into the session, the pins do not change.
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	if _, err := call("dock.unpin", true, `{"app":"foot"}`); err == nil {
		t.Fatal("pins changed right after agent input")
	}
	// Nor does the dock start, raise or close anything: Super+Alt+N
	// pressed by an agent in a control session reaches the daemon through
	// the shell UI.
	acts := func() int {
		n := 0
		for _, call := range c.Comp.(*fake.Adapter).Calls {
			if !strings.HasPrefix(call, "style") {
				n++
			}
		}
		return n
	}
	before := acts()
	for _, op := range []string{"dock.activate", "dock.launch", "dock.close"} {
		if _, err := call(op, true, `{"app":"foot","index":1}`); err == nil || !strings.Contains(err.Error(), "agent input") {
			t.Errorf("%s right after agent input: %v", op, err)
		}
	}
	if acts() != before {
		t.Fatalf("the dock acted right after agent input: %v", c.Comp.(*fake.Adapter).Calls)
	}
	if !strings.Contains(auditText(c), "dock.launch refused right after agent input") {
		t.Fatal("the refusal is not in the activity log")
	}
}

// A window whose app id names no entry still finds its application by
// the systemd unit the shell started it in.
func TestDockMatchesByUnit(t *testing.T) {
	c, _ := dockCore(t)
	ctx := context.Background()
	old := cgroupOf
	t.Cleanup(func() { cgroupOf = old })
	reads := 0
	cgroupOf = func(pid int) string {
		reads++
		if pid == 77 {
			return "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-org.gnome.TextEditor-0a1b2c3d.service"
		}
		return ""
	}
	fk := c.Comp.(interface {
		Spawn(context.Context, []string) error
	})
	_ = fk.Spawn(ctx, []string{"text-editor-helper"})
	c.mu.Lock()
	c.desktop = Desktop{}
	c.mu.Unlock()
	// Give the new window a pid through the fake's window list.
	fa := c.Comp.(interface {
		Windows(context.Context) ([]compositor.Window, error)
	})
	wins, _ := fa.Windows(ctx)
	wins[len(wins)-1].PID = 77
	items, _, _ := c.dockItems(wins)
	var te dock.Item
	for _, it := range items {
		if it.ID == "org.gnome.TextEditor" {
			te = it
		}
	}
	if len(te.Windows) != 2 {
		t.Fatalf("Text Editor windows: %+v (items %+v)", te.Windows, items)
	}
	// The unit is read once per process.
	_, _, _ = c.dockItems(wins)
	if reads != 1 {
		t.Fatalf("cgroup read %d times", reads)
	}
}

// Settings and the installer are both Quickshell programs: their windows
// say "org.quickshell", which Settings' entry claims. Each still gets its
// own dock icon, running indicator and name, and the daemon's window
// list names the same application for the panel and agents.
func TestDockTellsQuickshellProgramsApart(t *testing.T) {
	c, _ := dockCore(t)
	ctx := context.Background()
	c.appsCache = append(c.appsCache,
		apps.App{ID: "basalt-installer", Name: "Install Basalt OS", Icon: "system-software-install", Exec: "quickshell -p /usr/share/basalt-installer/gui"})
	for i := range c.appsCache {
		if c.appsCache[i].ID == "org.basalt.Settings" {
			c.appsCache[i].Exec, c.appsCache[i].WMClass = "basalt-settings", "org.quickshell"
		}
	}
	oldCg, oldExe := cgroupOf, exeOf
	t.Cleanup(func() { cgroupOf, exeOf = oldCg, oldExe })
	units := map[int]string{
		201: "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-basalt-installer-e4d18585.service",
		202: "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-org.basalt.Settings-d18dc48d.service",
	}
	cgroupOf = func(pid int) string { return units[pid] }
	exeOf = func(pid int) string { return "/usr/bin/quickshell" }
	fk := c.Comp.(*fake.Adapter)
	fk.Wins = append(fk.Wins,
		compositor.Window{ID: "61", AppID: "org.quickshell", Title: "Basalt OS installer", PID: 201, Workspace: "10"},
		compositor.Window{ID: "62", AppID: "org.quickshell", Title: "Settings", PID: 202, Workspace: "10"})
	c.mu.Lock()
	c.desktop = Desktop{}
	c.mu.Unlock()
	d := c.Refresh(ctx)
	byApp := map[string]string{}
	for _, w := range d.Windows {
		byApp[w.ID] = w.App
	}
	if byApp["61"] != "basalt-installer" || byApp["62"] != "org.basalt.Settings" {
		t.Fatalf("window apps: %v", byApp)
	}
	items, _, _ := c.dockItems(d.Windows)
	got := map[string][]string{}
	for _, it := range items {
		for _, w := range it.Windows {
			got[it.ID] = append(got[it.ID], w.Title)
		}
		if it.ID == "basalt-installer" && (!it.Running || it.Name != "Install Basalt OS") {
			t.Errorf("installer item %+v", it)
		}
	}
	if len(got["basalt-installer"]) != 1 || got["basalt-installer"][0] != "Basalt OS installer" ||
		len(got["org.basalt.Settings"]) != 1 || got["org.basalt.Settings"][0] != "Settings" {
		t.Fatalf("dock windows: %v", got)
	}
	// A click on the installer's icon focuses its window, not Settings'.
	if _, err := c.dockOp(ctx, "dock.activate", true, "person", json.RawMessage(`{"app":"basalt-installer"}`)); err != nil {
		t.Fatal(err)
	}
	focused := ""
	for _, w := range fk.Wins {
		if w.Focused {
			focused = w.ID
		}
	}
	if focused != "61" {
		t.Fatalf("focused %q after the installer's icon (calls %v)", focused, fk.Calls)
	}
}
