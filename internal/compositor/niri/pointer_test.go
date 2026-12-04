package niri

import (
	"bufio"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// A laptop's /proc/bus/input/devices (trimmed): a touchpad, its own
// pointer interface, a USB mouse, the mouse's joystick interface, a
// virtual pointer and a keyboard.
const procDevices = `I: Bus=0018 Vendor=093a Product=0255 Version=0100
N: Name="ACME0001:00 093A:0255 Mouse"
B: PROP=0
B: EV=17
B: KEY=30000 0 0 0 0
B: REL=3

I: Bus=0018 Vendor=093a Product=0255 Version=0100
N: Name="ACME0001:00 093A:0255 Touchpad"
B: PROP=5
B: EV=1b
B: KEY=e520 30000 0 0 0 0
B: ABS=2e0800000000003

I: Bus=0003 Vendor=04d9 Product=a260 Version=0110
N: Name="Example USB Mouse"
B: PROP=0
B: EV=17
B: KEY=1f0000 0 0 0 0
B: REL=1943

I: Bus=0003 Vendor=04d9 Product=a260 Version=0110
N: Name="Example USB Mouse"
B: PROP=0
B: EV=9
B: ABS=3

I: Bus=0006 Vendor=0000 Product=0000 Version=0000
N: Name="some pointer"
B: PROP=0
B: EV=17
B: KEY=1f0000 0 0 0 0
B: REL=3

I: Bus=0011 Vendor=0001 Product=0001 Version=ab83
N: Name="AT Translated Set 2 keyboard"
B: PROP=0
B: EV=120013
B: KEY=402000000 3803078f800d001 feffffdfffefffff fffffffffffffffe
`

func TestKernelPointers(t *testing.T) {
	got := KernelPointers(bufio.NewScanner(strings.NewReader(procDevices)))
	if len(got) != 3 {
		t.Fatalf("devices %+v", got)
	}
	if got[0].Kind != "mouse" || got[1].Kind != "touchpad" || got[2].Kind != "mouse" || got[2].Name != "Example USB Mouse" {
		t.Fatalf("kinds %+v", got)
	}
	if got[1].Vendor != 0x093a || got[1].Product != 0x0255 || got[2].Vendor != 0x04d9 {
		t.Fatalf("ids %+v", got)
	}
}

func TestPointerKDL(t *testing.T) {
	no, yes := false, true
	sp := -0.5
	body, err := PointerKDL(compositor.PointerConfig{
		Touchpad: compositor.TouchpadConfig{Events: "disabled", Tap: &no, NaturalScroll: &yes, Speed: &sp, ScrollMethod: "two_finger", ClickMethod: "clickfinger"},
		Mouse:    compositor.MouseConfig{AccelProfile: "flat", LeftHanded: &yes},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"touchpad {", "        off\n", "tap false", "natural-scroll\n", "accel-speed -0.5", `scroll-method "two-finger"`,
		`click-method "clickfinger"`, "mouse {", `accel-profile "flat"`, "left-handed\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	on, _ := PointerKDL(compositor.PointerConfig{Touchpad: compositor.TouchpadConfig{Events: "disabled_on_external_mouse"}})
	if !strings.Contains(on, "disabled-on-external-mouse") || strings.Contains(on, "mouse {") {
		t.Fatalf("external mouse:\n%s", on)
	}
	empty, _ := PointerKDL(compositor.PointerConfig{Touchpad: compositor.TouchpadConfig{Events: "enabled"}})
	if strings.Contains(empty, "input") {
		t.Fatalf("nothing to set wrote:\n%s", empty)
	}
	if _, err := PointerKDL(compositor.PointerConfig{Mouse: compositor.MouseConfig{AccelProfile: "\"}\nbinds {"}}); err == nil {
		t.Fatal("accepted a profile that ends the string")
	}
}
