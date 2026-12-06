package shell

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/compositor/fake"
	"github.com/basalt-os/basalt-shell/internal/display"
)

func dmode(w, h, r int) compositor.DisplayMode {
	return compositor.DisplayMode{Width: w, Height: h, Refresh: r}
}

// The laptop of the report that started Settings, Displays: a 16-inch
// 2560x1600 panel that sway starts at scale 1, and a 27-inch 4K monitor.
func laptopPanel() compositor.Display {
	m := dmode(2560, 1600, 165000)
	return compositor.Display{Name: "eDP-1", Make: "BOE", Model: "NE160QDM-NZ1", Serial: "", Enabled: true, Scale: 1, Transform: "normal",
		Mode: m, Modes: []compositor.DisplayMode{m, dmode(2560, 1600, 60000), dmode(1920, 1200, 60000)}, Width: 2560, Height: 1600}
}

func monitor4K() compositor.Display {
	m := dmode(3840, 2160, 60000)
	return compositor.Display{Name: "DP-1", Make: "Dell Inc.", Model: "DELL U2720Q", Serial: "ABC123", Enabled: true, Scale: 1, Transform: "normal",
		Mode: m, Modes: []compositor.DisplayMode{m, dmode(1920, 1080, 60000)}, X: 2560, Width: 3840, Height: 2160}
}

func dispCore(t *testing.T, ds ...compositor.Display) (*Core, *fake.Adapter, string) {
	t.Helper()
	c, fk, dir := newCore(t)
	fk.Disps = ds
	c.DisplayPhysicalSize = func(name string) (int, int) {
		switch name {
		case "eDP-1":
			return 345, 215
		case "DP-1", "HDMI-A-1":
			return 598, 336
		}
		return 0, 0
	}
	return c, fk, dir
}

func displayOf(t *testing.T, fk *fake.Adapter, name string) compositor.Display {
	t.Helper()
	ds, _ := fk.Displays(context.Background())
	for _, d := range ds {
		if d.Name == name {
			return d
		}
	}
	t.Fatalf("no display %s", name)
	return compositor.Display{}
}

func lastActivity(c *Core) string {
	tail := c.Audit.Tail(1)
	if len(tail) == 0 {
		return ""
	}
	return tail[0].Text
}

func requestFor(ds []compositor.Display, edit func(ch []display.Choice)) display.Request {
	r := display.Request{Arrangement: display.Detect(ds)}
	for _, d := range ds {
		r.Displays = append(r.Displays, display.Choice{Name: d.Name, Enabled: d.Enabled, Width: d.Mode.Width, Height: d.Mode.Height,
			Refresh: d.Mode.Refresh, Scale: d.Scale, Transform: d.Transform})
	}
	if edit != nil {
		edit(r.Displays)
	}
	return r
}

// A monitor never configured that starts at scale 1 gets a readable
// scale when the session starts, and nothing is saved for it.
func TestDisplaysDefaultScaleAtStart(t *testing.T) {
	c, fk, dir := dispCore(t, laptopPanel())
	c.ApplyDisplays(context.Background())
	if d := displayOf(t, fk, "eDP-1"); d.Scale != 1.5 {
		t.Fatalf("scale %v, want 1.5", d.Scale)
	}
	if !strings.Contains(lastActivity(c), "display settings restored") {
		t.Errorf("activity: %q", lastActivity(c))
	}
	if _, err := os.Stat(filepath.Join(dir, "xdg", "basalt", "displays.json")); err == nil {
		t.Error("the default scale was saved")
	}
	info := c.DisplaysInfo(context.Background())
	list := info["displays"].([]any)
	d0 := list[0].(map[string]any)
	if d0["auto_scale"] != true || d0["default_scale"] != 1.5 || d0["internal"] != true || d0["ppi"] != 189 {
		t.Errorf("info: %v", d0)
	}
}

// Apply, then keep: the change is saved by monitor identity and written
// to the compositor's start-up list; a new session brings it back, also
// with the monitors on other connectors.
func TestDisplaysApplyKeepAndRestore(t *testing.T) {
	ctx := context.Background()
	c, fk, dir := dispCore(t, laptopPanel(), monitor4K())
	ds, _ := c.displays(ctx)
	req := requestFor(ds, func(ch []display.Choice) {
		ch[0].Scale = 1.75
		ch[1].Scale = 1.5
	})
	req.Arrangement = display.Arrangement{Direction: display.Column, Order: []string{"DP-1", "eDP-1"}}
	info, err := c.SetDisplays(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	pend, _ := info["pending"].(map[string]any)
	if pend == nil || pend["seconds"].(int) < 19 {
		t.Fatalf("not waiting to be kept: %v", info["pending"])
	}
	// Applied at once, placed one above the other, centered.
	lap, mon := displayOf(t, fk, "eDP-1"), displayOf(t, fk, "DP-1")
	if lap.Scale != 1.75 || mon.Scale != 1.5 || mon.X != 0 || mon.Y != 0 || lap.Y != 1440 || lap.X != (2560-1462)/2 {
		t.Fatalf("applied: laptop %+v monitor %+v", lap, mon)
	}
	if _, err := os.Stat(filepath.Join(dir, "xdg", "basalt", "displays.json")); err == nil {
		t.Fatal("saved before it was kept")
	}
	if _, err := c.KeepDisplays(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastActivity(c), "display settings kept") {
		t.Errorf("activity: %q", lastActivity(c))
	}
	if _, err := c.KeepDisplays(ctx); err == nil {
		t.Error("kept twice")
	}
	if len(fk.Startup) != 2 || fk.Startup[0].Scale == 0 {
		t.Errorf("start-up list: %+v", fk.Startup)
	}
	for _, s := range fk.Startup {
		if s.ID == "Dell Inc. DELL U2720Q ABC123" && s.Scale != 1.5 {
			t.Errorf("start-up scale of the monitor: %+v", s)
		}
	}

	// The next session: same monitors, the 4K one on HDMI, at scale 1.
	mon2 := monitor4K()
	mon2.Name = "HDMI-A-1"
	c2, fk2, _ := newCore(t)
	c2.ConfigDir = c.ConfigDir
	c2.DisplayPhysicalSize = c.DisplayPhysicalSize
	fk2.Disps = []compositor.Display{laptopPanel(), mon2}
	c2.ApplyDisplays(ctx)
	lap, mon = displayOf(t, fk2, "eDP-1"), displayOf(t, fk2, "HDMI-A-1")
	if lap.Scale != 1.75 || mon.Scale != 1.5 || lap.Y != 1440 || mon.Y != 0 {
		t.Errorf("restored: laptop %+v monitor %+v", lap, mon)
	}
	// The laptop alone (the monitor unplugged): its own most recent
	// settings, not the default.
	fk2.Disps = fk2.Disps[:1]
	c2.displaysCheck(ctx)
	if lap := displayOf(t, fk2, "eDP-1"); lap.Scale != 1.75 || !lap.Enabled {
		t.Errorf("laptop alone: %+v", lap)
	}
}

// Revert by the person, and by the timeout: the previous configuration
// comes back and nothing is saved.
func TestDisplaysRevert(t *testing.T) {
	ctx := context.Background()
	c, fk, dir := dispCore(t, laptopPanel(), monitor4K())
	ds, _ := c.displays(ctx)
	before := displayOf(t, fk, "eDP-1")
	_, err := c.SetDisplays(ctx, requestFor(ds, func(ch []display.Choice) {
		ch[0].Width, ch[0].Height, ch[0].Refresh, ch[0].Scale = 1920, 1200, 60000, 1.25
	}))
	if err != nil {
		t.Fatal(err)
	}
	if d := displayOf(t, fk, "eDP-1"); d.Mode.Width != 1920 {
		t.Fatalf("not applied: %+v", d)
	}
	// A second change while the first waits: still one revert to the start.
	ds, _ = c.displays(ctx)
	if _, err := c.SetDisplays(ctx, requestFor(ds, func(ch []display.Choice) { ch[0].Transform = "90" })); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RevertDisplays(ctx); err != nil {
		t.Fatal(err)
	}
	after := displayOf(t, fk, "eDP-1")
	if after.Mode != before.Mode || after.Scale != 1 || after.Transform != "normal" {
		t.Errorf("not reverted: %+v", after)
	}
	if !strings.Contains(lastActivity(c), "display settings reverted") {
		t.Errorf("activity: %q", lastActivity(c))
	}

	// The timeout.
	c.DisplaysKeep = 150 * time.Millisecond
	events, stop := c.Subscribe()
	defer stop()
	ds, _ = c.displays(ctx)
	if _, err := c.SetDisplays(ctx, requestFor(ds, func(ch []display.Choice) { ch[1].Enabled = false; ch[0].Scale = 2 })); err != nil {
		t.Fatal(err)
	}
	if displayOf(t, fk, "DP-1").Enabled {
		t.Fatal("the monitor was not turned off")
	}
	deadline := time.After(3 * time.Second)
	reverted := false
	for !reverted {
		select {
		case ev := <-events:
			if ev.Event == "displays" {
				if m, ok := ev.Data.(map[string]any); ok && m["pending"] == nil {
					reverted = true
				}
			}
		case <-deadline:
			t.Fatal("not reverted after the timeout")
		}
	}
	if d := displayOf(t, fk, "DP-1"); !d.Enabled || d.X != 2560 {
		t.Errorf("the monitor did not come back: %+v", d)
	}
	if d := displayOf(t, fk, "eDP-1"); d.Scale != 1 {
		t.Errorf("the laptop's scale did not come back: %+v", d)
	}
	if !strings.Contains(lastActivity(c), "not kept in time") {
		t.Errorf("activity: %q", lastActivity(c))
	}
	if _, err := os.Stat(filepath.Join(dir, "xdg", "basalt", "displays.json")); err == nil {
		t.Error("a reverted change was saved")
	}
}

// An arrangement alone does not wait to be kept; a refused request and a
// compositor that fails change nothing.
func TestDisplaysArrangementAndRefusals(t *testing.T) {
	ctx := context.Background()
	c, fk, dir := dispCore(t, laptopPanel(), monitor4K())
	ds, _ := c.displays(ctx)
	req := requestFor(ds, nil)
	req.Arrangement.Order = []string{"DP-1", "eDP-1"}
	info, err := c.SetDisplays(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if info["pending"] != nil {
		t.Error("an arrangement waits to be kept")
	}
	if d := displayOf(t, fk, "eDP-1"); d.X != 3840 {
		t.Errorf("laptop not moved right: %+v", d)
	}
	if _, err := os.Stat(filepath.Join(dir, "xdg", "basalt", "displays.json")); err != nil {
		t.Error("an arrangement was not saved")
	}

	ds, _ = c.displays(ctx)
	if _, err := c.SetDisplays(ctx, requestFor(ds, func(ch []display.Choice) { ch[0].Enabled, ch[1].Enabled = false, false })); err == nil {
		t.Error("every display off accepted")
	}
	if !strings.Contains(lastActivity(c), "refused") {
		t.Errorf("activity: %q", lastActivity(c))
	}
	fk.DispFail = errors.New("output config rejected")
	if _, err := c.SetDisplays(ctx, requestFor(ds, func(ch []display.Choice) { ch[0].Scale = 2 })); err == nil || !strings.Contains(err.Error(), "nothing changed") {
		t.Errorf("failure: %v", err)
	}
	if d := displayOf(t, fk, "eDP-1"); d.Scale != 1 {
		t.Errorf("changed after a failure: %+v", d)
	}
	c.disp.mu.Lock()
	p := c.disp.pending
	c.disp.mu.Unlock()
	if p != nil {
		t.Error("a failed change waits to be kept")
	}
}

// A monitor connected or removed while a change waits: the change is
// undone and the new set gets its configuration.
func TestDisplaysHotplugWhilePending(t *testing.T) {
	ctx := context.Background()
	c, fk, _ := dispCore(t, laptopPanel())
	c.ApplyDisplays(ctx) // the default 1.5
	ds, _ := c.displays(ctx)
	if _, err := c.SetDisplays(ctx, requestFor(ds, func(ch []display.Choice) { ch[0].Scale = 2 })); err != nil {
		t.Fatal(err)
	}
	fk.Disps = append(fk.Disps, monitor4K())
	c.displaysCheck(ctx)
	c.disp.mu.Lock()
	p := c.disp.pending
	c.disp.mu.Unlock()
	if p != nil {
		t.Error("still waiting after the monitors changed")
	}
	if d := displayOf(t, fk, "eDP-1"); d.Scale != 1.5 {
		t.Errorf("laptop: %+v", d)
	}
	if d := displayOf(t, fk, "DP-1"); d.Scale != 1.5 {
		t.Errorf("new 27-inch 4K monitor: default scale %v, want 1.5", d.Scale)
	}
}

// Keeping a layout copies it for the login screen, for an administrator,
// once, with the larger monitor as the login card's display; nobody else
// runs the helper.
func TestDisplaysGreeterCopy(t *testing.T) {
	ctx := context.Background()
	c, _, dir := dispCore(t, laptopPanel(), monitor4K())
	c.GreeterCopy = true
	helper := filepath.Join(dir, "helper")
	os.WriteFile(helper, []byte("#!/bin/sh\n"), 0o755)
	copyPath := filepath.Join(dir, "greeter", "displays.json")
	os.MkdirAll(filepath.Dir(copyPath), 0o755)
	oldHelper, oldCopy, oldRun, oldAdmin := greeterHelper, greeterCopy, greeterRun, greeterAdmin
	t.Cleanup(func() { greeterHelper, greeterCopy, greeterRun, greeterAdmin = oldHelper, oldCopy, oldRun, oldAdmin })
	greeterHelper, greeterCopy = helper, copyPath
	runs := make(chan display.SystemRequest, 4)
	greeterRun = func(ctx context.Context, b []byte) error {
		req, err := display.ReadSystemRequest(strings.NewReader(string(b)))
		if err != nil {
			t.Errorf("the daemon sent a request the helper refuses: %v", err)
			return err
		}
		f, _ := display.LoadSystem(copyPath)
		f.Put(req)
		// Written before the test hears of it: the test may end right
		// after, and its directory is removed then.
		err = display.SaveSystem(copyPath, f)
		runs <- req
		return err
	}
	admin := false
	greeterAdmin = func() bool { return admin }

	keep := func() {
		ds, _ := c.displays(ctx)
		req := requestFor(ds, func(ch []display.Choice) { ch[0].Scale = 1.5 })
		if _, err := c.SetDisplays(ctx, req); err != nil {
			t.Fatal(err)
		}
		if _, err := c.KeepDisplays(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Not an administrator: the helper never runs.
	keep()
	select {
	case <-runs:
		t.Fatal("the helper ran for a person who does not administer the computer")
	case <-time.After(200 * time.Millisecond):
	}
	// An administrator: copied, with the monitor for the login card.
	admin = true
	ds, _ := c.displays(ctx)
	req := requestFor(ds, func(ch []display.Choice) { ch[0].Scale = 1.25 })
	if _, err := c.SetDisplays(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := c.KeepDisplays(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-runs:
		// The login card on the laptop's built-in panel, not the larger
		// monitor (the main display: internal/display ChooseMain).
		if r.Main != "BOE NE160QDM-NZ1 Unknown" || len(r.Layout.Displays) != 2 {
			t.Fatalf("copied: %+v", r)
		}
		greeterCopyDone(c)
	case <-time.After(3 * time.Second):
		t.Fatal("the layout was not copied")
	}
	// The person chooses the monitor as the main display: copied again,
	// the card goes there; the choice is kept by monitor identity.
	if _, err := c.SetMainDisplay(ctx, "Dell Inc. DELL U2720Q ABC123"); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-runs:
		if r.Main != "Dell Inc. DELL U2720Q ABC123" || r.Layout.Main != "Dell Inc. DELL U2720Q ABC123" {
			t.Fatalf("copied after the choice: %+v", r)
		}
		greeterCopyDone(c)
	case <-time.After(3 * time.Second):
		t.Fatal("the layout was not copied")
	}
	// The next session on the same monitors: the copy has it, nothing runs.
	c2, fk2, _ := newCore(t)
	c2.GreeterCopy = true
	c2.ConfigDir, c2.DisplayPhysicalSize = c.ConfigDir, c.DisplayPhysicalSize
	fk2.Disps = []compositor.Display{laptopPanel(), monitor4K()}
	c2.ApplyDisplays(ctx)
	select {
	case <-runs:
		t.Fatal("an unchanged layout was copied again")
	case <-time.After(200 * time.Millisecond):
	}
	// A copy that lacks it (kept before this feature): copied at start.
	os.Remove(copyPath)
	c3, fk3, _ := newCore(t)
	c3.GreeterCopy = true
	c3.ConfigDir, c3.DisplayPhysicalSize = c.ConfigDir, c.DisplayPhysicalSize
	fk3.Disps = []compositor.Display{laptopPanel(), monitor4K()}
	c3.ApplyDisplays(ctx)
	select {
	case <-runs:
		greeterCopyDone(c3)
	case <-time.After(3 * time.Second):
		t.Fatal("a kept layout missing from the copy was not copied at start")
	}
}

// greeterCopyDone waits for a core's copy for the login screen to finish:
// the daemon writes the activity log after the helper returns, and the
// test's directories are removed when it ends.
func greeterCopyDone(c *Core) {
	c.disp.greeterMu.Lock()
	defer c.disp.greeterMu.Unlock()
}

// Agents read the displays as compositor.Output shows them to clients:
// labels and connectors, never the monitors' make, model or serial number
// (nor the keys built from them); the shell UI reads everything.
func TestDisplaysStateForAgents(t *testing.T) {
	c, _, _ := dispCore(t, laptopPanel(), monitor4K())
	agent := netSession(c, RoleAgent)
	got, err := netCall(agent, "displays.state", nil)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(got)
	for _, s := range []string{"ABC123", "NE160QDM", "BOE", "Dell Inc.", `"serial"`, `"make"`, `"model"`, `"key"`} {
		if strings.Contains(string(js), s) {
			t.Errorf("an agent reads %q: %s", s, js)
		}
	}
	for _, s := range []string{`"label"`, `"DP-1"`, `"eDP-1"`, `"number"`, `"resolutions"`} {
		if !strings.Contains(string(js), s) {
			t.Errorf("the agents' view lacks %s: %s", s, js)
		}
	}
	got, err = netCall(netSession(c, RoleUI), "displays.state", nil)
	if err != nil {
		t.Fatal(err)
	}
	js, _ = json.Marshal(got)
	if !strings.Contains(string(js), "ABC123") || !strings.Contains(string(js), `"key"`) {
		t.Errorf("the shell UI does not read the identities: %s", js)
	}
}
