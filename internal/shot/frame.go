package shot

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/host"
)

// Grab captures one output into a file: grim -t ppm -o NAME FILE (a
// binary PPM, written in a few milliseconds even for a large display, so
// the screen freezes at once). Tests replace it.
type Grab func(ctx context.Context, output, path string) error

var reOutput = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// GrimGrab is Grab with grim at path grim.
func GrimGrab(grim string) Grab {
	return func(ctx context.Context, output, path string) error {
		if grim == "" {
			return errors.New("grim is not installed (screenshots need it)")
		}
		if !reOutput.MatchString(output) {
			return errors.New("invalid output name")
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		var errb bytes.Buffer
		cmd := host.CommandContext(ctx, grim, "-t", "ppm", "-o", output, path)
		cmd.Stderr = &errb
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("grim: %v: %s", err, strings.TrimSpace(errb.String()))
		}
		return nil
	}
}

// Frame is one frozen screen: every display's capture, kept in a private
// directory until the screenshot is finished or cancelled.
type Frame struct {
	ID      string    `json:"id"`
	Dir     string    `json:"-"`
	Outputs []Output  `json:"outputs"`
	Created time.Time `json:"created"`
}

// NewID is a random frame id.
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Capture freezes the displays: one capture per output, all at once,
// into dir/<id>/ (created 0700). The frames' sizes are read back from the
// files, so the native size is what the compositor gave, whatever the
// scale.
func Capture(ctx context.Context, dir string, outs []compositor.Output, grab Grab) (*Frame, error) {
	if len(outs) == 0 {
		return nil, errors.New("no display to capture")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	id := NewID()
	fdir := filepath.Join(dir, id)
	if err := os.Mkdir(fdir, 0o700); err != nil {
		return nil, err
	}
	f := &Frame{ID: id, Dir: fdir, Created: time.Now(), Outputs: make([]Output, len(outs))}
	var wg sync.WaitGroup
	errs := make([]error, len(outs))
	for i, o := range outs {
		if !reOutput.MatchString(o.Name) {
			_ = os.RemoveAll(fdir)
			return nil, fmt.Errorf("invalid output name %q", o.Name)
		}
		path := filepath.Join(fdir, fmt.Sprintf("%d.ppm", i))
		f.Outputs[i] = Output{Name: o.Name, Rect: o.Rect, Scale: o.Scale, Path: path}
		wg.Add(1)
		go func(i int, name, path string) {
			defer wg.Done()
			errs[i] = grab(ctx, name, path)
		}(i, o.Name, path)
	}
	wg.Wait()
	for i := range f.Outputs {
		if errs[i] == nil {
			var w, h int
			w, h, errs[i] = ppmSize(f.Outputs[i].Path)
			f.Outputs[i].Width, f.Outputs[i].Height = w, h
		}
		if errs[i] != nil {
			_ = os.RemoveAll(fdir)
			return nil, fmt.Errorf("%s: %w", f.Outputs[i].Name, errs[i])
		}
		_ = os.Chmod(f.Outputs[i].Path, 0o600)
	}
	return f, nil
}

// Remove deletes the frame's files.
func (f *Frame) Remove() {
	if f != nil && f.Dir != "" {
		_ = os.RemoveAll(f.Dir)
	}
}

// Images decodes the frames of the outputs the plan's selection touches.
func (f *Frame) Images(sel RectF) (map[string]*image.NRGBA, error) {
	sel = sel.Norm()
	out := map[string]*image.NRGBA{}
	for _, o := range f.Outputs {
		if !sel.intersects(o.Rect) {
			continue
		}
		img, err := ReadPPM(o.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.Name, err)
		}
		out[o.Name] = img
	}
	return out, nil
}

// ppmHeader reads a binary PPM header: width, height, maxval.
func ppmHeader(r *bufio.Reader) (int, int, int, error) {
	magic := make([]byte, 2)
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != "P6" {
		return 0, 0, 0, errors.New("not a binary PPM image")
	}
	var nums [3]int
	for i := 0; i < 3; i++ {
		tok, err := ppmToken(r)
		if err != nil {
			return 0, 0, 0, err
		}
		n, err := strconv.Atoi(tok)
		if err != nil || n <= 0 || n > 65535 {
			return 0, 0, 0, errors.New("bad PPM header")
		}
		nums[i] = n
	}
	if nums[2] != 255 {
		return 0, 0, 0, errors.New("PPM: only 8-bit samples")
	}
	return nums[0], nums[1], nums[2], nil
}

// ppmToken reads one header number, skipping white space and comments,
// and the single white space after it.
func ppmToken(r *bufio.Reader) (string, error) {
	var b strings.Builder
	for {
		c, err := r.ReadByte()
		if err != nil {
			return "", errors.New("short PPM header")
		}
		switch {
		case c == '#':
			if _, err := r.ReadString('\n'); err != nil {
				return "", errors.New("short PPM header")
			}
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if b.Len() > 0 {
				return b.String(), nil
			}
		case c >= '0' && c <= '9':
			if b.Len() > 6 {
				return "", errors.New("bad PPM header")
			}
			b.WriteByte(c)
		default:
			return "", errors.New("bad PPM header")
		}
	}
}

func ppmSize(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	w, h, _, err := ppmHeader(bufio.NewReader(f))
	return w, h, err
}

// ReadPPM decodes a binary PPM file (8-bit samples) to NRGBA.
func ReadPPM(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return DecodePPM(f)
}

// DecodePPM decodes a binary PPM image (8-bit samples) to NRGBA.
func DecodePPM(rd io.Reader) (*image.NRGBA, error) {
	r := bufio.NewReaderSize(rd, 1<<16)
	w, h, _, err := ppmHeader(r)
	if err != nil {
		return nil, err
	}
	if w*h > MaxPixels {
		return nil, errors.New("PPM image too large")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	row := make([]byte, w*3)
	for y := 0; y < h; y++ {
		if _, err := io.ReadFull(r, row); err != nil {
			return nil, errors.New("short PPM image")
		}
		o := y * img.Stride
		for x := 0; x < w; x++ {
			img.Pix[o+x*4], img.Pix[o+x*4+1], img.Pix[o+x*4+2], img.Pix[o+x*4+3] = row[x*3], row[x*3+1], row[x*3+2], 255
		}
	}
	return img, nil
}

// EncodePNG encodes an image as PNG.
func EncodePNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := enc.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// MaxLayerBytes bounds the drawings layer the UI sends (a PNG).
const MaxLayerBytes = 64 << 20

// DecodeLayer decodes the UI's drawings layer (a PNG).
func DecodeLayer(b []byte) (*image.NRGBA, error) {
	if len(b) == 0 {
		return nil, nil
	}
	if len(b) > MaxLayerBytes {
		return nil, errors.New("the drawings layer is too large")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("the drawings layer is not a PNG image: %w", err)
	}
	if cfg.Width*cfg.Height > MaxPixels || cfg.Width > 32768 || cfg.Height > 32768 {
		return nil, errors.New("the drawings layer is too large")
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("the drawings layer is not a PNG image: %w", err)
	}
	return ToNRGBA(img), nil
}

// FileName is a screenshot's file name, the pattern GNOME and niri use:
// "Screenshot from 2026-12-03 18-04-05.png".
func FileName(t time.Time) string {
	return "Screenshot from " + t.Format("2006-01-02 15-04-05") + ".png"
}

// DefaultFolder is ~/Pictures/Screenshots.
func DefaultFolder(home string) string {
	return filepath.Join(home, "Pictures", "Screenshots")
}

// Save writes data to a new file in dir named for t, never replacing a
// file: a second screenshot in the same second gets " (2)", " (3)".
// It returns the file's path.
func Save(dir string, t time.Time, data []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(FileName(t), ".png")
	for n := 1; n < 1000; n++ {
		name := base + ".png"
		if n > 1 {
			name = fmt.Sprintf("%s (%d).png", base, n)
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			_ = os.Remove(path)
			return "", err
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", errors.New("too many screenshots with the same name")
}

// Copy puts a PNG on the clipboard with wl-copy (which keeps serving it
// after this returns).
type Copy func(ctx context.Context, png []byte) error

// WlCopy is Copy with wl-copy at path.
func WlCopy(path string) Copy {
	return func(ctx context.Context, data []byte) error {
		if path == "" {
			return errors.New("wl-copy is not installed (copying a screenshot needs wl-clipboard)")
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := host.CommandContext(ctx, path, "--type", "image/png")
		cmd.Stdin = bytes.NewReader(data)
		// wl-copy forks a child that keeps serving the clipboard. Its
		// output goes nowhere: a pipe for it would stay open in that
		// child, and Run would wait for it.
		cmd.Stdout, cmd.Stderr = nil, nil
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("wl-copy: %v", err)
		}
		return nil
	}
}
