package shot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// The owner's desk: a 16-inch 2560x1600 panel at 150% (1706.67 logical
// pixels wide, reported as 1707) and a 2560x1080 monitor at 100% to its
// right.
func desk() []Output {
	return []Output{
		{Name: "eDP-1", Rect: compositor.Rect{X: 0, Y: 0, W: 1707, H: 1067}, Scale: 1.5, Width: 2560, Height: 1600},
		{Name: "DP-1", Rect: compositor.Rect{X: 1707, Y: 0, W: 2560, H: 1080}, Scale: 1, Width: 2560, Height: 1080},
	}
}

// coded is a frame whose every pixel says where it is: R and G the low
// bytes of x and y, B the output's tag.
func coded(w, h int, tag uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), tag, 255})
		}
	}
	return img
}

func TestPlanOneDisplayIsNative(t *testing.T) {
	outs := desk()
	// 100 by 50 logical pixels on the 150% panel: 150 by 75 pixels.
	p, err := PlanFor(outs, RectF{X: 10, Y: 20, W: 100, H: 50})
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 150 || p.Height != 75 || p.Scale != 1.5 || p.Ref != "eDP-1" {
		t.Fatalf("plan %+v", p)
	}
	// The same on the 100% monitor: 100 by 50.
	p, err = PlanFor(outs, RectF{X: 2000, Y: 20, W: 100, H: 50})
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 100 || p.Height != 50 || p.Scale != 1 || p.Ref != "DP-1" {
		t.Fatalf("plan %+v", p)
	}
	// Dragged up and to the left: the same rectangle.
	q, _ := PlanFor(outs, RectF{X: 2100, Y: 70, W: -100, H: -50})
	if q != p {
		t.Fatalf("negative drag %+v, want %+v", q, p)
	}
}

func TestPlanAcrossScales(t *testing.T) {
	// From x 1600 on the panel to x 1900 on the monitor: the panel's
	// density, 300 logical pixels become 450.
	p, err := PlanFor(desk(), RectF{X: 1600, Y: 100, W: 300, H: 200})
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 450 || p.Height != 300 || p.Ref != "eDP-1" {
		t.Fatalf("plan %+v", p)
	}
}

func TestPlanRefusals(t *testing.T) {
	for _, sel := range []RectF{{X: 5, Y: 5, W: 0, H: 10}, {X: 9000, Y: 9000, W: 10, H: 10}, {X: 0, Y: 0, W: 1e9, H: 10}} {
		if _, err := PlanFor(desk(), sel); err == nil {
			t.Fatalf("selection %+v accepted", sel)
		}
	}
}

func TestComposeOneDisplayCopiesPixels(t *testing.T) {
	outs := desk()
	frames := map[string]*image.NRGBA{"eDP-1": coded(2560, 1600, 1), "DP-1": coded(2560, 1080, 2)}
	// A fractional selection: its grid snaps to the panel's pixels.
	sel := RectF{X: 100.3, Y: 50.2, W: 200, H: 100}
	p, err := PlanFor(outs, sel)
	if err != nil {
		t.Fatal(err)
	}
	img := Compose(outs, frames, p)
	x0, y0 := 150, 75 // round(100.3*1.5), round(50.2*1.5)
	for j := 0; j < p.Height; j++ {
		for i := 0; i < p.Width; i++ {
			got, want := img.NRGBAAt(i, j), frames["eDP-1"].NRGBAAt(x0+i, y0+j)
			if got != want {
				t.Fatalf("pixel %d,%d = %v, want the panel's %d,%d %v", i, j, got, x0+i, y0+j, want)
			}
		}
	}
}

func TestComposeAcrossScales(t *testing.T) {
	outs := desk()
	frames := map[string]*image.NRGBA{"eDP-1": coded(2560, 1600, 1), "DP-1": coded(2560, 1080, 2)}
	p, err := PlanFor(outs, RectF{X: 1600, Y: 100, W: 300, H: 200})
	if err != nil {
		t.Fatal(err)
	}
	img := Compose(outs, frames, p)
	// Columns of the panel (logical 1600 to 1706.67, pixels 2400 to
	// 2559) are its pixels, unchanged.
	for i := 0; i < 160; i++ {
		got, want := img.NRGBAAt(i, 10), frames["eDP-1"].NRGBAAt(2400+i, 150+10)
		if got != want {
			t.Fatalf("panel column %d = %v, want %v", i, got, want)
		}
	}
	// Past the monitor's left edge (logical 1707: image column 160.5),
	// every pixel comes from the monitor.
	for i := 161; i < p.Width; i++ {
		if c := img.NRGBAAt(i, 10); c.B != 2 {
			t.Fatalf("column %d is not the monitor's: %v", i, c)
		}
	}
	// The monitor is scaled by 1.5: image column 450-1 is logical
	// 1600+449.5/1.5 = 1899.67, the monitor's pixel 192.67 (bilinear
	// between 192 and 193, from pixel centers).
	c := img.NRGBAAt(449, 10)
	if c.R < 191 || c.R > 193 {
		t.Fatalf("last column %v, want about the monitor's x 192", c)
	}
}

func TestComposeGapIsTransparent(t *testing.T) {
	outs := desk()
	frames := map[string]*image.NRGBA{"eDP-1": coded(2560, 1600, 1), "DP-1": coded(2560, 1080, 2)}
	// Below the panel (it ends at y 1067), left of the monitor.
	p, err := PlanFor(outs, RectF{X: 1500, Y: 1000, W: 400, H: 75})
	if err != nil {
		t.Fatal(err)
	}
	img := Compose(outs, frames, p)
	if a := img.NRGBAAt(10, p.Height-1).A; a != 0 {
		t.Fatalf("a pixel under the panel's bottom edge has alpha %d", a)
	}
	if a := img.NRGBAAt(p.Width-1, p.Height-1).A; a != 255 {
		t.Fatalf("a pixel on the monitor has alpha %d", a)
	}
}

func TestPixelRect(t *testing.T) {
	p, _ := PlanFor(desk(), RectF{X: 100, Y: 100, W: 200, H: 200})
	r := p.PixelRect(RectF{X: 110, Y: 120, W: 20, H: 10})
	if r != image.Rect(15, 30, 45, 45) {
		t.Fatalf("pixel rect %v", r)
	}
	if !p.PixelRect(RectF{X: 0, Y: 0, W: 10, H: 10}).Empty() {
		t.Fatal("an area outside the selection is not empty")
	}
}

func TestPixelateAndBlurStayInside(t *testing.T) {
	img := coded(200, 100, 0)
	before := image.NewNRGBA(img.Bounds())
	copy(before.Pix, img.Pix)
	r := image.Rect(20, 20, 120, 80)
	Pixelate(img, r, blockSize(r.Dx(), r.Dy()))
	// Every block is one color.
	b := blockSize(r.Dx(), r.Dy())
	if b != 15 {
		t.Fatalf("block %d", b)
	}
	for y := 20; y < 20+b; y++ {
		for x := 20; x < 20+b; x++ {
			if img.NRGBAAt(x, y) != img.NRGBAAt(20, 20) {
				t.Fatalf("block not uniform at %d,%d", x, y)
			}
		}
	}
	Blur(img, image.Rect(130, 10, 190, 90), blurRadius(60, 80))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			in := image.Pt(x, y).In(r) || image.Pt(x, y).In(image.Rect(130, 10, 190, 90))
			if !in && img.NRGBAAt(x, y) != before.NRGBAAt(x, y) {
				t.Fatalf("pixel %d,%d outside the hidden areas changed", x, y)
			}
		}
	}
	// The blur flattens the x gradient: neighbors differ by far less than
	// the 1 per pixel of the original... and the original value is gone.
	if c := img.NRGBAAt(160, 50); c.R == 160 && img.NRGBAAt(140, 50).R == 140 {
		t.Fatal("the blurred area kept its pixels")
	}
}

func TestApplyHides(t *testing.T) {
	outs := desk()
	frames := map[string]*image.NRGBA{"eDP-1": coded(2560, 1600, 1), "DP-1": coded(2560, 1080, 2)}
	p, _ := PlanFor(outs, RectF{X: 100, Y: 100, W: 200, H: 100})
	img := Compose(outs, frames, p)
	if err := ApplyHides(img, p, []Hide{{Kind: "pixelate", Rect: RectF{X: 110, Y: 110, W: 50, H: 30}}}); err != nil {
		t.Fatal(err)
	}
	if err := ApplyHides(img, p, []Hide{{Kind: "erase", Rect: RectF{X: 110, Y: 110, W: 5, H: 5}}}); err == nil {
		t.Fatal("unknown kind accepted")
	}
	many := make([]Hide, MaxHides+1)
	if err := ApplyHides(img, p, many); err == nil {
		t.Fatal("too many hidden areas accepted")
	}
}

func TestOver(t *testing.T) {
	dst := image.NewNRGBA(image.Rect(0, 0, 4, 1))
	for i := 0; i < 4; i++ {
		dst.SetNRGBA(i, 0, color.NRGBA{0, 0, 255, 255})
	}
	// A layer one pixel larger, as a canvas at a fractional scale gives:
	// the extra column is dropped, not scaled in.
	layer := image.NewNRGBA(image.Rect(0, 0, 5, 2))
	layer.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	layer.SetNRGBA(1, 0, color.NRGBA{255, 0, 0, 128})
	layer.SetNRGBA(4, 0, color.NRGBA{0, 255, 0, 255})
	Over(dst, layer)
	if c := dst.NRGBAAt(0, 0); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Fatalf("opaque %v", c)
	}
	if c := dst.NRGBAAt(1, 0); c.R < 126 || c.R > 130 || c.B < 125 || c.B > 129 || c.A != 255 {
		t.Fatalf("half %v", c)
	}
	if c := dst.NRGBAAt(3, 0); c != (color.NRGBA{0, 0, 255, 255}) {
		t.Fatalf("untouched %v", c)
	}
}

func TestPPM(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("P6\n# a comment\n3 2\n255\n")
	for i := 0; i < 6; i++ {
		b.Write([]byte{uint8(i), uint8(i * 2), uint8(i * 3)})
	}
	img, err := DecodePPM(&b)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 3 || img.Bounds().Dy() != 2 || img.NRGBAAt(2, 1) != (color.NRGBA{5, 10, 15, 255}) {
		t.Fatalf("decoded %v %v", img.Bounds(), img.NRGBAAt(2, 1))
	}
	for _, bad := range []string{"P3\n1 1\n255\n", "P6\n1 1\n65535\n", "P6\n1\n", "P6\n2 2\n255\nabc"} {
		if _, err := DecodePPM(strings.NewReader(bad)); err == nil {
			t.Fatalf("%q decoded", bad)
		}
	}
}

func TestFileNameAndSave(t *testing.T) {
	at := time.Date(2026, 12, 3, 18, 4, 5, 0, time.Local)
	if n := FileName(at); n != "Screenshot from 2026-12-03 18-04-05.png" {
		t.Fatalf("name %q", n)
	}
	if d := DefaultFolder("/home/ana"); d != "/home/ana/Pictures/Screenshots" {
		t.Fatalf("folder %q", d)
	}
	dir := filepath.Join(t.TempDir(), "Pictures", "Screenshots")
	p1, err := Save(dir, at, []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	p2, err := Save(dir, at, []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p1) != "Screenshot from 2026-12-03 18-04-05.png" || filepath.Base(p2) != "Screenshot from 2026-12-03 18-04-05 (2).png" {
		t.Fatalf("paths %q %q", p1, p2)
	}
	if b, _ := os.ReadFile(p1); string(b) != "one" {
		t.Fatal("the first file was replaced")
	}
}

func TestCaptureReadsNativeSizes(t *testing.T) {
	dir := t.TempDir()
	sizes := map[string][2]int{"eDP-1": {2560, 1600}, "DP-1": {2560, 1080}}
	grab := func(_ context.Context, name, path string) error {
		s := sizes[name]
		return os.WriteFile(path, []byte(fmt.Sprintf("P6\n%d %d\n255\n", s[0], s[1])), 0o644)
	}
	outs := []compositor.Output{{Name: "eDP-1", Rect: compositor.Rect{W: 1707, H: 1067}, Scale: 1.5}, {Name: "DP-1", Rect: compositor.Rect{X: 1707, W: 2560, H: 1080}, Scale: 1}}
	f, err := Capture(context.Background(), dir, outs, grab)
	if err != nil {
		t.Fatal(err)
	}
	if f.Outputs[0].Width != 2560 || f.Outputs[0].Height != 1600 || f.Outputs[1].Height != 1080 {
		t.Fatalf("outputs %+v", f.Outputs)
	}
	st, _ := os.Stat(f.Dir)
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("frame directory mode %v", st.Mode().Perm())
	}
	f.Remove()
	if _, err := os.Stat(f.Dir); !os.IsNotExist(err) {
		t.Fatal("frame directory left behind")
	}
	if _, err := Capture(context.Background(), dir, []compositor.Output{{Name: "../x"}}, grab); err == nil {
		t.Fatal("an output name with a path accepted")
	}
}

func TestDecodeLayer(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	b, err := EncodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	l, err := DecodeLayer(b)
	if err != nil || l.Bounds().Dx() != 3 {
		t.Fatalf("layer %v %v", l, err)
	}
	if _, err := DecodeLayer([]byte("not a png")); err == nil {
		t.Fatal("garbage accepted")
	}
}

// sway reports a 2560-pixel display at 150% as 1706 logical pixels wide;
// the next display placed at 1707 leaves a seam that must not show as a
// transparent line in the image.
func TestComposeClosesSeam(t *testing.T) {
	outs := []Output{
		{Name: "A", Rect: compositor.Rect{X: 0, Y: 0, W: 1706, H: 1066}, Scale: 1.5, Width: 2560, Height: 1599},
		{Name: "B", Rect: compositor.Rect{X: 1707, Y: 0, W: 2560, H: 1080}, Scale: 1, Width: 2560, Height: 1080},
	}
	frames := map[string]*image.NRGBA{"A": coded(2560, 1599, 1), "B": coded(2560, 1080, 2)}
	p, err := PlanFor(outs, RectF{X: 1500, Y: 300, W: 400, H: 300})
	if err != nil {
		t.Fatal(err)
	}
	img := Compose(outs, frames, p)
	for i := 0; i < p.Width; i++ {
		if a := img.NRGBAAt(i, 100).A; a != 255 {
			t.Fatalf("column %d is transparent", i)
		}
	}
	// A real gap stays: under the shorter display.
	p, _ = PlanFor(outs, RectF{X: 1500, Y: 1000, W: 400, H: 75})
	img = Compose(outs, frames, p)
	if img.NRGBAAt(5, p.Height-1).A != 0 {
		t.Fatal("the gap under the shorter display was filled")
	}
}

// niri rounds the logical size up: a whole display is still exactly its
// frame.
func TestPlanWholeDisplayIsTheFrame(t *testing.T) {
	outs := []Output{{Name: "winit", Rect: compositor.Rect{W: 1277, H: 781}, Scale: 1.5, Width: 1916, Height: 1171}}
	p, err := PlanFor(outs, RectF{W: 1277, H: 781})
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 1916 || p.Height != 1171 {
		t.Fatalf("plan %dx%d, want the frame's 1916x1171", p.Width, p.Height)
	}
}
