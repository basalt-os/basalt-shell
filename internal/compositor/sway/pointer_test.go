package sway

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// A laptop as sway 1.11 reports it: the touchpad, the touchpad's own
// pointer interface (same ids), a USB mouse, the keyboard interface of the
// same mouse that libinput also lists as a pointer (no acceleration), the
// daemon's virtual pointer and a keyboard.
const laptopInputs = `[
 {"identifier":"2362:597:UNIW0001:00_093A:0255_Touchpad","name":"UNIW0001:00 093A:0255 Touchpad","type":"touchpad","vendor":2362,"product":597,
  "libinput":{"send_events":"enabled","tap":"enabled","accel_speed":0.0,"accel_profile":"adaptive","natural_scroll":"enabled","left_handed":"disabled","click_method":"button_areas","scroll_method":"two_finger","dwt":"enabled"}},
 {"identifier":"2362:597:UNIW0001:00_093A:0255_Mouse","name":"UNIW0001:00 093A:0255 Mouse","type":"pointer","vendor":2362,"product":597,
  "libinput":{"send_events":"enabled","accel_speed":0.0,"accel_profile":"adaptive","natural_scroll":"disabled","left_handed":"disabled","scroll_method":"none"}},
 {"identifier":"1241:41568:E-Signal_USB_Gaming_Mouse_Keyboard","name":"E-Signal USB Gaming Mouse Keyboard","type":"pointer","vendor":1241,"product":41568,
  "libinput":{"send_events":"enabled","natural_scroll":"disabled"}},
 {"identifier":"1241:41568:E-Signal_USB_Gaming_Mouse","name":"E-Signal USB Gaming Mouse","type":"pointer","vendor":1241,"product":41568,
  "libinput":{"send_events":"enabled","accel_speed":-0.25,"accel_profile":"flat","natural_scroll":"disabled","left_handed":"enabled"}},
 {"identifier":"0:0:wlr_virtual_pointer_v1","name":"wlr_virtual_pointer_v1","type":"pointer","vendor":0,"product":0,"libinput":{}},
 {"identifier":"1:1:AT_Translated_Set_2_keyboard","name":"AT Translated Set 2 keyboard","type":"keyboard"}
]`

func TestPointerDevices(t *testing.T) {
	var list []pointerInput
	if err := json.Unmarshal([]byte(laptopInputs), &list); err != nil {
		t.Fatal(err)
	}
	got := pointerDevices(list)
	if len(got) != 4 {
		t.Fatalf("devices %d: %+v", len(got), got)
	}
	tp := got[0]
	if tp.Kind != "touchpad" || tp.Tap == nil || !*tp.Tap || tp.DWT == nil || tp.ScrollMethod != "two_finger" || tp.ClickMethod != "button_areas" ||
		tp.SendEvents != "enabled" || tp.Vendor != 2362 || tp.Speed == nil || *tp.Speed != 0 {
		t.Fatalf("touchpad %+v", tp)
	}
	kbdPointer := got[2]
	if kbdPointer.Kind != "mouse" || kbdPointer.Speed != nil || kbdPointer.Tap != nil {
		t.Fatalf("keyboard interface %+v", kbdPointer)
	}
	m := got[3]
	if m.Kind != "mouse" || m.Speed == nil || *m.Speed != -0.25 || m.AccelProfile != "flat" || m.LeftHanded == nil || !*m.LeftHanded || m.Tap != nil {
		t.Fatalf("mouse %+v", m)
	}
}

func TestPointerCommands(t *testing.T) {
	yes, no := true, false
	sp, ms := 0.3333333, -1.0
	cmds, err := pointerCommands(compositor.PointerConfig{
		Touchpad: compositor.TouchpadConfig{Events: "disabled_on_external_mouse", Tap: &yes, NaturalScroll: &no, Speed: &sp, DWT: &yes, ScrollMethod: "edge", ClickMethod: "clickfinger"},
		Mouse:    compositor.MouseConfig{NaturalScroll: &no, Speed: &ms, AccelProfile: "flat", LeftHanded: &yes},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"input type:touchpad tap enabled", "input type:touchpad natural_scroll disabled", "input type:touchpad pointer_accel 0.333",
		"input type:touchpad dwt enabled", "input type:touchpad scroll_method edge", "input type:touchpad click_method clickfinger",
		"input type:pointer natural_scroll disabled", "input type:pointer pointer_accel -1", "input type:pointer accel_profile flat",
		"input type:pointer left_handed enabled", "input type:touchpad events disabled_on_external_mouse",
	}
	if !reflect.DeepEqual(cmds, want) {
		t.Fatalf("commands\n%s", strings.Join(cmds, "\n"))
	}
	// Nothing set: nothing sent (the devices keep their defaults).
	if cmds, _ := pointerCommands(compositor.PointerConfig{}); len(cmds) != 0 {
		t.Fatalf("empty config sent %v", cmds)
	}
	big := 2.0
	for _, bad := range []compositor.PointerConfig{
		{Touchpad: compositor.TouchpadConfig{Events: "enabled; exec rm -rf ~"}},
		{Touchpad: compositor.TouchpadConfig{ScrollMethod: "on_button_down"}},
		{Touchpad: compositor.TouchpadConfig{ClickMethod: "none,exec x"}},
		{Mouse: compositor.MouseConfig{AccelProfile: "custom"}},
		{Mouse: compositor.MouseConfig{Speed: &big}},
	} {
		if _, err := pointerCommands(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestPointerEvent(t *testing.T) {
	for body, want := range map[string]bool{
		`{"change":"added","input":{"identifier":"1:2:Mouse","type":"pointer"}}`:                  true,
		`{"change":"removed","input":{"identifier":"1:2:Touchpad","type":"touchpad"}}`:            true,
		`{"change":"libinput_config","input":{"identifier":"1:2:Touchpad","type":"touchpad"}}`:    true,
		`{"change":"added","input":{"identifier":"0:0:wlr_virtual_pointer_v1","type":"pointer"}}`: false,
		`{"change":"xkb_layout","input":{"identifier":"1:1:AT","type":"keyboard"}}`:               false,
		`{"change":"added","input":{"identifier":"1:1:AT","type":"keyboard"}}`:                    false,
		`not json`: false,
	} {
		if got := pointerEvent([]byte(body)); got != want {
			t.Errorf("%s: %v", body, got)
		}
	}
}
