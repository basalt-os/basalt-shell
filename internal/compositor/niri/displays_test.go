package niri

import (
	"encoding/json"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// An Outputs reply of niri 26.04 (nested, the winit backend), with a
// physical size and a serial added.
const outputsReply = `{"winit":{"name":"winit","make":"Smithay","model":"Winit","serial":"S1","physical_size":[345,215],"modes":[{"width":1276,"height":692,"refresh_rate":60000,"is_preferred":true},{"width":800,"height":600,"refresh_rate":59940,"is_preferred":false}],"current_mode":0,"is_custom_mode":true,"vrr_supported":false,"vrr_enabled":false,"logical":{"x":10,"y":20,"width":850,"height":461,"scale":1.5,"transform":"Flipped90"}},
"DP-2":{"name":"DP-2","make":"Dell Inc.","model":"U2720Q","serial":null,"physical_size":null,"modes":[{"width":3840,"height":2160,"refresh_rate":60000,"is_preferred":true}],"current_mode":null,"vrr_supported":false,"vrr_enabled":false,"logical":null}}`

func TestNiriDisplays(t *testing.T) {
	var outs map[string]rawOutput
	if err := json.Unmarshal([]byte(outputsReply), &outs); err != nil {
		t.Fatal(err)
	}
	w := outs["winit"].toDisplay()
	if !w.Enabled || w.Scale != 1.5 || w.Transform != "flipped-90" || w.X != 10 || w.Width != 850 || w.PhysWidth != 345 ||
		w.Serial != "S1" || w.Mode.Width != 1276 || w.Mode.Refresh != 60000 || len(w.Modes) != 2 || !w.Modes[0].Preferred {
		t.Errorf("winit: %+v", w)
	}
	d := outs["DP-2"].toDisplay()
	if d.Enabled || d.Serial != "" || d.Mode.Width != 0 || len(d.Modes) != 1 || d.Transform != "normal" {
		t.Errorf("DP-2 (off): %+v", d)
	}
}

// The Output requests niri 26.04 accepted in the lab.
func TestNiriOutputActions(t *testing.T) {
	m := compositor.DisplayMode{Width: 1280, Height: 720, Refresh: 59940}
	acts, err := outputActions(compositor.DisplayConfig{Name: "eDP-1", Enabled: true, Mode: &m, Scale: 1.5, Transform: "90",
		Position: &compositor.DisplayPoint{X: 10, Y: 20}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range acts {
		b, _ := json.Marshal(a)
		got = append(got, string(b))
	}
	want := []string{`"On"`,
		`{"Mode":{"mode":{"Specific":{"height":720,"refresh":59.94,"width":1280}}}}`,
		`{"Scale":{"scale":{"Specific":1.5}}}`,
		`{"Transform":{"transform":"90"}}`,
		`{"Position":{"position":{"Specific":{"x":10,"y":20}}}}`}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("action %d: %s, want %s", i, got[i], want[i])
		}
	}
	if acts, _ := outputActions(compositor.DisplayConfig{Name: "DP-2"}); len(acts) != 1 || acts[0] != "Off" {
		t.Errorf("off: %v", acts)
	}
	if _, err := outputActions(compositor.DisplayConfig{Name: "DP-2", Enabled: true, Transform: "45"}); err == nil {
		t.Error("transform 45 accepted")
	}
	for k, v := range niriTransforms {
		if fromNiriTransform(v) != k {
			t.Errorf("round trip of %s", k)
		}
	}
}
