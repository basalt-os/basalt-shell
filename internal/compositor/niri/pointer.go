package niri

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Mouse and touchpad on niri. niri's IPC sets no input settings and lists
// no input devices, so:
//
//   - the settings go to a managed include, basalt-pointer.kdl next to the
//     theme include (the shipped config.kdl includes it after its own
//     input section; basalt-session creates it empty), which niri reloads
//     live and also reads when the session starts;
//   - the devices come from the kernel's list (/proc/bus/input/devices):
//     which touchpads and mice are there, without their settings or
//     capabilities (PointerInfo.Detailed is false, and Settings shows every
//     control).
//
// What niri cannot do that sway does: report what a device supports and
// uses now, and turn off a touchpad's own buttons with it (niri's "off"
// covers the touchpad device only, as sway's events disabled does).

// PointerPath is the managed include with the person's mouse and touchpad.
func (a *Adapter) PointerPath() string {
	return filepath.Join(filepath.Dir(a.StylePath), "basalt-pointer.kdl")
}

// InputDevicesFile is the kernel's list of input devices (tests replace it).
var InputDevicesFile = "/proc/bus/input/devices"

func kdlFlag(name string, v *bool) string {
	if v == nil {
		return ""
	}
	if *v {
		return name
	}
	// niri's flags take false to undo a flag set earlier (the shipped
	// config's tap, natural-scroll and dwt).
	return name + " false"
}

func kdlSpeed(v *float64) (string, error) {
	if v == nil {
		return "", nil
	}
	if math.IsNaN(*v) || *v < -1 || *v > 1 {
		return "", fmt.Errorf("niri: pointer speed %v out of range", *v)
	}
	return "accel-speed " + strconv.FormatFloat(math.Round(*v*1000)/1000, 'f', -1, 64), nil
}

// PointerKDL renders the include.
func PointerKDL(cfg compositor.PointerConfig) (string, error) {
	t, m := cfg.Touchpad, cfg.Mouse
	var tp, ms []string
	add := func(list *[]string, s string) {
		if s != "" {
			*list = append(*list, s)
		}
	}
	switch t.Events {
	case "", "enabled":
	case "disabled":
		add(&tp, "off")
	case "disabled_on_external_mouse":
		add(&tp, "disabled-on-external-mouse")
	default:
		return "", fmt.Errorf("niri: touchpad events %q", t.Events)
	}
	add(&tp, kdlFlag("tap", t.Tap))
	add(&tp, kdlFlag("natural-scroll", t.NaturalScroll))
	add(&tp, kdlFlag("dwt", t.DWT))
	s, err := kdlSpeed(t.Speed)
	if err != nil {
		return "", err
	}
	add(&tp, s)
	switch t.ScrollMethod {
	case "":
	case "two_finger":
		add(&tp, `scroll-method "two-finger"`)
	case "edge":
		add(&tp, `scroll-method "edge"`)
	default:
		return "", fmt.Errorf("niri: scroll method %q", t.ScrollMethod)
	}
	switch t.ClickMethod {
	case "":
	case "button_areas":
		add(&tp, `click-method "button-areas"`)
	case "clickfinger":
		add(&tp, `click-method "clickfinger"`)
	default:
		return "", fmt.Errorf("niri: click method %q", t.ClickMethod)
	}
	add(&ms, kdlFlag("natural-scroll", m.NaturalScroll))
	add(&ms, kdlFlag("left-handed", m.LeftHanded))
	if s, err = kdlSpeed(m.Speed); err != nil {
		return "", err
	}
	add(&ms, s)
	switch m.AccelProfile {
	case "":
	case "flat", "adaptive":
		add(&ms, `accel-profile "`+m.AccelProfile+`"`)
	default:
		return "", fmt.Errorf("niri: acceleration profile %q", m.AccelProfile)
	}
	var b strings.Builder
	b.WriteString("// Managed by basalt-shell (Settings, Mouse and touchpad): rewritten when the settings change.\n")
	b.WriteString("// Your own additions go in local.kdl. If the touchpad stays off, delete this file.\n")
	if len(tp)+len(ms) == 0 {
		return b.String(), nil
	}
	b.WriteString("input {\n")
	if len(tp) > 0 {
		b.WriteString("    touchpad {\n        " + strings.Join(tp, "\n        ") + "\n    }\n")
	}
	if len(ms) > 0 {
		b.WriteString("    mouse {\n        " + strings.Join(ms, "\n        ") + "\n    }\n")
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// SetPointer rewrites the include; niri applies it at once.
func (a *Adapter) SetPointer(_ context.Context, cfg compositor.PointerConfig) error {
	body, err := PointerKDL(cfg)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	path := a.PointerPath()
	if old, err := os.ReadFile(path); err == nil && string(old) == body {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// PointerDevices lists the touchpads and mice the kernel knows.
func (a *Adapter) PointerDevices(context.Context) (compositor.PointerInfo, error) {
	f, err := os.Open(InputDevicesFile)
	if err != nil {
		return compositor.PointerInfo{}, err
	}
	defer f.Close()
	return compositor.PointerInfo{Devices: KernelPointers(bufio.NewScanner(f))}, nil
}

// hasBit reads a bit of one of the kernel's bitmaps ("e520 30000 0 0":
// words of the machine's long, the most significant first).
func hasBit(words string, bit int) bool {
	f := strings.Fields(words)
	const w = 64
	idx := len(f) - 1 - bit/w
	if idx < 0 || idx >= len(f) {
		return false
	}
	v, err := strconv.ParseUint(f[idx], 16, 64)
	if err != nil {
		return false
	}
	return v&(1<<(uint(bit)%w)) != 0
}

// Input event codes (linux/input-event-codes.h).
const (
	evRel         = 2
	relX, relY    = 0, 1
	btnLeft       = 0x110
	btnToolFinger = 0x145
	absX          = 0
	propPointer   = 0
	busVirtual    = 6
)

// KernelPointers reads /proc/bus/input/devices: a touchpad is a pointer
// device (INPUT_PROP_POINTER) with absolute axes and finger detection; a
// mouse has relative X and Y and a left button. Virtual devices are left
// out.
func KernelPointers(sc *bufio.Scanner) []compositor.InputDevice {
	out := []compositor.InputDevice{}
	var name, bus string
	var vendor, product int
	bm := map[string]string{}
	flush := func() {
		defer func() { name, bus, vendor, product, bm = "", "", 0, 0, map[string]string{} }()
		if name == "" {
			return
		}
		if b, _ := strconv.ParseInt(bus, 16, 32); b == busVirtual || strings.Contains(strings.ToLower(name), "virtual") {
			return
		}
		d := compositor.InputDevice{Name: name, Vendor: vendor, Product: product}
		d.ID = fmt.Sprintf("%d:%d:%s", vendor, product, strings.ReplaceAll(name, " ", "_"))
		switch {
		case hasBit(bm["PROP"], propPointer) && hasBit(bm["ABS"], absX) && hasBit(bm["KEY"], btnToolFinger):
			d.Kind = "touchpad"
		case hasBit(bm["EV"], evRel) && hasBit(bm["REL"], relX) && hasBit(bm["REL"], relY) && hasBit(bm["KEY"], btnLeft):
			d.Kind = "mouse"
		default:
			return
		}
		out = append(out, d)
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.TrimSpace(line) == "":
			flush()
		case strings.HasPrefix(line, "I: "):
			for _, kv := range strings.Fields(line[3:]) {
				k, v, _ := strings.Cut(kv, "=")
				n, _ := strconv.ParseInt(v, 16, 32)
				switch k {
				case "Bus":
					bus = v
				case "Vendor":
					vendor = int(n)
				case "Product":
					product = int(n)
				}
			}
		case strings.HasPrefix(line, "N: Name="):
			name = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
		case strings.HasPrefix(line, "B: "):
			k, v, _ := strings.Cut(line[3:], "=")
			bm[k] = v
		}
	}
	flush()
	return out
}
