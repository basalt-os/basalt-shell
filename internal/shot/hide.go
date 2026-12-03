package shot

import (
	"errors"
	"image"
	"math"
)

// Hide is an area the person marked to hide sensitive content: "blur" or
// "pixelate", in layout coordinates. Hiding is applied to the screen's
// own pixels before the drawings are laid over them, and only uses pixels
// from inside the area, so nothing of what was under it can be read back
// from its edges.
type Hide struct {
	Kind string `json:"kind"`
	Rect RectF  `json:"rect"`
}

// MaxHides bounds the hidden areas of one screenshot.
const MaxHides = 200

// Strength of hiding, in image pixels. A block or a blur radius well over
// a line of text: text cannot be told apart in it, and a pixelated block
// as tall as a whole line leaves nothing for the tools that guess text
// back from small blocks.
const (
	minBlock  = 14
	maxBlock  = 96
	minRadius = 12
	maxRadius = 64
)

// blockSize is the pixelation block for an area w by h pixels.
func blockSize(w, h int) int {
	b := int(math.Round(float64(min(w, h)) / 4))
	return clampInt(b, minBlock, maxBlock)
}

// blurRadius is the box blur radius for an area w by h pixels.
func blurRadius(w, h int) int {
	r := int(math.Round(float64(min(w, h)) / 5))
	return clampInt(r, minRadius, maxRadius)
}

// ApplyHides hides each area in img (already composed for plan p).
func ApplyHides(img *image.NRGBA, p Plan, hides []Hide) error {
	if len(hides) > MaxHides {
		return errors.New("too many hidden areas")
	}
	for _, h := range hides {
		if !h.Rect.finite() {
			return errors.New("a hidden area is not a rectangle")
		}
		r := p.PixelRect(h.Rect)
		if r.Empty() {
			continue
		}
		switch h.Kind {
		case "pixelate":
			Pixelate(img, r, blockSize(r.Dx(), r.Dy()))
		case "blur":
			Blur(img, r, blurRadius(r.Dx(), r.Dy()))
		default:
			return errors.New("unknown kind of hidden area: " + h.Kind)
		}
	}
	return nil
}

// Pixelate replaces each block of r by its average color.
func Pixelate(img *image.NRGBA, r image.Rectangle, block int) {
	r = r.Intersect(img.Bounds())
	if block < 1 {
		block = 1
	}
	for by := r.Min.Y; by < r.Max.Y; by += block {
		for bx := r.Min.X; bx < r.Max.X; bx += block {
			ex, ey := min(bx+block, r.Max.X), min(by+block, r.Max.Y)
			var sum [4]int
			n := 0
			for y := by; y < ey; y++ {
				o := img.PixOffset(bx, y)
				for x := bx; x < ex; x++ {
					for k := 0; k < 4; k++ {
						sum[k] += int(img.Pix[o+k])
					}
					o += 4
					n++
				}
			}
			if n == 0 {
				continue
			}
			var avg [4]uint8
			for k := 0; k < 4; k++ {
				avg[k] = uint8((sum[k] + n/2) / n)
			}
			for y := by; y < ey; y++ {
				o := img.PixOffset(bx, y)
				for x := bx; x < ex; x++ {
					copy(img.Pix[o:o+4], avg[:])
					o += 4
				}
			}
		}
	}
}

// Blur blurs r with three passes of a box blur of the given radius in
// each direction (close to a gaussian), reading only pixels inside r (the
// edges repeat).
func Blur(img *image.NRGBA, r image.Rectangle, radius int) {
	r = r.Intersect(img.Bounds())
	w, h := r.Dx(), r.Dy()
	if w == 0 || h == 0 || radius < 1 {
		return
	}
	buf := make([]float64, w*h*4)
	for y := 0; y < h; y++ {
		o := img.PixOffset(r.Min.X, r.Min.Y+y)
		for x := 0; x < w*4; x++ {
			buf[y*w*4+x] = float64(img.Pix[o+x])
		}
	}
	tmp := make([]float64, max(w, h)*4)
	line := make([]float64, max(w, h)*4)
	for pass := 0; pass < 3; pass++ {
		for y := 0; y < h; y++ {
			copy(line[:w*4], buf[y*w*4:(y+1)*w*4])
			boxLine(line[:w*4], tmp[:w*4], w, radius)
			copy(buf[y*w*4:(y+1)*w*4], tmp[:w*4])
		}
		for x := 0; x < w; x++ {
			for y := 0; y < h; y++ {
				copy(line[y*4:y*4+4], buf[(y*w+x)*4:(y*w+x)*4+4])
			}
			boxLine(line[:h*4], tmp[:h*4], h, radius)
			for y := 0; y < h; y++ {
				copy(buf[(y*w+x)*4:(y*w+x)*4+4], tmp[y*4:y*4+4])
			}
		}
	}
	for y := 0; y < h; y++ {
		o := img.PixOffset(r.Min.X, r.Min.Y+y)
		for x := 0; x < w*4; x++ {
			img.Pix[o+x] = uint8(math.Round(math.Max(0, math.Min(255, buf[y*w*4+x]))))
		}
	}
}

// boxLine is one box blur of n RGBA samples (in) into out, the edges
// repeated.
func boxLine(in, out []float64, n, radius int) {
	at := func(i, k int) float64 { return in[clampInt(i, 0, n-1)*4+k] }
	win := float64(2*radius + 1)
	for k := 0; k < 4; k++ {
		sum := 0.0
		for i := -radius; i <= radius; i++ {
			sum += at(i, k)
		}
		for i := 0; i < n; i++ {
			out[i*4+k] = sum / win
			sum += at(i+radius+1, k) - at(i-radius, k)
		}
	}
}
