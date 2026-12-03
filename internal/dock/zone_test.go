package dock

import "testing"

// The zone matches shell/Dock.qml: margin s2 (8 at the default spacing
// unit 4) plus the cell and the strip's padding (48 px icons: pad 8,
// cell 64, strip 4 on each side).
func TestZone(t *testing.T) {
	s := Defaults()
	if z := Zone(s, 4); z != 8+64+8 {
		t.Errorf("default zone %d", z)
	}
	s.IconSize = 72
	if z := Zone(s, 4); z != 8+72+2*12+8 {
		t.Errorf("72 px zone %d", z)
	}
	s.Visibility = AutoHide
	if z := Zone(s, 4); z != 0 {
		t.Errorf("auto hide reserves %d", z)
	}
}

func TestOnOutput(t *testing.T) {
	outs := []string{"eDP-1", "DP-2"}
	s := Defaults()
	if !OnOutput(s, "DP-2", outs) {
		t.Error("every display")
	}
	s.Display = "DP-2"
	if OnOutput(s, "eDP-1", outs) || !OnOutput(s, "DP-2", outs) {
		t.Error("chosen display")
	}
	s.Display = "HDMI-A-1"
	if !OnOutput(s, "eDP-1", outs) || OnOutput(s, "DP-2", outs) {
		t.Error("chosen display missing: the first one")
	}
}
