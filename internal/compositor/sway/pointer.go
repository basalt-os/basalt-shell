package sway

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Mouse and touchpad (Settings, Mouse and touchpad; quick settings'
// touchpad tile). The settings go to sway as input commands on the device
// types (type:touchpad, type:pointer) over IPC: sway keeps them for the
// running session and applies them to devices plugged in later, and the
// person's own config is never written. The daemon applies them again
// when a session starts.

// pointerInput is the part of GET_INPUTS read for pointing devices.
type pointerInput struct {
	Identifier string `json:"identifier"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Vendor     int    `json:"vendor"`
	Product    int    `json:"product"`
	// Libinput holds what the device supports: sway reports a key only
	// when libinput says the device has the setting.
	Libinput map[string]json.RawMessage `json:"libinput"`
}

// virtualPointer: a client's pointer (the daemon's own for agents, a
// remote desktop's), which is not a device of the person.
func virtualPointer(in pointerInput) bool {
	s := strings.ToLower(in.Identifier + " " + in.Name)
	return strings.Contains(s, "virtual")
}

func (in pointerInput) str(key string) (string, bool) {
	raw, ok := in.Libinput[key]
	if !ok {
		return "", false
	}
	var v string
	if json.Unmarshal(raw, &v) != nil {
		return "", false
	}
	return v, true
}

func (in pointerInput) flag(key string) *bool {
	v, ok := in.str(key)
	if !ok {
		return nil
	}
	b := v == "enabled"
	return &b
}

func (in pointerInput) num(key string) *float64 {
	raw, ok := in.Libinput[key]
	if !ok {
		return nil
	}
	var v float64
	if json.Unmarshal(raw, &v) != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

// pointerDevices turns GET_INPUTS into the shell's devices: touchpads and
// the other relative pointers, without virtual ones and without the
// tablets and touchscreens libinput also calls pointers in other types.
func pointerDevices(list []pointerInput) []compositor.InputDevice {
	out := []compositor.InputDevice{}
	for _, in := range list {
		var kind string
		switch in.Type {
		case "touchpad":
			kind = "touchpad"
		case "pointer":
			kind = "mouse"
		default:
			continue
		}
		if virtualPointer(in) {
			continue
		}
		d := compositor.InputDevice{ID: in.Identifier, Name: in.Name, Kind: kind, Vendor: in.Vendor, Product: in.Product}
		d.SendEvents, _ = in.str("send_events")
		d.NaturalScroll = in.flag("natural_scroll")
		d.Speed = in.num("accel_speed")
		d.AccelProfile, _ = in.str("accel_profile")
		d.LeftHanded = in.flag("left_handed")
		if kind == "touchpad" {
			d.Tap = in.flag("tap")
			d.DWT = in.flag("dwt")
			d.ScrollMethod, _ = in.str("scroll_method")
			d.ClickMethod, _ = in.str("click_method")
		}
		out = append(out, d)
	}
	return out
}

// PointerDevices lists the seat's touchpads and mice with what they
// support and use now.
func (a *Adapter) PointerDevices(context.Context) (compositor.PointerInfo, error) {
	var list []pointerInput
	if err := a.do(msgGetInputs, nil, &list); err != nil {
		return compositor.PointerInfo{}, err
	}
	return compositor.PointerInfo{Devices: pointerDevices(list), Detailed: true}, nil
}

func onOff(b bool) string {
	if b {
		return "enabled"
	}
	return "disabled"
}

// speedArg is a pointer speed for sway (-1 to 1, three decimals).
func speedArg(v float64) (string, error) {
	if math.IsNaN(v) || v < -1 || v > 1 {
		return "", fmt.Errorf("sway: pointer speed %v out of range", v)
	}
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64), nil
}

// pointerCommands are the input commands for a configuration. Every value
// is one of a closed set (or a number in range), so nothing the person
// types reaches sway's command parser.
func pointerCommands(cfg compositor.PointerConfig) ([]string, error) {
	var out []string
	const tp, ms = "input type:touchpad ", "input type:pointer "
	t, m := cfg.Touchpad, cfg.Mouse
	switch t.Events {
	case "", "enabled", "disabled", "disabled_on_external_mouse":
	default:
		return nil, fmt.Errorf("sway: touchpad events %q", t.Events)
	}
	if t.Tap != nil {
		out = append(out, tp+"tap "+onOff(*t.Tap))
	}
	if t.NaturalScroll != nil {
		out = append(out, tp+"natural_scroll "+onOff(*t.NaturalScroll))
	}
	if t.Speed != nil {
		s, err := speedArg(*t.Speed)
		if err != nil {
			return nil, err
		}
		out = append(out, tp+"pointer_accel "+s)
	}
	if t.DWT != nil {
		out = append(out, tp+"dwt "+onOff(*t.DWT))
	}
	switch t.ScrollMethod {
	case "":
	case "two_finger", "edge":
		out = append(out, tp+"scroll_method "+t.ScrollMethod)
	default:
		return nil, fmt.Errorf("sway: scroll method %q", t.ScrollMethod)
	}
	switch t.ClickMethod {
	case "":
	case "button_areas", "clickfinger":
		out = append(out, tp+"click_method "+t.ClickMethod)
	default:
		return nil, fmt.Errorf("sway: click method %q", t.ClickMethod)
	}
	if m.NaturalScroll != nil {
		out = append(out, ms+"natural_scroll "+onOff(*m.NaturalScroll))
	}
	if m.Speed != nil {
		s, err := speedArg(*m.Speed)
		if err != nil {
			return nil, err
		}
		out = append(out, ms+"pointer_accel "+s)
	}
	switch m.AccelProfile {
	case "":
	case "flat", "adaptive":
		out = append(out, ms+"accel_profile "+m.AccelProfile)
	default:
		return nil, fmt.Errorf("sway: acceleration profile %q", m.AccelProfile)
	}
	if m.LeftHanded != nil {
		out = append(out, ms+"left_handed "+onOff(*m.LeftHanded))
	}
	// Whether the touchpad is on goes last: the other settings reach it
	// even while it is off, and turning it on is the final step.
	if t.Events != "" {
		out = append(out, tp+"events "+t.Events)
	}
	return out, nil
}

// SetPointer sets every touchpad and every other pointer of the seat.
// sway keeps these for devices plugged in later. A command sway refuses
// (a setting no device of that type supports) does not stop the others;
// the first refusal is returned.
func (a *Adapter) SetPointer(_ context.Context, cfg compositor.PointerConfig) error {
	cmds, err := pointerCommands(cfg)
	if err != nil {
		return err
	}
	var first error
	for _, c := range cmds {
		if err := a.run(c); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// pointerEvent reports an input event about a touchpad or a mouse: one
// came or went, or its settings changed (sway's libinput_config).
func pointerEvent(body []byte) bool {
	var ev struct {
		Change string       `json:"change"`
		Input  pointerInput `json:"input"`
	}
	if json.Unmarshal(body, &ev) != nil || (ev.Input.Type != "touchpad" && ev.Input.Type != "pointer") || virtualPointer(ev.Input) {
		return false
	}
	switch ev.Change {
	case "added", "removed", "libinput_config":
		return true
	}
	return false
}
