// Package pointer is the person's mouse and touchpad (Settings, Mouse and
// touchpad; quick settings' touchpad tile; the touchpad keys): the
// settings kept in ~/.config/basalt/pointer.json (written only by the
// daemon), their checks, and the rules that keep a way back when the
// touchpad is off. The compositor adapters turn the result into sway's
// input commands or niri's managed include (internal/compositor).
package pointer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// FileName is the settings file in $XDG_CONFIG_HOME/basalt.
const FileName = "pointer.json"

// Path is the settings file under configDir (~/.config).
func Path(configDir string) string { return filepath.Join(configDir, "basalt", FileName) }

// Touchpad is the person's touchpad. Nil and empty fields leave the
// device's own default (the shipped compositor configs turn on tap to
// click, natural scrolling and disable while typing).
type Touchpad struct {
	// Off: the person turned the touchpad off.
	Off bool `json:"off"`
	// OffWithMouse: off while a mouse is connected (libinput's
	// disabled_on_external_mouse).
	OffWithMouse  bool     `json:"off_with_mouse"`
	Tap           *bool    `json:"tap,omitempty"`
	NaturalScroll *bool    `json:"natural_scroll,omitempty"`
	Speed         *float64 `json:"speed,omitempty"`
	DWT           *bool    `json:"dwt,omitempty"`
	ScrollMethod  string   `json:"scroll_method,omitempty"`
	ClickMethod   string   `json:"click_method,omitempty"`
}

// Mouse is every other pointing device (mice, trackballs, trackpoints).
type Mouse struct {
	NaturalScroll *bool    `json:"natural_scroll,omitempty"`
	Speed         *float64 `json:"speed,omitempty"`
	AccelProfile  string   `json:"accel_profile,omitempty"`
	LeftHanded    *bool    `json:"left_handed,omitempty"`
}

// Settings are the person's mouse and touchpad settings.
type Settings struct {
	Version  int      `json:"version"`
	Touchpad Touchpad `json:"touchpad"`
	Mouse    Mouse    `json:"mouse"`
}

func checkSpeed(v *float64) error {
	if v != nil && (math.IsNaN(*v) || *v < -1 || *v > 1) {
		return errors.New("the pointer speed is a number from -1 to 1")
	}
	return nil
}

// Validate refuses values the compositors do not have.
func (s Settings) Validate() error {
	if err := checkSpeed(s.Touchpad.Speed); err != nil {
		return err
	}
	if err := checkSpeed(s.Mouse.Speed); err != nil {
		return err
	}
	switch s.Touchpad.ScrollMethod {
	case "", "two_finger", "edge":
	default:
		return fmt.Errorf("scroll method must be two_finger or edge, not %q", s.Touchpad.ScrollMethod)
	}
	switch s.Touchpad.ClickMethod {
	case "", "button_areas", "clickfinger":
	default:
		return fmt.Errorf("click method must be button_areas or clickfinger, not %q", s.Touchpad.ClickMethod)
	}
	switch s.Mouse.AccelProfile {
	case "", "flat", "adaptive":
	default:
		return fmt.Errorf("acceleration profile must be flat or adaptive, not %q", s.Mouse.AccelProfile)
	}
	return nil
}

// Merge applies a change from Settings: a JSON object with the fields to
// change ({"touchpad": {"tap": false}}); a field set to null goes back to
// the device's default. Unknown fields are refused, and the result is
// checked.
func (s Settings) Merge(change []byte) (Settings, error) {
	// Deep copy through JSON, so the change never touches s's pointers.
	b, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	var out Settings
	if err := json.Unmarshal(b, &out); err != nil {
		return s, err
	}
	d := json.NewDecoder(bytes.NewReader(change))
	d.DisallowUnknownFields()
	if err := d.Decode(&out); err != nil {
		return s, fmt.Errorf("mouse and touchpad settings: %w", err)
	}
	out.Version = 1
	if err := out.Validate(); err != nil {
		return s, err
	}
	return out, nil
}

// Load reads the settings. A missing file means nothing changed; a file
// that cannot be used is reported and nothing of it applies (the touchpad
// stays on: a broken file must never leave a session without one).
func Load(path string) (Settings, []string, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Settings{Version: 1}, nil, nil
	}
	if err != nil {
		return Settings{Version: 1}, nil, err
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{Version: 1}, []string{fmt.Sprintf("%s: %v (not used)", filepath.Base(path), err)}, nil
	}
	if err := s.Validate(); err != nil {
		return Settings{Version: 1}, []string{fmt.Sprintf("%s: %v (not used)", filepath.Base(path), err)}, nil
	}
	s.Version = 1
	return s, nil, nil
}

// Save writes the settings atomically.
func Save(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	s.Version = 1
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Config is what the compositor gets. keepOn: the touchpad stays on even
// though the person turned it off (the start of a session with no mouse,
// see KeepOnAtStart).
func Config(s Settings, keepOn bool) compositor.PointerConfig {
	ev := "enabled"
	switch {
	case s.Touchpad.Off && !keepOn:
		ev = "disabled"
	case s.Touchpad.OffWithMouse:
		ev = "disabled_on_external_mouse"
	}
	t, m := s.Touchpad, s.Mouse
	return compositor.PointerConfig{
		Touchpad: compositor.TouchpadConfig{Events: ev, Tap: t.Tap, NaturalScroll: t.NaturalScroll, Speed: t.Speed, DWT: t.DWT,
			ScrollMethod: t.ScrollMethod, ClickMethod: t.ClickMethod},
		Mouse: compositor.MouseConfig{NaturalScroll: m.NaturalScroll, Speed: m.Speed, AccelProfile: m.AccelProfile, LeftHanded: m.LeftHanded},
	}
}

// Touchpads counts the touchpads.
func Touchpads(info compositor.PointerInfo) int {
	n := 0
	for _, d := range info.Devices {
		if d.Kind == "touchpad" {
			n++
		}
	}
	return n
}

// ExternalMice counts the pointing devices that keep the person able to
// point while the touchpads are off: mice that are not a touchpad's own
// interface (a touchpad's buttons or trackpoint report the touchpad's
// vendor and product ids). With the compositor's details (sway), a
// pointer without acceleration (the keyboard interface some mice and
// keyboards add, which moves nothing) does not count either.
func ExternalMice(info compositor.PointerInfo) int {
	type id struct{ v, p int }
	pads := map[id]bool{}
	for _, d := range info.Devices {
		if d.Kind == "touchpad" && (d.Vendor != 0 || d.Product != 0) {
			pads[id{d.Vendor, d.Product}] = true
		}
	}
	n := 0
	for _, d := range info.Devices {
		if d.Kind != "mouse" {
			continue
		}
		if (d.Vendor != 0 || d.Product != 0) && pads[id{d.Vendor, d.Product}] {
			continue
		}
		if info.Detailed && d.Speed == nil {
			continue
		}
		n++
	}
	return n
}

// KeepOnAtStart is the start-of-session rule: a touchpad the person turned
// off stays on while there is no mouse, so a session never starts without
// a way to point (a crash, a mouse left elsewhere). The saved choice is
// not changed; turning the touchpad off again in the session applies.
func KeepOnAtStart(s Settings, info compositor.PointerInfo) bool {
	return s.Touchpad.Off && Touchpads(info) > 0 && ExternalMice(info) == 0
}

// TouchpadOn reports whether the touchpads take input now, from the
// compositor's report when it has one, else from the configuration.
func TouchpadOn(cfg compositor.PointerConfig, info compositor.PointerInfo) bool {
	mice := ExternalMice(info)
	for _, d := range info.Devices {
		if d.Kind != "touchpad" || d.SendEvents == "" {
			continue
		}
		return d.SendEvents == "enabled" || (d.SendEvents == "disabled_on_external_mouse" && mice == 0)
	}
	switch cfg.Touchpad.Events {
	case "disabled":
		return false
	case "disabled_on_external_mouse":
		return mice == 0
	}
	return true
}

// Status is the coarse view agents may read: whether there is a
// touchpad and whether it is on. No device names.
type Status struct {
	Touchpad   bool `json:"touchpad"`
	TouchpadOn bool `json:"touchpad_on"`
}
