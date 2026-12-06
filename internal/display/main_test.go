package display

import (
	"reflect"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// The owner's desk: the compositor lists the HDMI ultrawide first, the
// laptop's panel second.
func desk() []Candidate {
	return []Candidate{
		{Key: "LG Electronics LG ULTRAWIDE 0x01010101", Name: "HDMI-A-1", Enabled: true, PhysW: 800, PhysH: 340, W: 2560, H: 1080, X: 1707},
		{Key: "BOE NE160QDM-NZ1 Unknown", Name: "eDP-1", Enabled: true, Internal: true, PhysW: 345, PhysH: 215, W: 1707, H: 1067},
	}
}

func TestChooseMainLevels(t *testing.T) {
	cs := desk()
	// 2. No choice: the built-in panel, although the monitor is larger
	// and listed first.
	if got := ChooseMain(cs, ""); got != "BOE NE160QDM-NZ1 Unknown" {
		t.Fatalf("no choice: %q", got)
	}
	// 1. The person's choice wins.
	if got := ChooseMain(cs, "LG Electronics LG ULTRAWIDE 0x01010101"); got != "LG Electronics LG ULTRAWIDE 0x01010101" {
		t.Fatalf("chosen: %q", got)
	}
	// A choice of a display not in use, or not connected, falls back.
	if got := ChooseMain(cs, "Dell Inc. DELL U2720Q ABC123"); got != "BOE NE160QDM-NZ1 Unknown" {
		t.Fatalf("chosen but gone: %q", got)
	}
	// 3. The panel off (a laptop with the lid closed): the largest display
	// in use.
	off := desk()
	off[1].Enabled = false
	if got := ChooseMain(off, ""); got != "LG Electronics LG ULTRAWIDE 0x01010101" {
		t.Fatalf("panel off: %q", got)
	}
	if got := ChooseMain(off, "BOE NE160QDM-NZ1 Unknown"); got != "LG Electronics LG ULTRAWIDE 0x01010101" {
		t.Fatalf("chosen panel off: %q", got)
	}
	// A desktop with two monitors: the largest, the same as before.
	two := []Candidate{
		{Key: "Dell Inc. DELL P2419H A", Name: "DP-1", Enabled: true, PhysW: 527, PhysH: 296, W: 1920, H: 1080},
		{Key: "Dell Inc. DELL U2720Q B", Name: "DP-2", Enabled: true, PhysW: 597, PhysH: 336, W: 2560, H: 1440, X: 1920},
	}
	if got := ChooseMain(two, ""); got != "Dell Inc. DELL U2720Q B" {
		t.Fatalf("desktop: %q", got)
	}
	if got := ChooseMain(nil, ""); got != "" {
		t.Fatalf("none: %q", got)
	}
}

func TestOrder(t *testing.T) {
	// Internal first, then the monitor, although the compositor lists
	// the monitor first.
	cs := desk()
	if got := Order(cs, ChooseMain(cs, "")); !reflect.DeepEqual(got, []string{"BOE NE160QDM-NZ1 Unknown", "LG Electronics LG ULTRAWIDE 0x01010101"}) {
		t.Fatalf("laptop: %v", got)
	}
	// The person's choice first.
	if got := Order(cs, ChooseMain(cs, "LG Electronics LG ULTRAWIDE 0x01010101")); got[0] != "LG Electronics LG ULTRAWIDE 0x01010101" {
		t.Fatalf("chosen: %v", got)
	}
	// The rest left to right, then top to bottom, then by name; the
	// displays not in use last; the same input gives the same order.
	many := []Candidate{
		{Key: "c", Name: "DP-3", Enabled: true, X: 3840},
		{Key: "off", Name: "DP-9", Enabled: false},
		{Key: "b", Name: "DP-2", Enabled: true, X: 1920, Y: 0},
		{Key: "below", Name: "DP-4", Enabled: true, X: 1920, Y: 1080},
		{Key: "main", Name: "eDP-1", Enabled: true, Internal: true, X: 0},
		{Key: "tie2", Name: "HDMI-A-2", Enabled: true, X: 5760},
		{Key: "tie1", Name: "HDMI-A-1", Enabled: true, X: 5760},
	}
	want := []string{"main", "b", "below", "c", "tie1", "tie2", "off"}
	for i := 0; i < 3; i++ {
		if got := Order(many, ChooseMain(many, "")); !reflect.DeepEqual(got, want) {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
	// A desktop with two external monitors: the larger is 1, the other 2.
	two := []Candidate{
		{Key: "big", Name: "DP-2", Enabled: true, PhysW: 597, PhysH: 336, X: 1920},
		{Key: "small", Name: "DP-1", Enabled: true, PhysW: 527, PhysH: 296},
	}
	if n := Numbers(Order(two, ChooseMain(two, ""))); n["big"] != 1 || n["small"] != 2 {
		t.Fatalf("desktop numbers %v", n)
	}
}

// The compositor's displays: identity keys, the built-in panel from the
// connector (display.Internal), the logical size from the mode.
func TestCandidatesOfAndLayout(t *testing.T) {
	m := compositor.DisplayMode{Width: 2560, Height: 1600, Refresh: 165000}
	ds := []compositor.Display{
		{Name: "HDMI-A-1", Make: "LG Electronics", Model: "LG ULTRAWIDE", Serial: "0x01010101", Enabled: true, Scale: 1, Transform: "normal",
			Mode: compositor.DisplayMode{Width: 2560, Height: 1080}, X: 1707},
		{Name: "eDP-1", Make: "BOE", Model: "NE160QDM-NZ1", Enabled: true, Scale: 1.5, Transform: "normal", Mode: m},
	}
	cs := CandidatesOf(ds)
	if !cs[1].Internal || cs[0].Internal || cs[1].W != 1706 {
		t.Fatalf("candidates %+v", cs)
	}
	if got := ChooseMain(cs, ""); got != "BOE NE160QDM-NZ1 Unknown" {
		t.Fatalf("main %q", got)
	}
	l := LayoutOf(ds)
	conn := map[string]string{}
	for _, c := range cs {
		conn[c.Key] = c.Name
	}
	name := func(k string) string { return conn[k] }
	none := func(string) (int, int) { return 0, 0 }
	if got := MainOfLayout(l, name, none); got != "BOE NE160QDM-NZ1 Unknown" {
		t.Fatalf("layout main %q", got)
	}
	l.Main = "LG Electronics LG ULTRAWIDE 0x01010101"
	if got := MainOfLayout(l, name, none); got != l.Main {
		t.Fatalf("layout chosen %q", got)
	}
}

// A kept choice that is not one of the layout's displays is dropped.
func TestLoadDropsUnknownMain(t *testing.T) {
	dir := t.TempDir()
	p := Path(dir)
	f := File{Layouts: []Layout{{Displays: []Saved{{Key: "A", Enabled: true, Scale: 1, Transform: "normal"}}, Main: "B"}}}
	if err := Save(p, f); err != nil {
		t.Fatal(err)
	}
	got, problems, err := Load(p)
	if err != nil || len(problems) != 1 || len(got.Layouts) != 1 || got.Layouts[0].Main != "" {
		t.Fatalf("%+v %v %v", got, problems, err)
	}
	f.Layouts[0].Main = "A"
	_ = Save(p, f)
	got, problems, _ = Load(p)
	if len(problems) != 0 || got.Layouts[0].Main != "A" {
		t.Fatalf("kept main: %+v %v", got, problems)
	}
}
