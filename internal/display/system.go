package display

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// The login screen's copy of display layouts, the equivalent of GDM's
// system copy of monitors.xml. The greeter runs before anyone logs in,
// as its own user, and must not read people's home directories (with an
// encrypted home it could not anyway), so it cannot see displays.json.
// When a person who administers the computer keeps a layout in Settings,
// Displays, the daemon hands that one layout to a small helper run as
// root through pkexec (cmd/basalt-greeter-displays); the helper checks it
// and merges it into SystemPath, which the greeter reads.
//
// What may be written: layouts only, as numbers and the monitors'
// identities, checked like the person's own file and more strictly (at
// most 8 displays, identities of printable characters, one display named
// as the login screen's), at most 16 KiB from the daemon and SystemMax
// sets of monitors in the file. No free text, no paths, no commands.

// SystemPath is the login screen's copy.
const SystemPath = "/var/lib/basalt-greeter/displays.json"

// SystemMax is how many sets of monitors the copy keeps.
const SystemMax = 16

// MaxSystemInput is the largest request the helper reads.
const MaxSystemInput = 16 << 10

// SystemRequest is what the daemon sends the helper: one layout and the
// display that shows the login card.
type SystemRequest struct {
	Layout Layout `json:"layout"`
	Main   string `json:"main"`
}

// SystemLayout is one kept layout in the copy.
type SystemLayout struct {
	Displays []Saved `json:"displays"`
	Main     string  `json:"main"`
}

// SystemFile is the copy.
type SystemFile struct {
	Version int            `json:"version"`
	Layouts []SystemLayout `json:"layouts"`
}

func validKey(k string) bool {
	if k == "" || len(k) > 160 {
		return false
	}
	for _, r := range k {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' {
			return false
		}
	}
	return true
}

// CheckSystem checks a request.
func CheckSystem(r SystemRequest) error {
	ds := r.Layout.Displays
	if len(ds) == 0 || len(ds) > 8 {
		return errors.New("a layout has 1 to 8 displays")
	}
	seen := map[string]bool{}
	anyOn, mainOn := false, false
	for _, d := range ds {
		if !validKey(d.Key) {
			return fmt.Errorf("a display identity that cannot be used")
		}
		if seen[d.Key] {
			return fmt.Errorf("%s twice", d.Key)
		}
		seen[d.Key] = true
		if err := d.check(); err != nil {
			return err
		}
		if d.Enabled {
			anyOn = true
			if d.Key == r.Main {
				mainOn = true
			}
		}
	}
	if !anyOn {
		return errors.New("every display is off")
	}
	if !mainOn {
		return errors.New("the login screen's display is not one in use")
	}
	return nil
}

// ReadSystemRequest reads and checks a request (unknown fields refused).
func ReadSystemRequest(r io.Reader) (SystemRequest, error) {
	var req SystemRequest
	b, err := io.ReadAll(io.LimitReader(r, MaxSystemInput+1))
	if err != nil {
		return req, err
	}
	if len(b) > MaxSystemInput {
		return req, errors.New("the request is too large")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, fmt.Errorf("the request is not a layout: %v", err)
	}
	if dec.More() {
		return req, errors.New("more than one request")
	}
	return req, CheckSystem(req)
}

// LoadSystem reads the copy; a missing file is an empty one, and a layout
// that does not pass the checks is left out.
func LoadSystem(path string) (SystemFile, error) {
	f := SystemFile{Version: 1, Layouts: []SystemLayout{}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	var raw SystemFile
	if err := json.Unmarshal(b, &raw); err != nil {
		return f, err
	}
	for _, l := range raw.Layouts {
		if CheckSystem(SystemRequest{Layout: Layout{Displays: l.Displays}, Main: l.Main}) == nil {
			f.Layouts = append(f.Layouts, l)
		}
	}
	if len(f.Layouts) > SystemMax {
		f.Layouts = f.Layouts[len(f.Layouts)-SystemMax:]
	}
	return f, nil
}

// Put keeps a layout (the most recent last), replacing the one of the
// same set of monitors.
func (f *SystemFile) Put(r SystemRequest) {
	want := SetKey(r.Layout.Keys())
	out := []SystemLayout{}
	for _, x := range f.Layouts {
		if SetKey(Layout{Displays: x.Displays}.Keys()) != want {
			out = append(out, x)
		}
	}
	out = append(out, SystemLayout{Displays: r.Layout.Displays, Main: r.Main})
	if len(out) > SystemMax {
		out = out[len(out)-SystemMax:]
	}
	f.Layouts = out
}

// Has reports whether the copy already holds exactly this request.
func (f SystemFile) Has(r SystemRequest) bool {
	want := SetKey(r.Layout.Keys())
	for _, x := range f.Layouts {
		if SetKey(Layout{Displays: x.Displays}.Keys()) != want {
			continue
		}
		a, _ := json.Marshal(SystemLayout{Displays: x.Displays, Main: x.Main})
		b, _ := json.Marshal(SystemLayout{Displays: r.Layout.Displays, Main: r.Main})
		return bytes.Equal(a, b)
	}
	return false
}

// SaveSystem writes the copy: mode 0644 (the greeter's user reads it),
// through a new file in the same directory, which must be root's and
// writable by nobody else (so no one can swap it for a link).
func SaveSystem(path string, f SystemFile) error {
	dir := filepath.Dir(path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, _ := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || st == nil || (os.Geteuid() == 0 && st.Uid != 0) || fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s must be a directory of root's that only root can write", dir)
	}
	f.Version = 1
	if f.Layouts == nil {
		f.Layouts = []SystemLayout{}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".displays-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// MainDisplay picks the display that shows the login card: the largest
// of those in use (physical diagonal from the EDID when known, else
// logical area), an external monitor before a laptop's panel of the same
// size. On a laptop with a monitor on the desk, the monitor is where the
// person looks; a laptop alone has one display. phys gives a key's
// physical size in millimeters (0, 0 when unknown); internal says whether
// a key is a built-in panel.
func MainDisplay(l Layout, phys func(key string) (int, int), internal func(key string) bool) string {
	best, bestDiag, bestArea, bestExt := "", -1, -1, false
	for _, d := range l.Displays {
		if !d.Enabled {
			continue
		}
		w, h := phys(d.Key)
		diag := 0
		if w > 0 && h > 0 {
			diag = Diagonal(w, h)
		}
		lw, lh := LogicalSize(d.Mode(), d.Scale, d.Transform)
		area := lw * lh
		ext := !internal(d.Key)
		better := false
		switch {
		case best == "":
			better = true
		case diag > 0 && bestDiag > 0 && diag != bestDiag:
			better = diag > bestDiag
		case diag > 0 && bestDiag <= 0, diag <= 0 && bestDiag > 0:
			// One size unknown: an external monitor wins over a panel,
			// else the logical area decides.
			if ext != bestExt {
				better = ext
			} else {
				better = area > bestArea
			}
		case ext != bestExt:
			better = ext
		default:
			better = area > bestArea
		}
		if better {
			best, bestDiag, bestArea, bestExt = d.Key, diag, area, ext
		}
	}
	return best
}
