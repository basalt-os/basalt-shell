// Package shot is the daemon's half of the screenshot tool: it freezes
// every display at its native resolution (one grim capture per output),
// maps a selection made in the global layout (logical pixels) onto those
// frames, hides what the person marked (blur, pixelate), lays the
// person's drawings over it and writes the result as a PNG to the
// clipboard (wl-copy) or a file.
//
// The shell UI draws the frozen frames and the annotations (shell/shot.js,
// ShotOverlay.qml); it never writes a file. It sends the drawings as a
// transparent PNG layer of exactly the final size, and the rectangles to
// hide, which are applied here to the screen's own pixels, so a hidden
// area never leaves the daemon unblurred. Agents have no way in: every
// operation is the shell UI's (internal/shell/screenshot.go).
package shot

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// RectF is a rectangle in global layout coordinates (logical pixels),
// with fractions: on a display at scale 1.5 one logical pixel is one and a
// half native pixels.
type RectF struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"width"`
	H float64 `json:"height"`
}

// Norm returns the rectangle with a positive width and height (a
// selection dragged up or to the left has negative ones).
func (r RectF) Norm() RectF {
	if r.W < 0 {
		r.X, r.W = r.X+r.W, -r.W
	}
	if r.H < 0 {
		r.Y, r.H = r.Y+r.H, -r.H
	}
	return r
}

func (r RectF) finite() bool {
	for _, v := range []float64{r.X, r.Y, r.W, r.H} {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e6 {
			return false
		}
	}
	return true
}

func (r RectF) intersects(o compositor.Rect) bool {
	return r.X < float64(o.X+o.W) && r.X+r.W > float64(o.X) && r.Y < float64(o.Y+o.H) && r.Y+r.H > float64(o.Y)
}

// Output is one display's frozen frame: where the display is in the
// layout (logical pixels) and the size of its frame in native pixels.
type Output struct {
	Name   string          `json:"name"`
	Rect   compositor.Rect `json:"rect"`
	Scale  float64         `json:"scale"`
	Width  int             `json:"width"`
	Height int             `json:"height"`
	// Path is the frame file (binary PPM, in the daemon's private
	// runtime directory); the UI shows it, nothing else reads it.
	Path string `json:"path"`
}

// factors are native pixels per logical pixel. The compositor draws a
// logical pixel as scale native pixels, but reports the logical size
// rounded (2560 pixels at 1.5 are 1706.67 logical pixels, reported as 1706
// or 1707), so the scale itself is the factor whenever the frame's size
// agrees with it; otherwise (a scale the compositor did not report) the
// factor is measured from the frame.
func (o Output) factors() (float64, float64) {
	if o.Rect.W <= 0 || o.Rect.H <= 0 {
		return 1, 1
	}
	agrees := func(px, logical int) bool { return math.Abs(float64(px)-float64(logical)*o.Scale) <= o.Scale+0.5 }
	if o.Scale > 0 && agrees(o.Width, o.Rect.W) && agrees(o.Height, o.Rect.H) {
		return o.Scale, o.Scale
	}
	return float64(o.Width) / float64(o.Rect.W), float64(o.Height) / float64(o.Rect.H)
}

// MaxPixels bounds the final image (about 16K by 8K): a selection over
// many large displays still fits in memory.
const MaxPixels = 140_000_000

// Plan is how a selection becomes an image: its size in pixels, the
// scale (native pixels per logical pixel) and where its pixel grid starts
// in the layout.
type Plan struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Scale  float64 `json:"scale"`
	ScaleY float64 `json:"scale_y"`
	X0     float64 `json:"x0"`
	Y0     float64 `json:"y0"`
	// Ref is the display whose pixels are copied one to one (the densest
	// one the selection touches); the others are scaled up to it.
	Ref string `json:"ref"`
}

// PlanFor maps a selection onto the frames. The image has the density of
// the densest display the selection touches, and its pixel grid is that
// display's own: a selection on one display gives exactly its native
// pixels, and a selection across a display at 150% and one at 100% gives
// the first one's pixels unchanged and the second one's scaled by 1.5.
func PlanFor(outs []Output, sel RectF) (Plan, error) {
	sel = sel.Norm()
	if !sel.finite() || sel.W < 1 || sel.H < 1 {
		return Plan{}, errors.New("the selection is empty")
	}
	var ref *Output
	var kx, ky float64
	touched := 0
	for i := range outs {
		o := &outs[i]
		if o.Width <= 0 || o.Height <= 0 || !sel.intersects(o.Rect) {
			continue
		}
		touched++
		fx, fy := o.factors()
		if ref == nil || fx > kx+1e-9 {
			ref, kx, ky = o, fx, fy
		}
	}
	if ref == nil {
		return Plan{}, errors.New("the selection is not on any display")
	}
	snap := func(origin int, v, k float64) float64 { return math.Round((v - float64(origin)) * k) }
	px0, px1 := snap(ref.Rect.X, sel.X, kx), snap(ref.Rect.X, sel.X+sel.W, kx)
	py0, py1 := snap(ref.Rect.Y, sel.Y, ky), snap(ref.Rect.Y, sel.Y+sel.H, ky)
	if touched == 1 {
		// On one display, the image never reaches past its frame (niri
		// reports 1171 pixels at 1.5 as 781 logical pixels, not 780.67).
		px0, px1 = math.Max(px0, 0), math.Min(px1, float64(ref.Width))
		py0, py1 = math.Max(py0, 0), math.Min(py1, float64(ref.Height))
	}
	p := Plan{Width: int(px1 - px0), Height: int(py1 - py0), Scale: kx, ScaleY: ky, Ref: ref.Name,
		X0: float64(ref.Rect.X) + px0/kx, Y0: float64(ref.Rect.Y) + py0/ky}
	if p.Width < 1 {
		p.Width = 1
	}
	if p.Height < 1 {
		p.Height = 1
	}
	if p.Width*p.Height > MaxPixels || p.Width > 32768 || p.Height > 32768 {
		return Plan{}, fmt.Errorf("the selection is too large (%dx%d pixels)", p.Width, p.Height)
	}
	return p, nil
}

// PixelRect is where a rectangle of the layout falls in the image,
// clipped to it (empty when outside).
func (p Plan) PixelRect(r RectF) image.Rectangle {
	r = r.Norm()
	x0 := int(math.Round((r.X - p.X0) * p.Scale))
	x1 := int(math.Round((r.X + r.W - p.X0) * p.Scale))
	y0 := int(math.Round((r.Y - p.Y0) * p.ScaleY))
	y1 := int(math.Round((r.Y + r.H - p.Y0) * p.ScaleY))
	return image.Rect(x0, y0, x1, y1).Intersect(image.Rect(0, 0, p.Width, p.Height))
}

// span is the run [i0, i1) of image columns (or rows) whose pixel centers
// fall inside [a, b) of the layout.
func span(a, b, origin, k float64, n int) (int, int) {
	i0 := int(math.Ceil((a-origin)*k - 0.5))
	i1 := int(math.Ceil((b-origin)*k - 0.5))
	if i0 < 0 {
		i0 = 0
	}
	if i1 > n {
		i1 = n
	}
	return i0, i1
}

// Compose builds the image of a selection from the frames (by output
// name): each display's pixels where the selection covers it, copied one
// to one from the densest display and interpolated (bilinear) from the
// others; transparent where no display is (a gap in the layout).
func Compose(outs []Output, frames map[string]*image.NRGBA, p Plan) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, p.Width, p.Height))
	for _, o := range outs {
		f := frames[o.Name]
		if f == nil {
			continue
		}
		fx, fy := o.factors()
		// The frame may reach a little past the logical size the
		// compositor reports (2560 pixels at 1.5 are 1706.67 logical
		// pixels, reported as 1706): its last pixels are used too.
		ew, eh := math.Max(float64(o.Rect.W), float64(o.Width)/fx), math.Max(float64(o.Rect.H), float64(o.Height)/fy)
		i0, i1 := span(float64(o.Rect.X), float64(o.Rect.X)+ew, p.X0, p.Scale, p.Width)
		j0, j1 := span(float64(o.Rect.Y), float64(o.Rect.Y)+eh, p.Y0, p.ScaleY, p.Height)
		if i0 >= i1 || j0 >= j1 {
			continue
		}
		exact := math.Abs(fx-p.Scale) < 1e-9 && math.Abs(fy-p.ScaleY) < 1e-9
		b := f.Bounds()
		for j := j0; j < j1; j++ {
			ly := p.Y0 + (float64(j)+0.5)/p.ScaleY
			sy := (ly - float64(o.Rect.Y)) * fy
			row := dst.Pix[j*dst.Stride:]
			for i := i0; i < i1; i++ {
				lx := p.X0 + (float64(i)+0.5)/p.Scale
				sx := (lx - float64(o.Rect.X)) * fx
				var c color.NRGBA
				if exact {
					c = f.NRGBAAt(b.Min.X+clampInt(int(math.Floor(sx)), 0, b.Dx()-1), b.Min.Y+clampInt(int(math.Floor(sy)), 0, b.Dy()-1))
				} else {
					c = bilinear(f, sx-0.5, sy-0.5)
				}
				row[i*4], row[i*4+1], row[i*4+2], row[i*4+3] = c.R, c.G, c.B, c.A
			}
		}
	}
	fillSeams(dst, int(math.Ceil(2*p.Scale)))
	return dst
}

// fillSeams closes the seams of at most max pixels between two displays
// (fractional scales leave a logical pixel or less between them in the
// layout): a run of transparent pixels with a display's pixels on both
// sides, along a row or a column, takes its neighbor's color. Real gaps
// (beside a shorter display) stay transparent.
func fillSeams(img *image.NRGBA, max int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	alpha := func(x, y int) uint8 { return img.Pix[y*img.Stride+x*4+3] }
	fill := func(n int, at func(i int) (int, int)) {
		for i := 0; i < n; {
			x, y := at(i)
			if alpha(x, y) != 0 {
				i++
				continue
			}
			j := i
			for j < n {
				xx, yy := at(j)
				if alpha(xx, yy) != 0 {
					break
				}
				j++
			}
			if i > 0 && j < n && j-i <= max {
				px, py := at(i - 1)
				src := img.Pix[py*img.Stride+px*4 : py*img.Stride+px*4+4]
				for k := i; k < j; k++ {
					xx, yy := at(k)
					copy(img.Pix[yy*img.Stride+xx*4:yy*img.Stride+xx*4+4], src)
				}
			}
			i = j
		}
	}
	for y := 0; y < h; y++ {
		fill(w, func(i int) (int, int) { return i, y })
	}
	for x := 0; x < w; x++ {
		fill(h, func(i int) (int, int) { return x, i })
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// bilinear samples f at (x, y) in pixel centers' coordinates.
func bilinear(f *image.NRGBA, x, y float64) color.NRGBA {
	b := f.Bounds()
	w, h := b.Dx(), b.Dy()
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	tx, ty := x-float64(x0), y-float64(y0)
	at := func(i, j int) []uint8 {
		i, j = clampInt(i, 0, w-1), clampInt(j, 0, h-1)
		o := (b.Min.Y+j)*f.Stride + (b.Min.X+i)*4
		return f.Pix[o : o+4]
	}
	a, bb, c, d := at(x0, y0), at(x0+1, y0), at(x0, y0+1), at(x0+1, y0+1)
	var out [4]uint8
	for k := 0; k < 4; k++ {
		top := float64(a[k])*(1-tx) + float64(bb[k])*tx
		bot := float64(c[k])*(1-tx) + float64(d[k])*tx
		out[k] = uint8(math.Round(top*(1-ty) + bot*ty))
	}
	return color.NRGBA{out[0], out[1], out[2], out[3]}
}

// Over lays layer over dst (source over, straight alpha). The UI draws
// the layer pixel for pixel on the plan's grid, on a canvas that its
// renderer may make a little larger (a whole number of logical pixels
// times the display's scale): the extra right and bottom edge is dropped.
// A smaller layer is scaled up to dst's size.
func Over(dst *image.NRGBA, layer *image.NRGBA) {
	if layer == nil {
		return
	}
	db := dst.Bounds()
	if layer.Bounds().Dx() < db.Dx() || layer.Bounds().Dy() < db.Dy() {
		layer = Resize(layer, db.Dx(), db.Dy())
	}
	lb := layer.Bounds()
	for j := 0; j < db.Dy(); j++ {
		drow := dst.Pix[j*dst.Stride:]
		lrow := layer.Pix[(lb.Min.Y+j)*layer.Stride+lb.Min.X*4:]
		for i := 0; i < db.Dx(); i++ {
			sa := uint32(lrow[i*4+3])
			if sa == 0 {
				continue
			}
			d := drow[i*4 : i*4+4]
			s := lrow[i*4 : i*4+4]
			if sa == 255 {
				copy(d, s)
				continue
			}
			da := uint32(d[3])
			// Straight alpha: out = s*sa + d*da*(1-sa), divided by outA.
			outA := sa*255 + da*(255-sa) // scaled by 255
			if outA == 0 {
				continue
			}
			for k := 0; k < 3; k++ {
				v := (uint32(s[k])*sa*255 + uint32(d[k])*da*(255-sa) + outA/2) / outA
				d[k] = uint8(v)
			}
			d[3] = uint8((outA + 127) / 255)
		}
	}
}

// Resize scales an image to w by h (bilinear).
func Resize(src *image.NRGBA, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sb := src.Bounds()
	if w <= 0 || h <= 0 || sb.Empty() {
		return dst
	}
	kx, ky := float64(sb.Dx())/float64(w), float64(sb.Dy())/float64(h)
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			dst.SetNRGBA(i, j, bilinear(src, (float64(i)+0.5)*kx-0.5, (float64(j)+0.5)*ky-0.5))
		}
	}
	return dst
}

// ToNRGBA converts any image (a decoded PNG layer) to NRGBA at the origin.
func ToNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok && n.Bounds().Min == (image.Point{}) {
		return n
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			n.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return n
}
