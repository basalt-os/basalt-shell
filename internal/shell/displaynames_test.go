package shell

import (
	"context"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/display"
)

// One name per display across the pages the merged branches added: the
// Displays page (displays.state), the dock's display choice and the
// window menu (the desktop state's outputs, Ui.screenLabel) and the
// panel's choice (panel.state) call the same monitor the same way.
func TestDisplayNamesAgreeAcrossPages(t *testing.T) {
	ctx := context.Background()
	c, fk, _ := dispCore(t, laptopPanel(), monitor4K())
	fk.Outs = []compositor.Output{
		{Name: "eDP-1", Rect: compositor.Rect{W: 1707, H: 1067}, Scale: 1.5, Focused: true, Make: "BOE", Model: "NE160QDM-NZ1"},
		{Name: "DP-1", Rect: compositor.Rect{X: 1707, W: 3840, H: 2160}, Scale: 1, Make: "Dell Inc.", Model: "DELL U2720Q", Serial: "ABC123"},
	}
	c.Refresh(ctx)
	desk := map[string]string{}
	for _, o := range c.DesktopState().Outputs {
		desk[o.Name] = o.Label
	}
	disp := map[string]string{}
	info := c.DisplaysInfo(ctx)
	list, _ := info["displays"].([]any)
	for _, x := range list {
		m := x.(map[string]any)
		disp[m["name"].(string)] = m["label"].(string)
	}
	pan := map[string]string{}
	for _, ch := range c.PanelState(ctx)["choices"].([]map[string]any) {
		pan[ch["name"].(string)] = ch["label"].(string)
	}
	if len(desk) != 2 || desk["eDP-1"] != "Built-in display" || desk["DP-1"] == "" {
		t.Fatalf("desktop outputs %v", desk)
	}
	for name, l := range desk {
		if disp[name] != l || pan[name] != l {
			t.Errorf("%s: desktop %q, Displays %q, panel %q", name, l, disp[name], pan[name])
		}
	}
}

// One numbering everywhere: the compositor lists the monitor first (as
// sway does with HDMI-A-1 and eDP-1 on the owner's laptop), yet the
// built-in panel is number 1 on the Displays page, in the desktop state
// the dock's page reads and in the panel's choices; choosing the monitor
// as the main display renumbers at once.
func TestDisplayNumbersFollowTheMainDisplay(t *testing.T) {
	ctx := context.Background()
	mon := monitor4K()
	mon.X = 0
	lap := laptopPanel()
	lap.X = 3840
	c, fk, _ := dispCore(t, mon, lap)
	fk.Outs = []compositor.Output{
		{Name: "DP-1", Rect: compositor.Rect{W: 3840, H: 2160}, Scale: 1, Make: "Dell Inc.", Model: "DELL U2720Q", Serial: "ABC123"},
		{Name: "eDP-1", Rect: compositor.Rect{X: 3840, W: 2560, H: 1600}, Scale: 1, Focused: true, Make: "BOE", Model: "NE160QDM-NZ1"},
	}
	c.ApplyDisplays(ctx)
	order := func() (string, string, string) {
		info := c.DisplaysInfo(ctx)
		list := info["displays"].([]any)
		first := list[0].(map[string]any)
		var desk string
		for _, o := range c.Refresh(ctx).Outputs {
			if o.Number == 1 && o.Main {
				desk = o.Name
			}
		}
		pan := c.PanelState(ctx)["choices"].([]map[string]any)[0]["name"].(string)
		if first["number"].(int) != 1 || first["main"] != true {
			t.Fatalf("first entry %+v", first)
		}
		return first["name"].(string), desk, pan
	}
	if p, d, pn := order(); p != "eDP-1" || d != "eDP-1" || pn != "eDP-1" {
		t.Fatalf("no choice: Displays %s, desktop %s, panel %s", p, d, pn)
	}
	if _, err := c.SetMainDisplay(ctx, "Dell Inc. DELL U2720Q ABC123"); err != nil {
		t.Fatal(err)
	}
	if p, d, pn := order(); p != "DP-1" || d != "DP-1" || pn != "DP-1" {
		t.Fatalf("monitor chosen: Displays %s, desktop %s, panel %s", p, d, pn)
	}
	if info := c.DisplaysInfo(ctx); info["main_choice"] != "Dell Inc. DELL U2720Q ABC123" {
		t.Fatalf("main_choice %v", info["main_choice"])
	}
	// Kept by monitor identity, and kept when the layout is saved again.
	f, _ := c.dispFile()
	l, ok := f.Find([]string{"Dell Inc. DELL U2720Q ABC123", "BOE NE160QDM-NZ1 Unknown"})
	if !ok || l.Main != "Dell Inc. DELL U2720Q ABC123" {
		t.Fatalf("kept %+v", l)
	}
	ds, _ := c.displays(ctx)
	if err := c.keepLayout(display.LayoutOf(ds)); err != nil {
		t.Fatal(err)
	}
	if f, _ := c.dispFile(); f.Layouts[len(f.Layouts)-1].Main != "Dell Inc. DELL U2720Q ABC123" {
		t.Fatal("saving the layout again lost the main display")
	}
	// Back to automatic: the panel again.
	if _, err := c.SetMainDisplay(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := order(); p != "eDP-1" {
		t.Fatalf("automatic: %s", p)
	}
	// Refused: an unknown display, and a single display.
	if _, err := c.SetMainDisplay(ctx, "Nobody 0 0"); err == nil {
		t.Fatal("unknown display accepted")
	}
}
