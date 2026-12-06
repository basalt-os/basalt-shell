// Package bluez is the desktop's view of Bluetooth: BlueZ (bluetoothd)
// over the system bus with the shell's own D-Bus client (internal/dbus).
// It reads the adapters and devices from BlueZ's object manager, follows
// its signals, runs the person's actions (power, visibility, scanning,
// pairing, connecting, forgetting, trusting) and is BlueZ's pairing agent
// for the session (agent.go), which asks the person every question.
//
// Nothing here runs bluetoothctl. A device's name and address identify
// the person and the places they go: they stay in the person's view
// (State); agents get Status, which has neither.
package bluez

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// BlueZ's D-Bus names.
const (
	Dest        = "org.bluez"
	AdapterIf   = "org.bluez.Adapter1"
	DeviceIf    = "org.bluez.Device1"
	BatteryIf   = "org.bluez.Battery1"
	AgentMgrIf  = "org.bluez.AgentManager1"
	AgentIf     = "org.bluez.Agent1"
	ObjMgrIf    = "org.freedesktop.DBus.ObjectManager"
	ManagerPath = dbus.ObjectPath("/org/bluez")
	// AgentPath is where the shell's pairing agent answers.
	AgentPath = dbus.ObjectPath("/org/basalt/shell/bluetooth/agent")
)

var (
	reAdapter = regexp.MustCompile(`^/org/bluez/hci[0-9]{1,3}$`)
	reDevice  = regexp.MustCompile(`^/org/bluez/hci[0-9]{1,3}/dev_[0-9A-F]{2}(_[0-9A-F]{2}){5}$`)
	reDevID   = regexp.MustCompile(`^dev_[0-9A-F]{2}(_[0-9A-F]{2}){5}$`)
)

// ValidAdapter and ValidDevice check object paths BlueZ gives (or that a
// request names) against the forms BlueZ uses.
func ValidAdapter(p dbus.ObjectPath) bool { return reAdapter.MatchString(string(p)) }
func ValidDevice(p dbus.ObjectPath) bool  { return reDevice.MatchString(string(p)) }

// ValidDeviceID checks a device id as the UI sends it ("dev_AA_BB_...").
func ValidDeviceID(id string) bool { return reDevID.MatchString(id) }

// Adapter is the computer's Bluetooth controller.
type Adapter struct {
	Path dbus.ObjectPath `json:"-"`
	// Name is what other devices see (the adapter's alias).
	Name         string `json:"name"`
	Powered      bool   `json:"powered"`
	Discoverable bool   `json:"discoverable"`
	Discovering  bool   `json:"discovering"`
	Pairable     bool   `json:"pairable"`
	// DiscoverableTimeout in seconds (0: no limit).
	DiscoverableTimeout uint32 `json:"discoverable_timeout"`
	// PowerState is BlueZ's (5.65+): on, off, off-enabling, on-disabling,
	// off-blocked (rfkill); "" from older versions.
	PowerState string `json:"power_state,omitempty"`
}

// Device is a Bluetooth device the adapter knows (paired, or seen while
// scanning).
type Device struct {
	Path dbus.ObjectPath `json:"-"`
	// ID is the device's part of its object path ("dev_AA_BB_CC_DD_EE_FF"):
	// how the UI names it in a request.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Named: the device told its name (else Name is its address).
	Named bool   `json:"named"`
	Icon  string `json:"icon"`
	// Type is audio, input, phone, computer or other (from Icon).
	Type      string `json:"type"`
	Paired    bool   `json:"paired"`
	Trusted   bool   `json:"trusted"`
	Connected bool   `json:"connected"`
	Blocked   bool   `json:"blocked"`
	// Battery is the charge in percent, -1 when the device does not say.
	Battery int `json:"battery"`
	// RSSI is the signal while scanning (dBm, 0: not seen in this scan).
	RSSI int `json:"rssi,omitempty"`
}

// State is the person's view of Bluetooth.
type State struct {
	// Available: bluetoothd runs (owns org.bluez on the system bus).
	Available bool `json:"available"`
	// Adapter is the default adapter (nil: none).
	Adapter *Adapter `json:"adapter"`
	// Adapters counts the adapters (the shell shows the default one).
	Adapters int      `json:"adapters"`
	Devices  []Device `json:"devices"`
}

// Status is what agents may read: whether there is Bluetooth and whether
// it is on, and how many devices are connected by type. No names, no
// addresses.
type Status struct {
	Available bool           `json:"available"`
	Adapter   bool           `json:"adapter"`
	On        bool           `json:"on"`
	Blocked   bool           `json:"blocked"`
	Connected map[string]int `json:"connected"`
}

// StatusOf is the coarse view of s.
func StatusOf(s State, blocked bool) Status {
	st := Status{Available: s.Available, Adapter: s.Adapter != nil, Blocked: blocked,
		Connected: map[string]int{"audio": 0, "input": 0, "phone": 0, "other": 0}}
	if s.Adapter != nil {
		st.On = s.Adapter.Powered
	}
	for _, d := range s.Devices {
		if !d.Connected {
			continue
		}
		t := d.Type
		if t != "audio" && t != "input" && t != "phone" {
			t = "other"
		}
		st.Connected[t]++
	}
	return st
}

// TypeOf turns BlueZ's icon name (freedesktop names) into the kinds the
// shell shows.
func TypeOf(icon string) string {
	switch {
	case strings.HasPrefix(icon, "audio-"), icon == "multimedia-player":
		return "audio"
	case strings.HasPrefix(icon, "input-"):
		return "input"
	case icon == "phone":
		return "phone"
	case icon == "computer":
		return "computer"
	}
	return "other"
}

// Bus is what bluez needs of a bus connection.
type Bus interface {
	Call(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error)
	SetProperty(ctx context.Context, dest string, path dbus.ObjectPath, iface, prop string, v dbus.Variant) error
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func boolean(m map[string]any, k string) bool {
	b, _ := m[k].(bool)
	return b
}

func props(v any) map[string]any {
	out := map[string]any{}
	m, _ := v.(map[string]any)
	for k, x := range m {
		if vv, ok := x.(dbus.Variant); ok {
			out[k] = vv.Value
		} else {
			out[k] = x
		}
	}
	return out
}

// Parse builds the state from GetManagedObjects' answer. Objects whose
// paths are not BlueZ's forms, and values of unexpected types, are left
// out: the answer comes from another process.
func Parse(objs map[string]any) State {
	st := State{Available: true, Devices: []Device{}}
	var adapters []Adapter
	devs := map[dbus.ObjectPath][]Device{}
	for path, v := range objs {
		p := dbus.ObjectPath(path)
		ifs, _ := v.(map[string]any)
		if a, ok := ifs[AdapterIf]; ok && ValidAdapter(p) {
			m := props(a)
			to, _ := m["DiscoverableTimeout"].(uint32)
			name := str(m, "Alias")
			if name == "" {
				name = str(m, "Name")
			}
			adapters = append(adapters, Adapter{Path: p, Name: clean(name), Powered: boolean(m, "Powered"),
				Discoverable: boolean(m, "Discoverable"), Discovering: boolean(m, "Discovering"), Pairable: boolean(m, "Pairable"),
				DiscoverableTimeout: to, PowerState: clean(str(m, "PowerState"))})
		}
		if d, ok := ifs[DeviceIf]; ok && ValidDevice(p) {
			m := props(d)
			alias := clean(str(m, "Alias"))
			named := str(m, "Name") != ""
			icon := clean(str(m, "Icon"))
			dev := Device{Path: p, ID: string(p[strings.LastIndexByte(string(p), '/')+1:]), Name: alias, Named: named,
				Icon: icon, Type: TypeOf(icon), Paired: boolean(m, "Paired"), Trusted: boolean(m, "Trusted"),
				Connected: boolean(m, "Connected"), Blocked: boolean(m, "Blocked"), Battery: -1}
			if r, ok := m["RSSI"].(int16); ok {
				dev.RSSI = int(r)
			}
			if b, ok := ifs[BatteryIf]; ok {
				if pc, ok := props(b)["Percentage"].(byte); ok && pc <= 100 {
					dev.Battery = int(pc)
				}
			}
			ad := dbus.ObjectPath(string(p[:strings.LastIndexByte(string(p), '/')]))
			devs[ad] = append(devs[ad], dev)
		}
	}
	st.Adapters = len(adapters)
	if len(adapters) == 0 {
		return st
	}
	// The default adapter: the first powered one, else the first.
	sort.Slice(adapters, func(i, j int) bool { return adapters[i].Path < adapters[j].Path })
	pick := adapters[0]
	for _, a := range adapters {
		if a.Powered {
			pick = a
			break
		}
	}
	st.Adapter = &pick
	list := devs[pick.Path]
	// Paired first, then connected, then by name; the strongest signal
	// first among the others.
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Paired != b.Paired {
			return a.Paired
		}
		if a.Connected != b.Connected {
			return a.Connected
		}
		if !a.Paired && a.RSSI != b.RSSI {
			if a.RSSI == 0 || b.RSSI == 0 {
				return b.RSSI == 0
			}
			return a.RSSI > b.RSSI
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	if list == nil {
		list = []Device{}
	}
	st.Devices = list
	return st
}

// clean keeps a name printable and short: names come from radios nearby.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= 64 {
			break
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '‮' || r == '‭' || r == '⁦' || r == '⁧' || r == '⁨' || r == '⁩' {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// Snapshot reads BlueZ's objects. Without bluetoothd it says so
// (Available false) and never asks the bus to start it.
func Snapshot(ctx context.Context, bus *dbus.Conn) (State, error) {
	has, err := bus.HasOwner(ctx, Dest)
	if err != nil {
		return State{Devices: []Device{}}, err
	}
	if !has {
		return State{Devices: []Device{}}, nil
	}
	body, err := bus.Call(ctx, Dest, "/", ObjMgrIf, "GetManagedObjects", "")
	if err != nil {
		return State{Devices: []Device{}}, err
	}
	if len(body) != 1 {
		return State{Devices: []Device{}}, errors.New("bluez: bad GetManagedObjects reply")
	}
	objs, _ := body[0].(map[string]any)
	return Parse(objs), nil
}
