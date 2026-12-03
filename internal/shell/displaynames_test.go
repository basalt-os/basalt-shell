package shell

import (
	"context"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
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
