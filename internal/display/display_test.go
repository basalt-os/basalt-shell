package display

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

func mode(w, h, r int) compositor.DisplayMode {
	return compositor.DisplayMode{Width: w, Height: h, Refresh: r}
}

// The default scale rule on real panel and monitor sizes. The first row
// is the case that started the page: a 16-inch 2560x1600 laptop panel,
// which sway starts at scale 1 (its own rule needs 192 ppi).
func TestDefaultScale(t *testing.T) {
	cases := []struct {
		what       string
		w, h       int
		mmW, mmH   int
		internal   bool
		want       float64
		wantPPIMin int
	}{
		{"16in 2560x1600 laptop", 2560, 1600, 345, 215, true, 1.5, 185},
		{"14in 1920x1080 laptop", 1920, 1080, 310, 174, true, 1.25, 150},
		{"12.5in 1920x1080 laptop", 1920, 1080, 276, 155, true, 1.25, 170},
		{"15.6in 1920x1080 laptop", 1920, 1080, 344, 194, true, 1, 135},
		{"13.3in 2560x1600 laptop", 2560, 1600, 286, 179, true, 1.75, 220},
		{"15.6in 3840x2160 laptop", 3840, 2160, 344, 194, true, 2, 280},
		{"27in 3840x2160 monitor", 3840, 2160, 598, 336, false, 1.5, 160},
		{"27in 2560x1440 monitor", 2560, 1440, 598, 336, false, 1, 105},
		{"24in 1920x1080 monitor", 1920, 1080, 531, 299, false, 1, 90},
		{"32in 3840x2160 monitor", 3840, 2160, 708, 398, false, 1.25, 135},
		{"rotated 27in 4K (portrait mode, landscape size)", 2160, 3840, 598, 336, false, 1.5, 160},
		{"unknown size", 2560, 1600, 0, 0, true, 1, 0},
		{"aspect ratio instead of size (16 by 9 cm)", 3840, 2160, 160, 90, false, 1, 0},
		{"aspect ratio in tenths of a mm", 3840, 2160, 1600, 900, false, 1, 0},
		{"size that does not match the pixels' shape", 2560, 1600, 300, 300, true, 1, 0},
		{"tiny 1280x720 panel at a huge density stays readable", 1280, 720, 110, 62, true, 1, 0},
	}
	for _, c := range cases {
		got := DefaultScale(mode(c.w, c.h, 60000), c.mmW, c.mmH, c.internal)
		if got != c.want {
			t.Errorf("%s: DefaultScale = %v, want %v (ppi %d)", c.what, got, c.want, PPI(mode(c.w, c.h, 0), c.mmW, c.mmH))
		}
		if p := PPI(mode(c.w, c.h, 0), c.mmW, c.mmH); c.wantPPIMin > 0 && p < c.wantPPIMin {
			t.Errorf("%s: PPI %d, want at least %d", c.what, p, c.wantPPIMin)
		}
		if w, h := LogicalSize(mode(c.w, c.h, 0), got, "normal"); min(w, h) < 720 && got > 1 {
			t.Errorf("%s: scale %v leaves %dx%d", c.what, got, w, h)
		}
	}
}

func TestScales(t *testing.T) {
	if got := Scales(mode(1920, 1080, 0), 1); !reflect.DeepEqual(got, []float64{1, 1.25, 1.5, 1.75, 2, 2.25}) {
		t.Errorf("1920x1080: %v", got)
	}
	if got := Scales(mode(2560, 1600, 0), 1.5); len(got) != 9 || got[8] != 3 {
		t.Errorf("2560x1600: %v", got)
	}
	// A scale of the person's own (sway.d) is offered too.
	if got := Scales(mode(1920, 1080, 0), 1.2); !reflect.DeepEqual(got, []float64{1, 1.2, 1.25, 1.5, 1.75, 2, 2.25}) {
		t.Errorf("with 1.2: %v", got)
	}
	if got := Scales(mode(1024, 600, 0), 1); !reflect.DeepEqual(got, []float64{1, 1.25}) {
		t.Errorf("1024x600: %v", got)
	}
	for _, s := range []float64{1, 1.25, 1.5, 1.75, 2, 0.5, 4, 1.2} {
		if !ValidScale(s) {
			t.Errorf("ValidScale(%v) = false", s)
		}
	}
	for _, s := range []float64{0, 0.25, 4.5, 1.123456} {
		if ValidScale(s) {
			t.Errorf("ValidScale(%v) = true", s)
		}
	}
}

func TestIdentity(t *testing.T) {
	a := compositor.Display{Name: "DP-1", Make: "Dell Inc.", Model: "DELL U2720Q", Serial: "ABC123"}
	b := compositor.Display{Name: "DP-2", Make: "Acme", Model: "View 24", Serial: ""}
	c := compositor.Display{Name: "DP-3", Make: "Acme", Model: "View 24", Serial: ""}
	h := compositor.Display{Name: "HEADLESS-1", Make: "Unknown", Model: "Unknown", Serial: "Unknown"}
	if ID(a) != "Dell Inc. DELL U2720Q ABC123" || ID(b) != "Acme View 24 Unknown" {
		t.Errorf("ids: %q %q", ID(a), ID(b))
	}
	keys := Keys([]compositor.Display{a, b, c, h})
	want := []string{"Dell Inc. DELL U2720Q ABC123", "Acme View 24 Unknown @DP-2", "Acme View 24 Unknown @DP-3", "Unknown Unknown Unknown @HEADLESS-1"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys: %q", keys)
	}
	if Shared(keys[0]) || !Shared(keys[1]) || !Shared(keys[3]) {
		t.Error("Shared")
	}
	// The same monitor on another connector keeps its key.
	a2 := a
	a2.Name = "HDMI-A-1"
	if Keys([]compositor.Display{a2})[0] != keys[0] {
		t.Error("a monitor's key depends on its connector")
	}
	if !Internal("eDP-1") || !Internal("LVDS-1") || Internal("DP-1") {
		t.Error("Internal")
	}
}

// edid builds a 128-byte EDID with a detailed timing of w by h mm and
// basic size fields of cw by ch cm.
func edid(w, h, cw, ch int) []byte {
	b := make([]byte, 128)
	copy(b, edidHeader)
	b[21], b[22] = byte(cw), byte(ch)
	b[54], b[55] = 0x1a, 0x36 // a pixel clock
	b[66], b[67] = byte(w&0xff), byte(h&0xff)
	b[68] = byte((w>>8)<<4 | (h >> 8))
	return b
}

func TestEDIDSize(t *testing.T) {
	if w, h := EDIDSize(edid(345, 215, 34, 22)); w != 345 || h != 215 {
		t.Errorf("detailed timing: %dx%d", w, h)
	}
	if w, h := EDIDSize(edid(598, 336, 60, 34)); w != 598 || h != 336 {
		t.Errorf("over 255 mm: %dx%d", w, h)
	}
	if w, h := EDIDSize(edid(0, 0, 60, 34)); w != 600 || h != 340 {
		t.Errorf("basic size fields: %dx%d", w, h)
	}
	if w, h := EDIDSize(edid(0, 0, 16, 0)); w != 0 || h != 0 {
		t.Errorf("aspect ratio: %dx%d", w, h)
	}
	if w, _ := EDIDSize([]byte("not an edid")); w != 0 {
		t.Error("garbage")
	}
	dir := t.TempDir()
	old := DRMDir
	DRMDir = dir
	t.Cleanup(func() { DRMDir = old })
	for _, c := range []struct {
		name, status string
		data         []byte
	}{{"card0-DP-1", "disconnected", edid(100, 100, 10, 10)}, {"card1-DP-1", "connected", edid(531, 299, 53, 30)}, {"card1-eDP-1", "connected", edid(345, 215, 34, 22)}} {
		_ = os.MkdirAll(filepath.Join(dir, c.name), 0o755)
		_ = os.WriteFile(filepath.Join(dir, c.name, "status"), []byte(c.status+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, c.name, "edid"), c.data, 0o644)
	}
	if w, h := PhysicalSize("DP-1"); w != 531 || h != 299 {
		t.Errorf("DP-1 on the second GPU: %dx%d", w, h)
	}
	if w, h := PhysicalSize("eDP-1"); w != 345 || h != 215 {
		t.Errorf("eDP-1: %dx%d", w, h)
	}
	if w, _ := PhysicalSize("../x"); w != 0 {
		t.Error("path in a connector name")
	}
}

func TestResolutions(t *testing.T) {
	modes := []compositor.DisplayMode{mode(1920, 1080, 60000), mode(2560, 1600, 60000), mode(2560, 1600, 165000), mode(1280, 800, 60000), mode(2560, 1600, 60000)}
	rs := Resolutions(modes, mode(2560, 1600, 165000))
	if len(rs) != 3 || rs[0].Width != 2560 || !reflect.DeepEqual(rs[0].Refreshes, []int{165000, 60000}) || rs[2].Width != 1280 {
		t.Errorf("%+v", rs)
	}
	if !reflect.DeepEqual(rs[2].Scales, []float64{1, 1.25, 1.5}) || len(rs[0].Scales) != 9 {
		t.Errorf("scales per size: %v %v", rs[0].Scales, rs[2].Scales)
	}
	// A headless output: no list, its current mode.
	if rs := Resolutions(nil, mode(1600, 1000, 0)); len(rs) != 1 || rs[0].Height != 1000 {
		t.Errorf("headless: %+v", rs)
	}
	if ModeString(mode(2560, 1600, 165002)) != "2560x1600@165.002Hz" || ModeString(mode(800, 600, 0)) != "800x600" {
		t.Error("ModeString")
	}
}

func disp(name string, x, y, w, h int) compositor.Display {
	return compositor.Display{Name: name, Enabled: true, X: x, Y: y, Width: w, Height: h, Scale: 1, Transform: "normal",
		Mode: mode(w, h, 60000), Modes: []compositor.DisplayMode{mode(w, h, 60000)}}
}

func TestArrangement(t *testing.T) {
	ds := []compositor.Display{disp("DP-1", 1706, 0, 2560, 1440), disp("eDP-1", 0, 0, 1706, 1066)}
	a := Detect(ds)
	if a.Direction != Row || !reflect.DeepEqual(a.Order, []string{"eDP-1", "DP-1"}) {
		t.Errorf("row: %+v", a)
	}
	ds = []compositor.Display{disp("DP-1", 0, 0, 2560, 1440), disp("eDP-1", 427, 1440, 1706, 1066)}
	a = Detect(ds)
	if a.Direction != Column || !reflect.DeepEqual(a.Order, []string{"DP-1", "eDP-1"}) {
		t.Errorf("column: %+v", a)
	}
	pos := Place(a, ds)
	if pos["DP-1"] != (compositor.DisplayPoint{X: 0, Y: 0}) || pos["eDP-1"] != (compositor.DisplayPoint{X: 427, Y: 1440}) {
		t.Errorf("column places: %v", pos)
	}
	pos = Place(Arrangement{Direction: Row, Order: []string{"DP-1", "eDP-1"}}, ds)
	if pos["DP-1"] != (compositor.DisplayPoint{X: 0, Y: 0}) || pos["eDP-1"] != (compositor.DisplayPoint{X: 2560, Y: 0}) {
		t.Errorf("row places: %v", pos)
	}
	// A disabled display is not placed and need not be named.
	off := disp("HDMI-A-1", 0, 0, 0, 0)
	off.Enabled = false
	ds = append(ds, off)
	if err := (Arrangement{Direction: Row, Order: []string{"DP-1", "eDP-1"}}).Check(map[string]bool{"DP-1": true, "eDP-1": true, "HDMI-A-1": false}, map[string]bool{"DP-1": true, "eDP-1": true, "HDMI-A-1": true}); err != nil {
		t.Error(err)
	}
	if _, ok := Place(Arrangement{Direction: Row, Order: []string{"HDMI-A-1", "DP-1"}}, ds)["HDMI-A-1"]; ok {
		t.Error("a disabled display was placed")
	}
	if err := (Arrangement{Direction: Row, Order: []string{"DP-1"}}).Check(map[string]bool{"DP-1": true, "eDP-1": true}, map[string]bool{"DP-1": true, "eDP-1": true}); err == nil {
		t.Error("an arrangement without eDP-1 accepted")
	}
	if err := (Arrangement{Direction: "diagonal", Order: []string{"DP-1"}}).Check(map[string]bool{"DP-1": true}, map[string]bool{"DP-1": true}); err == nil {
		t.Error("diagonal accepted")
	}
}

// Kept configurations are keyed by the set of monitors, each by make,
// model and serial: the same monitors on other connectors find them.
func TestStoreAndResolve(t *testing.T) {
	laptop := compositor.Display{Name: "eDP-1", Make: "BOE", Model: "NE160QDM", Serial: "", Enabled: true, Scale: 1, Transform: "normal",
		Mode: mode(2560, 1600, 165000), Modes: []compositor.DisplayMode{mode(2560, 1600, 165000), mode(2560, 1600, 60000), mode(1920, 1200, 60000)},
		Width: 2560, Height: 1600, PhysWidth: 345, PhysHeight: 215}
	dell := compositor.Display{Name: "DP-1", Make: "Dell Inc.", Model: "DELL U2720Q", Serial: "ABC123", Enabled: true, Scale: 1, Transform: "normal",
		Mode: mode(3840, 2160, 60000), Modes: []compositor.DisplayMode{mode(3840, 2160, 60000), mode(1920, 1080, 60000)}, X: 2560,
		Width: 3840, Height: 2160, PhysWidth: 598, PhysHeight: 336}
	path := filepath.Join(t.TempDir(), "basalt", FileName)
	f, problems, err := Load(path)
	if err != nil || len(problems) > 0 || len(f.Layouts) != 0 {
		t.Fatalf("missing file: %v %v %v", f, problems, err)
	}

	// Nothing kept: readable default scales for what runs at scale 1.
	p := Resolve([]compositor.Display{laptop}, f, nil)
	if p.Source != "default" || len(p.Configs) != 1 || p.Configs[0].Scale != 1.5 || p.Defaults["eDP-1"] != 1.5 {
		t.Fatalf("default: %+v", p)
	}
	// Not when the compositor (or the person's sway.d) chose another scale.
	l2 := laptop
	l2.Scale = 2
	if p := Resolve([]compositor.Display{l2}, f, nil); len(p.Configs) != 0 {
		t.Errorf("scale 2 changed: %+v", p)
	}
	// The physical size from the EDID when the compositor has none.
	l3 := laptop
	l3.PhysWidth, l3.PhysHeight = 0, 0
	if p := Resolve([]compositor.Display{l3}, f, func(compositor.Display) (int, int) { return 345, 215 }); len(p.Configs) != 1 || p.Configs[0].Scale != 1.5 {
		t.Errorf("EDID size: %+v", p)
	}

	// Keep: laptop at 1.75 below the Dell at 1.5, then the laptop alone at 1.25.
	both := []compositor.Display{laptop, dell}
	both[0].Scale, both[0].X, both[0].Y = 1.75, 731, 1440
	both[1].Scale, both[1].X, both[1].Y = 1.5, 0, 0
	f.Put(LayoutOf(both))
	alone := []compositor.Display{laptop}
	alone[0].Scale = 1.25
	f.Put(LayoutOf(alone))
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	f, problems, err = Load(path)
	if err != nil || len(problems) > 0 || len(f.Layouts) != 2 {
		t.Fatalf("reload: %d layouts %v %v", len(f.Layouts), problems, err)
	}

	// The same set of monitors, the Dell on another connector: the set's
	// layout, with positions.
	dell2 := dell
	dell2.Name = "HDMI-A-1"
	p = Resolve([]compositor.Display{laptop, dell2}, f, nil)
	if p.Source != "saved" {
		t.Fatalf("set: %+v", p)
	}
	got := map[string]compositor.DisplayConfig{}
	for _, c := range p.Configs {
		got[c.Name] = c
	}
	if got["eDP-1"].Scale != 1.75 || got["eDP-1"].Position == nil || got["eDP-1"].Position.Y != 1440 {
		t.Errorf("laptop in the set: %+v", got["eDP-1"])
	}
	if got["HDMI-A-1"].Scale != 1.5 || got["HDMI-A-1"].Position == nil || got["HDMI-A-1"].Position.X != 0 {
		t.Errorf("dell in the set: %+v", got["HDMI-A-1"])
	}
	// The laptop alone: its own layout.
	if p := Resolve([]compositor.Display{laptop}, f, nil); p.Source != "saved" || p.Configs[0].Scale != 1.25 {
		t.Errorf("alone: %+v", p)
	}
	// The Dell with another laptop: its most recent settings, placed by
	// the compositor; the other laptop gets its default.
	other := laptop
	other.Make, other.Model = "AUO", "B140HAN"
	other.Mode, other.Modes = mode(1920, 1080, 60000), []compositor.DisplayMode{mode(1920, 1080, 60000)}
	other.PhysWidth, other.PhysHeight = 310, 174
	p = Resolve([]compositor.Display{other, dell}, f, nil)
	got = map[string]compositor.DisplayConfig{}
	for _, c := range p.Configs {
		got[c.Name] = c
	}
	if p.Source != "per-display" || got["DP-1"].Scale != 1.5 || got["DP-1"].Position != nil || got["eDP-1"].Scale != 1.25 {
		t.Errorf("mixed: %+v", p)
	}

	// The start-up list: each stable monitor once, its latest settings.
	mons := f.Monitors()
	if len(mons) != 2 || mons[0].Key != "BOE NE160QDM Unknown" || mons[0].Scale != 1.25 || mons[1].Scale != 1.5 {
		t.Errorf("monitors: %+v", mons)
	}

	// A broken entry is left out and reported, the rest kept.
	b, _ := os.ReadFile(path)
	bad := strings.Replace(string(b), `"scale": 1.25`, `"scale": 9`, 1)
	_ = os.WriteFile(path, []byte(bad), 0o644)
	f2, problems, _ := Load(path)
	if len(f2.Layouts) != 1 || len(problems) != 1 {
		t.Errorf("broken entry: %d layouts, %v", len(f2.Layouts), problems)
	}
	// Put replaces the layout of the same set and keeps at most MaxLayouts.
	var many File
	for i := 0; i < MaxLayouts+5; i++ {
		d := laptop
		d.Serial = strings.Repeat("x", i+1)
		many.Put(LayoutOf([]compositor.Display{d}))
	}
	many.Put(LayoutOf([]compositor.Display{laptop}))
	many.Put(LayoutOf([]compositor.Display{laptop}))
	if len(many.Layouts) != MaxLayouts {
		t.Errorf("%d layouts", len(many.Layouts))
	}
}

// Never every display off: a set whose only kept layout is gone and whose
// enabled monitor was unplugged comes back on.
func TestResolveNeverAllOff(t *testing.T) {
	d := disp("eDP-1", 0, 0, 1920, 1080)
	d.Enabled = false
	p := Resolve([]compositor.Display{d}, File{}, nil)
	if len(p.Configs) != 1 || !p.Configs[0].Enabled {
		t.Errorf("%+v", p)
	}
}

func TestRequestCheckAndRisky(t *testing.T) {
	ds := []compositor.Display{disp("eDP-1", 0, 0, 2560, 1600), disp("DP-1", 2560, 0, 1920, 1080)}
	ok := Request{Displays: []Choice{
		{Name: "eDP-1", Enabled: true, Width: 2560, Height: 1600, Refresh: 60000, Scale: 1.5, Transform: "normal"},
		{Name: "DP-1", Enabled: true, Width: 1920, Height: 1080, Refresh: 60000, Scale: 1, Transform: "normal"},
	}, Arrangement: Arrangement{Direction: Row, Order: []string{"eDP-1", "DP-1"}}}
	if err := ok.Check(ds); err != nil {
		t.Fatal(err)
	}
	if !Risky(ok.Configs(), ds) {
		t.Error("a new scale is not risky")
	}
	same := ok
	same.Displays = append([]Choice(nil), ok.Displays...)
	same.Displays[0].Scale = 1
	same.Arrangement.Order = []string{"DP-1", "eDP-1"}
	if Risky(same.Configs(), ds) {
		t.Error("an arrangement alone is risky")
	}
	bad := func(what string, edit func(r *Request)) {
		r := ok
		r.Displays = append([]Choice(nil), ok.Displays...)
		r.Arrangement.Order = append([]string(nil), ok.Arrangement.Order...)
		edit(&r)
		if err := r.Check(ds); err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
	bad("all off", func(r *Request) { r.Displays[0].Enabled, r.Displays[1].Enabled = false, false })
	bad("unknown display", func(r *Request) { r.Displays[1].Name = "DP-9" })
	bad("twice", func(r *Request) { r.Displays[1].Name = "eDP-1" })
	bad("mode not offered", func(r *Request) { r.Displays[0].Width = 1234 })
	bad("scale", func(r *Request) { r.Displays[0].Scale = 0.1 })
	bad("transform", func(r *Request) { r.Displays[0].Transform = "45" })
	bad("too little left", func(r *Request) {
		r.Displays[1].Scale, r.Displays[1].Transform = 4, "90"
	})
	bad("arrangement without an enabled display", func(r *Request) { r.Arrangement.Order = []string{"eDP-1"} })
	// Turning one off: allowed, risky, and the arrangement may skip it.
	off := ok
	off.Displays = append([]Choice(nil), ok.Displays...)
	off.Displays[1].Enabled = false
	off.Arrangement.Order = []string{"eDP-1"}
	if err := off.Check(ds); err != nil {
		t.Error(err)
	}
	if !Risky(off.Configs(), ds) {
		t.Error("turning a display off is not risky")
	}
	// Minimize keeps only what changes.
	m := Minimize(ok.Configs(), ds)
	if len(m) != 1 || m[0].Name != "eDP-1" || m[0].Mode != nil || m[0].Transform != "" || m[0].Scale != 1.5 {
		t.Errorf("minimize: %+v", m)
	}
	// A snapshot brings everything back.
	snap := Snapshot(ds)
	if len(snap) != 2 || snap[1].Position == nil || snap[1].Position.X != 2560 || snap[0].Mode == nil {
		t.Errorf("snapshot: %+v", snap)
	}
}
