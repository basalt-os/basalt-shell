// Package fakebluez is a small BlueZ for tests and the lab: it owns
// org.bluez on a bus (a private dbus-daemon), exports an adapter and
// devices with BlueZ's interfaces and signals, and talks to the
// registered pairing agent the way bluetoothd does, for each pairing
// method. It is not a Bluetooth stack: nothing reaches a radio.
package fakebluez

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

const (
	dest       = "org.bluez"
	adapterIf  = "org.bluez.Adapter1"
	deviceIf   = "org.bluez.Device1"
	batteryIf  = "org.bluez.Battery1"
	agentMgrIf = "org.bluez.AgentManager1"
	agentIf    = "org.bluez.Agent1"
	objMgrIf   = "org.freedesktop.DBus.ObjectManager"
	propsIf    = "org.freedesktop.DBus.Properties"
	// AdapterPath is the fake's only adapter.
	AdapterPath = dbus.ObjectPath("/org/bluez/hci0")
)

// Pairing methods a device uses when the person pairs with it.
const (
	PairConfirm        = "confirm"         // RequestConfirmation
	PairPasskey        = "passkey"         // RequestPasskey
	PairPin            = "pin"             // RequestPinCode
	PairDisplayPasskey = "display-passkey" // DisplayPasskey
	PairDisplayPin     = "display-pin"     // DisplayPinCode
	PairJustWorks      = "just-works"      // no question
)

// Device is one fake device.
type Device struct {
	Address string // "AA:BB:CC:DD:EE:01"
	Name    string
	Icon    string
	Paired  bool
	Trusted bool
	// Connected and Battery (-1: no Battery1).
	Connected bool
	Battery   int
	RSSI      int16
	// Method is how pairing goes; Code is the passkey the device shows or
	// expects (display, passkey) or its PIN.
	Method string
	Code   uint32
	Pin    string
	// Nearby: the device shows up only while discovering.
	Nearby bool
	// FailConnect makes Connect fail as an out of range device does.
	FailConnect bool
	shown       bool
}

// Fake is the fake bluetoothd.
type Fake struct {
	Bus *dbus.Conn

	mu           sync.Mutex
	powered      bool
	discoverable bool
	discovering  bool
	timeout      uint32
	devs         map[dbus.ObjectPath]*Device
	agentOwner   string
	agentPath    dbus.ObjectPath
	// Blocked makes powering on fail as rfkill does.
	Blocked bool
	// DisplayDelay is how long a device takes to type a code shown to the
	// person (0: 300 ms).
	DisplayDelay time.Duration
	// Answers records what the agent answered, by method.
	Answers []string
}

// DevicePath is a device's object path.
func DevicePath(addr string) dbus.ObjectPath {
	return AdapterPath + "/dev_" + dbus.ObjectPath(strings.ReplaceAll(strings.ToUpper(addr), ":", "_"))
}

// New starts the fake on bus: it takes org.bluez and exports its objects.
func New(ctx context.Context, bus *dbus.Conn, powered bool, devs []*Device) (*Fake, error) {
	f := &Fake{Bus: bus, powered: powered, timeout: 180, devs: map[dbus.ObjectPath]*Device{}}
	for _, d := range devs {
		if d.Battery == 0 {
			d.Battery = -1
		}
		d.shown = !d.Nearby
		f.devs[DevicePath(d.Address)] = d
	}
	bus.Export("/", objMgrIf, f.objMgr)
	bus.Export(AdapterPath, adapterIf, f.adapter)
	bus.Export(AdapterPath, propsIf, f.props)
	bus.Export("/org/bluez", agentMgrIf, f.agentMgr)
	for p := range f.devs {
		bus.Export(p, deviceIf, f.device)
		bus.Export(p, propsIf, f.props)
	}
	body, err := bus.Call(ctx, dbus.BusName, dbus.BusPath, dbus.BusName, "RequestName", "su", dest, uint32(4))
	if err != nil {
		return nil, err
	}
	if len(body) != 1 || body[0] != uint32(1) {
		return nil, fmt.Errorf("fakebluez: org.bluez is taken (%v)", body)
	}
	return f, nil
}

func v(x any) dbus.Variant { return dbus.MakeVariant(x) }

func (f *Fake) adapterProps() map[string]dbus.Variant {
	ps := "off"
	if f.powered {
		ps = "on"
	} else if f.Blocked {
		ps = "off-blocked"
	}
	return map[string]dbus.Variant{
		"Address": v("00:11:22:33:44:55"), "Name": v("basalt"), "Alias": v("basalt-laptop"), "Powered": v(f.powered),
		"PowerState": v(ps), "Discoverable": v(f.discoverable), "Discovering": v(f.discovering), "Pairable": v(true),
		"DiscoverableTimeout": v(f.timeout),
	}
}

func (f *Fake) deviceProps(d *Device) map[string]dbus.Variant {
	m := map[string]dbus.Variant{
		"Address": v(d.Address), "Alias": v(d.Name), "Icon": v(d.Icon), "Paired": v(d.Paired), "Bonded": v(d.Paired),
		"Trusted": v(d.Trusted), "Connected": v(d.Connected), "Blocked": v(false), "Adapter": v(AdapterPath),
		"ServicesResolved": v(d.Connected),
	}
	if d.Name != "" {
		m["Name"] = v(d.Name)
	} else {
		m["Alias"] = v(strings.ReplaceAll(d.Address, ":", "-"))
	}
	if d.RSSI != 0 && f.discovering {
		m["RSSI"] = v(d.RSSI)
	}
	return m
}

func (f *Fake) objects() map[dbus.ObjectPath]map[string]map[string]dbus.Variant {
	out := map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
		AdapterPath: {adapterIf: f.adapterProps()},
	}
	for p, d := range f.devs {
		if !d.shown {
			continue
		}
		ifs := map[string]map[string]dbus.Variant{deviceIf: f.deviceProps(d)}
		if d.Battery >= 0 {
			ifs[batteryIf] = map[string]dbus.Variant{"Percentage": v(byte(d.Battery))}
		}
		out[p] = ifs
	}
	return out
}

func (f *Fake) objMgr(m *dbus.Message) (string, []any, error) {
	if m.Member != "GetManagedObjects" {
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return "a{oa{sa{sv}}}", []any{f.objects()}, nil
}

func (f *Fake) changed(path dbus.ObjectPath, iface string, props map[string]dbus.Variant) {
	_ = f.Bus.Emit(path, propsIf, "PropertiesChanged", "sa{sv}as", iface, props, []string{})
}

func (f *Fake) props(m *dbus.Message) (string, []any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all map[string]dbus.Variant
	iface := ""
	if len(m.Body) > 0 {
		iface, _ = m.Body[0].(string)
	}
	d := f.devs[m.Path]
	switch {
	case m.Path == AdapterPath && iface == adapterIf:
		all = f.adapterProps()
	case d != nil && iface == deviceIf:
		all = f.deviceProps(d)
	default:
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Message: "no such interface"}
	}
	switch m.Member {
	case "GetAll":
		return "a{sv}", []any{all}, nil
	case "Get":
		name, _ := m.Body[1].(string)
		val, ok := all[name]
		if !ok {
			return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Message: "no such property"}
		}
		return "v", []any{val}, nil
	case "Set":
		if m.Signature != "ssv" {
			return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs"}
		}
		name, _ := m.Body[1].(string)
		val, _ := m.Body[2].(dbus.Variant)
		return f.set(m.Path, d, iface, name, val.Value)
	}
	return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
}

func (f *Fake) set(path dbus.ObjectPath, d *Device, iface, name string, val any) (string, []any, error) {
	bad := &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Message: "bad value"}
	switch {
	case iface == adapterIf && name == "Powered":
		on, ok := val.(bool)
		if !ok {
			return "", nil, bad
		}
		if on && f.Blocked {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.Failed", Message: "Blocked through rfkill"}
		}
		f.powered = on
		if !on {
			f.discovering, f.discoverable = false, false
			for p, x := range f.devs {
				if x.Connected {
					x.Connected = false
					go f.changed(p, deviceIf, map[string]dbus.Variant{"Connected": v(false)})
				}
			}
		}
		go f.changed(path, adapterIf, map[string]dbus.Variant{"Powered": v(on), "Discovering": v(f.discovering), "Discoverable": v(f.discoverable)})
	case iface == adapterIf && name == "Discoverable":
		on, ok := val.(bool)
		if !ok {
			return "", nil, bad
		}
		if !f.powered {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.NotReady", Message: "Resource Not Ready"}
		}
		f.discoverable = on
		go f.changed(path, adapterIf, map[string]dbus.Variant{"Discoverable": v(on)})
	case iface == adapterIf && name == "DiscoverableTimeout":
		t, ok := val.(uint32)
		if !ok {
			return "", nil, bad
		}
		f.timeout = t
	case d != nil && iface == deviceIf && name == "Trusted":
		on, ok := val.(bool)
		if !ok {
			return "", nil, bad
		}
		d.Trusted = on
		go f.changed(path, deviceIf, map[string]dbus.Variant{"Trusted": v(on)})
	default:
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.PropertyReadOnly", Message: name}
	}
	return "", nil, nil
}

func (f *Fake) adapter(m *dbus.Message) (string, []any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch m.Member {
	case "StartDiscovery":
		if !f.powered {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.NotReady", Message: "Resource Not Ready"}
		}
		f.discovering = true
		go f.changed(AdapterPath, adapterIf, map[string]dbus.Variant{"Discovering": v(true)})
		// Nearby devices show up a moment later, as radios answer.
		go func() {
			time.Sleep(200 * time.Millisecond)
			f.mu.Lock()
			var added []dbus.ObjectPath
			for p, d := range f.devs {
				if !d.shown && f.discovering {
					d.shown = true
					added = append(added, p)
				}
			}
			sort.Slice(added, func(i, j int) bool { return added[i] < added[j] })
			objs := f.objects()
			f.mu.Unlock()
			for _, p := range added {
				_ = f.Bus.Emit("/", objMgrIf, "InterfacesAdded", "oa{sa{sv}}", p, objs[p])
			}
		}()
	case "StopDiscovery":
		f.discovering = false
		go f.changed(AdapterPath, adapterIf, map[string]dbus.Variant{"Discovering": v(false)})
	case "RemoveDevice":
		p, _ := m.Body[0].(dbus.ObjectPath)
		d := f.devs[p]
		if d == nil || !d.shown {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.DoesNotExist", Message: "Does Not Exist"}
		}
		d.Paired, d.Trusted, d.Connected = false, false, false
		d.shown = d.Nearby && f.discovering
		go func() {
			_ = f.Bus.Emit("/", objMgrIf, "InterfacesRemoved", "oas", p, []string{deviceIf, batteryIf})
		}()
	default:
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
	}
	return "", nil, nil
}

func (f *Fake) agentMgr(m *dbus.Message) (string, []any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch m.Member {
	case "RegisterAgent":
		p, _ := m.Body[0].(dbus.ObjectPath)
		if f.agentOwner != "" && f.agentOwner != m.Sender {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.AlreadyExists"}
		}
		f.agentOwner, f.agentPath = m.Sender, p
	case "RequestDefaultAgent", "UnregisterAgent":
	default:
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
	}
	return "", nil, nil
}

// Agent is the registered agent's connection and path ("" before one).
func (f *Fake) Agent() (string, dbus.ObjectPath) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.agentOwner, f.agentPath
}

// callAgent calls the registered agent as bluetoothd does.
func (f *Fake) callAgent(ctx context.Context, member, sig string, args ...any) ([]any, error) {
	owner, path := f.Agent()
	if owner == "" {
		return nil, errors.New("no agent")
	}
	return f.Bus.Call(ctx, owner, path, agentIf, member, sig, args...)
}

func (f *Fake) record(s string) {
	f.mu.Lock()
	f.Answers = append(f.Answers, s)
	f.mu.Unlock()
}

func (f *Fake) device(m *dbus.Message) (string, []any, error) {
	f.mu.Lock()
	d := f.devs[m.Path]
	powered := f.powered
	f.mu.Unlock()
	if d == nil || !d.shown {
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownObject"}
	}
	switch m.Member {
	case "Pair":
		if !powered {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.NotReady", Message: "Resource Not Ready"}
		}
		if d.Paired {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.AlreadyExists", Message: "Already Exists"}
		}
		if err := f.pair(m.Path, d); err != nil {
			return "", nil, err
		}
		f.mu.Lock()
		d.Paired = true
		f.mu.Unlock()
		f.changed(m.Path, deviceIf, map[string]dbus.Variant{"Paired": v(true), "Bonded": v(true)})
		return "", nil, nil
	case "CancelPairing":
		_, _ = f.callAgent(context.Background(), "Cancel", "")
		return "", nil, nil
	case "Connect":
		if !powered {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.NotReady", Message: "Resource Not Ready"}
		}
		if d.FailConnect {
			return "", nil, &dbus.Error{Name: "org.bluez.Error.Failed", Message: "br-connection-page-timeout"}
		}
		f.mu.Lock()
		d.Connected = true
		f.mu.Unlock()
		f.changed(m.Path, deviceIf, map[string]dbus.Variant{"Connected": v(true), "ServicesResolved": v(true)})
		return "", nil, nil
	case "Disconnect":
		f.mu.Lock()
		d.Connected = false
		f.mu.Unlock()
		f.changed(m.Path, deviceIf, map[string]dbus.Variant{"Connected": v(false), "ServicesResolved": v(false)})
		return "", nil, nil
	}
	return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
}

// pair talks to the agent for the device's pairing method.
func (f *Fake) pair(path dbus.ObjectPath, d *Device) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	refused := &dbus.Error{Name: "org.bluez.Error.AuthenticationFailed", Message: "Authentication Failed"}
	switch d.Method {
	case PairConfirm:
		_, err := f.callAgent(ctx, "RequestConfirmation", "ou", path, d.Code)
		f.record(fmt.Sprintf("confirm %v", err == nil))
		if err != nil {
			if dbus.ErrorName(err) == "org.bluez.Error.Canceled" {
				return &dbus.Error{Name: "org.bluez.Error.AuthenticationCanceled", Message: "Authentication Canceled"}
			}
			return &dbus.Error{Name: "org.bluez.Error.AuthenticationRejected", Message: "Authentication Rejected"}
		}
	case PairPasskey:
		body, err := f.callAgent(ctx, "RequestPasskey", "o", path)
		if err != nil || len(body) != 1 {
			f.record("passkey refused")
			return refused
		}
		pk, _ := body[0].(uint32)
		f.record(fmt.Sprintf("passkey %06d", pk))
		if pk != d.Code {
			return refused
		}
	case PairPin:
		body, err := f.callAgent(ctx, "RequestPinCode", "o", path)
		if err != nil || len(body) != 1 {
			f.record("pin refused")
			return refused
		}
		pin, _ := body[0].(string)
		f.record("pin " + pin)
		if pin != d.Pin {
			return refused
		}
	case PairDisplayPasskey:
		if _, err := f.callAgent(ctx, "DisplayPasskey", "ouq", path, d.Code, uint16(0)); err != nil {
			return refused
		}
		// The person types it on the device (DisplayDelay, so a lab can
		// see the code shown).
		time.Sleep(f.displayDelay())
		_, _ = f.callAgent(ctx, "DisplayPasskey", "ouq", path, d.Code, uint16(6))
		time.Sleep(100 * time.Millisecond)
		_, _ = f.callAgent(ctx, "Cancel", "")
		f.record("display-passkey")
	case PairDisplayPin:
		if _, err := f.callAgent(ctx, "DisplayPinCode", "os", path, d.Pin); err != nil {
			return refused
		}
		time.Sleep(f.displayDelay())
		_, _ = f.callAgent(ctx, "Cancel", "")
		f.record("display-pin")
	}
	return nil
}

func (f *Fake) displayDelay() time.Duration {
	if f.DisplayDelay > 0 {
		return f.DisplayDelay
	}
	return 300 * time.Millisecond
}

// IncomingPair is a device that asks to pair by itself (RequestAuthorization):
// it returns whether the agent allowed it.
func (f *Fake) IncomingPair(ctx context.Context, addr string) (bool, error) {
	_, err := f.callAgent(ctx, "RequestAuthorization", "o", DevicePath(addr))
	f.record(fmt.Sprintf("authorize %v", err == nil))
	if dbus.ErrorName(err) == "org.bluez.Error.Rejected" || dbus.ErrorName(err) == "org.bluez.Error.Canceled" {
		return false, nil
	}
	return err == nil, err
}

// IncomingService is a device that asks to use a service (AuthorizeService).
func (f *Fake) IncomingService(ctx context.Context, addr, uuid string) (bool, error) {
	_, err := f.callAgent(ctx, "AuthorizeService", "os", DevicePath(addr), uuid)
	f.record(fmt.Sprintf("service %v", err == nil))
	if dbus.ErrorName(err) == "org.bluez.Error.Rejected" || dbus.ErrorName(err) == "org.bluez.Error.Canceled" {
		return false, nil
	}
	return err == nil, err
}

// SetBattery changes a device's battery and signals it.
func (f *Fake) SetBattery(addr string, pc int) {
	p := DevicePath(addr)
	f.mu.Lock()
	if d := f.devs[p]; d != nil {
		d.Battery = pc
	}
	f.mu.Unlock()
	f.changed(p, batteryIf, map[string]dbus.Variant{"Percentage": v(byte(pc))})
}
