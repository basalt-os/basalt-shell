package niri

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Settings, Displays on niri: the Outputs request lists every connected
// output with its identity, physical size and modes; the Output request
// changes one setting of one output at a time, at once and until niri's
// own configuration for that output changes (niri msg output). The shell
// keeps the person's choices itself and applies them again when the
// session starts and when a monitor is connected; niri's own output
// blocks in its config stay the person's.

// niriTransforms maps sway's words (the shell's) to niri_ipc's Transform
// (niri 26.04 answers "Normal", "90", "Flipped90"; "_90" is refused).
var niriTransforms = map[string]string{
	"normal": "Normal", "90": "90", "180": "180", "270": "270",
	"flipped": "Flipped", "flipped-90": "Flipped90", "flipped-180": "Flipped180", "flipped-270": "Flipped270",
}

// fromNiriTransform reads a transform as niri reports it.
func fromNiriTransform(t string) string {
	for k, v := range niriTransforms {
		if v == t {
			return k
		}
	}
	return "normal"
}

// rawOutput is one entry of niri's Outputs reply.
type rawOutput struct {
	Name         string  `json:"name"`
	Make         string  `json:"make"`
	Model        string  `json:"model"`
	Serial       *string `json:"serial"`
	PhysicalSize *[2]int `json:"physical_size"`
	Modes        []struct {
		Width       int  `json:"width"`
		Height      int  `json:"height"`
		RefreshRate int  `json:"refresh_rate"`
		IsPreferred bool `json:"is_preferred"`
	} `json:"modes"`
	CurrentMode *int `json:"current_mode"`
	Logical     *struct {
		X         int     `json:"x"`
		Y         int     `json:"y"`
		Width     int     `json:"width"`
		Height    int     `json:"height"`
		Scale     float64 `json:"scale"`
		Transform string  `json:"transform"`
	} `json:"logical"`
}

func (o rawOutput) toDisplay() compositor.Display {
	d := compositor.Display{Name: o.Name, Make: o.Make, Model: o.Model, Scale: 1, Transform: "normal", Modes: []compositor.DisplayMode{}}
	if o.Serial != nil {
		d.Serial = *o.Serial
	}
	if o.PhysicalSize != nil {
		d.PhysWidth, d.PhysHeight = o.PhysicalSize[0], o.PhysicalSize[1]
	}
	for _, m := range o.Modes {
		d.Modes = append(d.Modes, compositor.DisplayMode{Width: m.Width, Height: m.Height, Refresh: m.RefreshRate, Preferred: m.IsPreferred})
	}
	if o.CurrentMode != nil && *o.CurrentMode >= 0 && *o.CurrentMode < len(d.Modes) {
		d.Mode = d.Modes[*o.CurrentMode]
		d.Mode.Preferred = false
	}
	if l := o.Logical; l != nil {
		d.Enabled = true
		d.X, d.Y, d.Width, d.Height = l.X, l.Y, l.Width, l.Height
		if l.Scale > 0 {
			d.Scale = l.Scale
		}
		d.Transform = fromNiriTransform(l.Transform)
	}
	return d
}

// Displays lists the connected outputs, enabled or not.
func (a *Adapter) Displays(context.Context) ([]compositor.Display, error) {
	var r struct {
		Outputs map[string]rawOutput `json:"Outputs"`
	}
	if err := a.request("Outputs", &r); err != nil {
		return nil, err
	}
	var focused string
	var fo struct {
		FocusedOutput *struct {
			Name string `json:"name"`
		} `json:"FocusedOutput"`
	}
	if a.request("FocusedOutput", &fo) == nil && fo.FocusedOutput != nil {
		focused = fo.FocusedOutput.Name
	}
	out := []compositor.Display{}
	for name, o := range r.Outputs {
		if o.Name == "" {
			o.Name = name
		}
		d := o.toDisplay()
		d.Focused = d.Name == focused
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// outputActions are the Output requests for one display, in order.
func outputActions(c compositor.DisplayConfig) ([]any, error) {
	if !c.Enabled {
		return []any{"Off"}, nil
	}
	acts := []any{"On"}
	if c.Mode != nil {
		if c.Mode.Width <= 0 || c.Mode.Height <= 0 || c.Mode.Width > 65535 || c.Mode.Height > 65535 {
			return nil, fmt.Errorf("niri: invalid mode %dx%d", c.Mode.Width, c.Mode.Height)
		}
		spec := map[string]any{"width": c.Mode.Width, "height": c.Mode.Height}
		if c.Mode.Refresh > 0 {
			spec["refresh"] = float64(c.Mode.Refresh) / 1000
		}
		acts = append(acts, map[string]any{"Mode": map[string]any{"mode": map[string]any{"Specific": spec}}})
	}
	if c.Scale > 0 {
		acts = append(acts, map[string]any{"Scale": map[string]any{"scale": map[string]any{"Specific": c.Scale}}})
	}
	if c.Transform != "" {
		t, ok := niriTransforms[c.Transform]
		if !ok {
			return nil, fmt.Errorf("niri: unknown transform %q", c.Transform)
		}
		acts = append(acts, map[string]any{"Transform": map[string]any{"transform": t}})
	}
	if c.Position != nil {
		acts = append(acts, map[string]any{"Position": map[string]any{"position": map[string]any{"Specific": map[string]any{"x": c.Position.X, "y": c.Position.Y}}}})
	}
	return acts, nil
}

// outputRequest sends one Output request and reads niri's answer.
func (a *Adapter) outputRequest(name string, action any) error {
	var reply struct {
		OutputConfigChanged json.RawMessage `json:"OutputConfigChanged"`
	}
	if err := a.request(map[string]any{"Output": map[string]any{"output": name, "action": action}}, &reply); err != nil {
		return err
	}
	var res string
	if json.Unmarshal(reply.OutputConfigChanged, &res) == nil && res == "OutputWasMissing" {
		return fmt.Errorf("niri: the output %s is not connected", name)
	}
	return nil
}

// ConfigureDisplays applies the configs: enabling displays first.
func (a *Adapter) ConfigureDisplays(_ context.Context, cfgs []compositor.DisplayConfig) error {
	ordered := make([]compositor.DisplayConfig, 0, len(cfgs))
	for _, c := range cfgs {
		if c.Enabled {
			ordered = append(ordered, c)
		}
	}
	for _, c := range cfgs {
		if !c.Enabled {
			ordered = append(ordered, c)
		}
	}
	var errs []error
	for _, c := range ordered {
		acts, err := outputActions(c)
		if err != nil {
			return err
		}
		for _, act := range acts {
			if err := a.outputRequest(c.Name, act); err != nil {
				errs = append(errs, err)
				break
			}
		}
	}
	return errors.Join(errs...)
}
