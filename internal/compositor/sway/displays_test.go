package sway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Two outputs as sway 1.11 reports them (GET_OUTPUTS, trimmed): a laptop
// panel and a disabled monitor.
const outputsJSON = `[
{"name":"eDP-1","make":"BOE","model":"NE160QDM-NZ1","serial":"Unknown","active":true,"focused":true,"scale":1.5,"transform":"normal",
 "rect":{"x":0,"y":0,"width":1706,"height":1066},"non_desktop":false,
 "modes":[{"width":2560,"height":1600,"refresh":165000},{"width":2560,"height":1600,"refresh":60000}],
 "current_mode":{"width":2560,"height":1600,"refresh":165000}},
{"name":"DP-1","make":"Dell Inc.","model":"DELL U2720Q","serial":"ABC123","active":false,"focused":false,"scale":-1,"transform":"",
 "rect":{"x":0,"y":0,"width":0,"height":0},"non_desktop":false,
 "modes":[{"width":3840,"height":2160,"refresh":60000}],"current_mode":{"width":3840,"height":2160,"refresh":60000}},
{"name":"DP-9","make":"Valve","model":"Index HMD","serial":"x","active":false,"non_desktop":true,"modes":[]}
]`

func TestSwayDisplaysParse(t *testing.T) {
	var raw []rawOutput
	if err := json.Unmarshal([]byte(outputsJSON), &raw); err != nil {
		t.Fatal(err)
	}
	a := raw[0].toDisplay()
	if !a.Enabled || a.Scale != 1.5 || a.Width != 1706 || len(a.Modes) != 2 || a.Mode.Refresh != 165000 || a.Serial != "Unknown" {
		t.Errorf("eDP-1: %+v", a)
	}
	b := raw[1].toDisplay()
	if b.Enabled || b.Scale != 1 || b.Transform != "normal" || b.Width != 0 {
		t.Errorf("DP-1: %+v", b)
	}
	if !raw[2].NonDesk {
		t.Error("non_desktop")
	}
}

func TestSwayDisplayCommands(t *testing.T) {
	m := compositor.DisplayMode{Width: 2560, Height: 1600, Refresh: 165002}
	cmds, err := displayCommands([]compositor.DisplayConfig{
		{Name: "DP-1", Enabled: false},
		{Name: "eDP-1", Enabled: true, Mode: &m, Scale: 1.25, Transform: "90", Position: &compositor.DisplayPoint{X: 0, Y: -10}},
		{Name: "HDMI-A-1", Enabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"output eDP-1 enable mode 2560x1600@165.002Hz scale 1.25 transform 90 position 0 -10",
		"output HDMI-A-1 enable",
		"output DP-1 disable",
	}
	if strings.Join(cmds, "\n") != strings.Join(want, "\n") {
		t.Errorf("commands:\n%s", strings.Join(cmds, "\n"))
	}
	for _, bad := range []compositor.DisplayConfig{
		{Name: "eDP-1; exec foot", Enabled: true},
		{Name: "eDP-1", Enabled: true, Transform: "45"},
		{Name: "eDP-1", Enabled: true, Mode: &compositor.DisplayMode{}},
	} {
		if _, err := displayCommands([]compositor.DisplayConfig{bad}); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestSwayDisplaysConf(t *testing.T) {
	m := compositor.DisplayMode{Width: 3840, Height: 2160, Refresh: 60000}
	got := DisplaysConf([]compositor.DisplayStartup{
		{ID: "Dell Inc. DELL U2720Q ABC123", Mode: &m, Scale: 1.5, Transform: "normal"},
		{ID: "BOE NE160QDM-NZ1 Unknown", Scale: 1.75, Transform: "270"},
		{ID: `Evil "Corp" X`, Scale: 2, Transform: "normal"},
	})
	for _, line := range []string{
		`output "Dell Inc. DELL U2720Q ABC123" mode 3840x2160@60.000Hz scale 1.5 transform normal`,
		`output "BOE NE160QDM-NZ1 Unknown" scale 1.75 transform 270`,
	} {
		if !strings.Contains(got, line+"\n") {
			t.Errorf("missing %q in:\n%s", line, got)
		}
	}
	if strings.Contains(got, "Evil") {
		t.Error("an identity with quotes was written")
	}
}
