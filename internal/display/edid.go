package display

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// DRMDir is where the kernel lists display connectors (tests replace it).
var DRMDir = "/sys/class/drm"

var edidHeader = []byte{0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0}

// EDIDSize reads the physical size of a display, in millimeters, from its
// EDID: the first detailed timing descriptor (millimeters), else the basic
// size fields (centimeters). Zero when the EDID does not say.
func EDIDSize(edid []byte) (w, h int) {
	if len(edid) < 128 || !bytes.Equal(edid[:8], edidHeader) {
		return 0, 0
	}
	// The first detailed timing descriptor (bytes 54..71); a pixel clock
	// of zero marks a display descriptor instead.
	if edid[54] != 0 || edid[55] != 0 {
		w = int(edid[66]) | int(edid[68]>>4)<<8
		h = int(edid[67]) | int(edid[68]&0x0f)<<8
		if w > 0 && h > 0 {
			return w, h
		}
	}
	// Bytes 21 and 22: the maximum image size in cm; one of them zero
	// means an aspect ratio, not a size.
	if edid[21] > 0 && edid[22] > 0 {
		return int(edid[21]) * 10, int(edid[22]) * 10
	}
	return 0, 0
}

// PhysicalSize reads the size of the display on a connector (eDP-1,
// DP-2) from /sys/class/drm/card*-<connector>/edid.
func PhysicalSize(connector string) (w, h int) {
	if connector == "" || strings.ContainsAny(connector, "/*?[") {
		return 0, 0
	}
	matches, _ := filepath.Glob(filepath.Join(DRMDir, "card*-"+connector, "edid"))
	for _, p := range matches {
		// With two GPUs both may have a connector of that name: the
		// connected one.
		if st, err := os.ReadFile(filepath.Join(filepath.Dir(p), "status")); err == nil && strings.TrimSpace(string(st)) != "connected" {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		if w, h := EDIDSize(b); w > 0 {
			return w, h
		}
	}
	return 0, 0
}
