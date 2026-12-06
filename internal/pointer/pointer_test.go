package pointer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

func f(v float64) *float64 { return &v }

// A laptop: its touchpad, the touchpad's own pointer interface (same ids),
// and optionally a USB mouse and a keyboard's pointer interface.
func laptop(mouse bool) compositor.PointerInfo {
	devs := []compositor.InputDevice{
		{Kind: "touchpad", Vendor: 0x93a, Product: 0x255, SendEvents: "enabled", Speed: f(0)},
		{Kind: "mouse", Vendor: 0x93a, Product: 0x255, Speed: f(0)},
		{Kind: "mouse", Vendor: 0x4d9, Product: 0xa261},
	}
	if mouse {
		devs = append(devs, compositor.InputDevice{Kind: "mouse", Vendor: 0x4d9, Product: 0xa260, Speed: f(0)})
	}
	return compositor.PointerInfo{Devices: devs, Detailed: true}
}

func TestExternalMice(t *testing.T) {
	if n := ExternalMice(laptop(false)); n != 0 {
		t.Fatalf("no mouse: %d (the touchpad's own interface or a keyboard's counted)", n)
	}
	if n := ExternalMice(laptop(true)); n != 1 {
		t.Fatalf("one mouse: %d", n)
	}
	// From the kernel's list (niri): no acceleration details, a mouse is a mouse.
	k := compositor.PointerInfo{Devices: []compositor.InputDevice{{Kind: "touchpad", Vendor: 1, Product: 2}, {Kind: "mouse", Vendor: 1, Product: 2}, {Kind: "mouse", Vendor: 3, Product: 4}}}
	if n := ExternalMice(k); n != 1 {
		t.Fatalf("kernel list: %d", n)
	}
}

func TestKeepOnAtStartAndConfig(t *testing.T) {
	off := Settings{Touchpad: Touchpad{Off: true}}
	if !KeepOnAtStart(off, laptop(false)) {
		t.Fatal("a session without a mouse started with the touchpad off")
	}
	if KeepOnAtStart(off, laptop(true)) {
		t.Fatal("kept on although a mouse is there")
	}
	if KeepOnAtStart(Settings{}, laptop(false)) {
		t.Fatal("kept on what was on")
	}
	if KeepOnAtStart(off, compositor.PointerInfo{}) {
		t.Fatal("no touchpad: nothing to keep on")
	}
	if Config(off, true).Touchpad.Events != "enabled" || Config(off, false).Touchpad.Events != "disabled" {
		t.Fatal("off")
	}
	both := Settings{Touchpad: Touchpad{Off: true, OffWithMouse: true}}
	if Config(both, true).Touchpad.Events != "disabled_on_external_mouse" {
		t.Fatal("kept on but still off with a mouse")
	}
	if Config(Settings{}, false).Touchpad.Events != "enabled" {
		t.Fatal("default")
	}
}

func TestTouchpadOn(t *testing.T) {
	info := laptop(false)
	if !TouchpadOn(Config(Settings{}, false), info) {
		t.Fatal("on")
	}
	info.Devices[0].SendEvents = "disabled_on_external_mouse"
	if !TouchpadOn(compositor.PointerConfig{}, info) {
		t.Fatal("off with mouse, no mouse: on")
	}
	info = laptop(true)
	info.Devices[0].SendEvents = "disabled_on_external_mouse"
	if TouchpadOn(compositor.PointerConfig{}, info) {
		t.Fatal("off with mouse, a mouse: off")
	}
	// No report (niri): from the configuration.
	if TouchpadOn(Config(Settings{Touchpad: Touchpad{Off: true}}, false), compositor.PointerInfo{Devices: []compositor.InputDevice{{Kind: "touchpad"}}}) {
		t.Fatal("niri off")
	}
}

func TestMergeValidateLoadSave(t *testing.T) {
	s, err := Settings{}.Merge([]byte(`{"touchpad":{"tap":false,"speed":0.5,"scroll_method":"edge"},"mouse":{"accel_profile":"flat","left_handed":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Touchpad.Tap == nil || *s.Touchpad.Tap || *s.Touchpad.Speed != 0.5 || s.Mouse.AccelProfile != "flat" || !*s.Mouse.LeftHanded {
		t.Fatalf("merge %+v", s)
	}
	// A second change keeps the first; null goes back to the default.
	s2, err := s.Merge([]byte(`{"touchpad":{"off":true,"tap":null}}`))
	if err != nil || !s2.Touchpad.Off || s2.Touchpad.Tap != nil || *s2.Touchpad.Speed != 0.5 || s.Touchpad.Tap == nil {
		t.Fatalf("second merge %+v %v (first %+v)", s2, err, s)
	}
	for _, bad := range []string{`{"touchpad":{"speed":2}}`, `{"touchpad":{"scroll_method":"on_button_down"}}`, `{"touchpad":{"click_method":"x"}}`,
		`{"mouse":{"accel_profile":"custom"}}`, `{"keyboard":{}}`, `{"touchpad":{"tap":"yes"}}`, `[`} {
		if _, err := s.Merge([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	dir := t.TempDir()
	p := Path(dir)
	if got, problems, err := Load(p); err != nil || problems != nil || got.Touchpad.Off {
		t.Fatalf("missing file %+v %v %v", got, problems, err)
	}
	if err := Save(p, s2); err != nil {
		t.Fatal(err)
	}
	back, problems, err := Load(p)
	if err != nil || problems != nil || !back.Touchpad.Off || *back.Touchpad.Speed != 0.5 {
		t.Fatalf("reload %+v %v %v", back, problems, err)
	}
	// A broken file: reported, nothing of it applies (the touchpad on).
	if err := os.WriteFile(p, []byte(`{"touchpad":{"off":true,"speed":9}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	back, problems, _ = Load(p)
	if back.Touchpad.Off || len(problems) != 1 {
		t.Fatalf("broken file %+v %v", back, problems)
	}
	if filepath.Base(p) != FileName {
		t.Fatal(p)
	}
}
