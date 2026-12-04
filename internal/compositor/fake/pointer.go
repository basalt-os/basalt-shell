package fake

import (
	"context"
	"encoding/json"
	"os"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Pointing devices. The fake starts with a laptop's touchpad and no
// mouse; BASALT_SHELL_FAKE_POINTERS (a JSON list of InputDevice) replaces
// them for the lab. Tests set Pointers directly.

func defaultPointers() []compositor.InputDevice {
	if s := os.Getenv("BASALT_SHELL_FAKE_POINTERS"); s != "" {
		var list []compositor.InputDevice
		if json.Unmarshal([]byte(s), &list) == nil {
			return list
		}
	}
	on, off := true, false
	sp := 0.0
	return []compositor.InputDevice{{ID: "1:2:Example_Touchpad", Name: "Example Touchpad", Kind: "touchpad", Vendor: 1, Product: 2,
		SendEvents: "enabled", Tap: &on, NaturalScroll: &on, Speed: &sp, AccelProfile: "adaptive", LeftHanded: &off, DWT: &on,
		ScrollMethod: "two_finger", ClickMethod: "button_areas"}}
}

// PointerDevices returns the devices, with the last configuration applied.
func (a *Adapter) PointerDevices(context.Context) (compositor.PointerInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Pointers == nil {
		a.Pointers = defaultPointers()
	}
	out := make([]compositor.InputDevice, len(a.Pointers))
	copy(out, a.Pointers)
	return compositor.PointerInfo{Devices: out, Detailed: true}, nil
}

// SetPointer records the configuration and applies it to the devices.
func (a *Adapter) SetPointer(_ context.Context, cfg compositor.PointerConfig) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Pointers == nil {
		a.Pointers = defaultPointers()
	}
	a.PointerCfg = cfg
	a.PointerSets++
	for i := range a.Pointers {
		d := &a.Pointers[i]
		if d.Kind == "touchpad" {
			if cfg.Touchpad.Events != "" {
				d.SendEvents = cfg.Touchpad.Events
			}
			if cfg.Touchpad.Tap != nil && d.Tap != nil {
				v := *cfg.Touchpad.Tap
				d.Tap = &v
			}
		}
	}
	a.Calls = append(a.Calls, "pointer "+cfg.Touchpad.Events)
	return nil
}

// SetPointers replaces the devices (a mouse plugged in or out) and sends
// the event sway would.
func (a *Adapter) SetPointers(list []compositor.InputDevice) {
	a.mu.Lock()
	a.Pointers = list
	a.mu.Unlock()
	a.emit("pointer")
}
