package netman

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

var errUnsupported = errors.New("a setting of an unsupported type")

// State is what the panel, quick settings and Settings, Network show.
// It never carries a secret.
type State struct {
	// Available: NetworkManager answers. Without it the rest is empty.
	Available    bool   `json:"available"`
	Networking   bool   `json:"networking"`
	Connectivity string `json:"connectivity"` // full, limited, portal, none, unknown
	// Primary is the kind of the connection that carries the default
	// route: wired, wifi, vpn, wireguard, other, or "" when offline.
	Primary   string       `json:"primary"`
	PrimaryID string       `json:"primary_id"`
	Wired     []Wired      `json:"wired"`
	Wifi      *Wifi        `json:"wifi"`
	VPN       []Conn       `json:"vpn"`
	VPNActive int          `json:"vpn_active"`
	Conns     []Conn       `json:"connections"`
	devices   []deviceInfo // for actions
	actives   map[string]activeInfo
}

// Wired is an Ethernet device.
type Wired struct {
	Device     string `json:"device"`
	State      string `json:"state"` // connected, connecting, disconnected, unavailable (no cable), unmanaged
	Carrier    bool   `json:"carrier"`
	Speed      uint32 `json:"speed"`
	Connection string `json:"connection"`
	UUID       string `json:"uuid"`
}

// Wifi is the first Wi-Fi device.
type Wifi struct {
	Device   string    `json:"device"`
	Enabled  bool      `json:"enabled"`  // the radio (software switch)
	Hardware bool      `json:"hardware"` // the hardware switch allows it
	State    string    `json:"state"`
	Active   string    `json:"active"` // the SSID in use
	Networks []Network `json:"networks"`
}

// Network is one network in range (the strongest access point of each
// name).
type Network struct {
	SSID       string `json:"ssid"`
	Signal     int    `json:"signal"`
	Security   string `json:"security"` // open, owe, wep, wpa-psk, sae, 802.1x
	Secure     bool   `json:"secure"`
	Enterprise bool   `json:"enterprise,omitempty"`
	Active     bool   `json:"active"`
	Known      bool   `json:"known"`
	UUID       string `json:"uuid,omitempty"`
	ap         dbus.ObjectPath
}

// Conn is a saved connection.
type Conn struct {
	UUID        string `json:"uuid"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`   // wired, wifi, vpn, wireguard, other
	Plugin      string `json:"plugin"` // openvpn, l2tp, ... (VPN only)
	State       string `json:"state"`  // off, connecting, on, disconnecting
	Device      string `json:"device,omitempty"`
	Autoconnect bool   `json:"autoconnect"`
	// Error: why the last activation of this connection failed, in the
	// person's language (cleared when it connects or is turned off).
	Error string `json:"error,omitempty"`
	// System: other people of this computer can use it (no permissions
	// list); Mine: only this person's (connection.permissions).
	Shared   bool   `json:"shared"`
	SSID     string `json:"ssid,omitempty"`
	Filename string `json:"-"`
	path     dbus.ObjectPath
	settings Settings
}

type deviceInfo struct {
	path   dbus.ObjectPath
	iface  string
	typ    uint32
	state  uint32
	active dbus.ObjectPath
}

type activeInfo struct {
	path  dbus.ObjectPath
	uuid  string
	state uint32
	vpn   bool
	vpnSt uint32
}

func u32(m map[string]any, k string) uint32 {
	switch v := m[k].(type) {
	case uint32:
		return v
	case int32:
		return uint32(v)
	case byte:
		return uint32(v)
	}
	return 0
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func path(m map[string]any, k string) dbus.ObjectPath {
	p, _ := m[k].(dbus.ObjectPath)
	return p
}

func paths(v any) []dbus.ObjectPath {
	var out []dbus.ObjectPath
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if p, ok := e.(dbus.ObjectPath); ok {
				out = append(out, p)
			}
		}
	case []dbus.ObjectPath:
		out = x
	}
	return out
}

func connectivityName(c uint32) string {
	switch c {
	case 1:
		return "none"
	case 2:
		return "portal"
	case 3:
		return "limited"
	case 4:
		return "full"
	}
	return "unknown"
}

func deviceStateName(st uint32) string {
	switch {
	case st == devStateActivated:
		return "connected"
	case st >= devStatePrepare && st < devStateActivated:
		return "connecting"
	case st == devStateDeactivating:
		return "disconnecting"
	case st == devStateUnavailable:
		return "unavailable"
	case st <= devStateUnmanaged:
		return "unmanaged"
	}
	return "disconnected"
}

func activeStateName(a activeInfo) string {
	if a.vpn {
		switch {
		case a.vpnSt == vpnActivated:
			return "on"
		case a.vpnSt >= 1 && a.vpnSt < vpnActivated:
			return "connecting"
		case a.vpnSt == vpnFailed || a.vpnSt == vpnStopped:
			return "off"
		}
	}
	switch a.state {
	case acActivating:
		return "connecting"
	case acActivated:
		return "on"
	case acDeactivating:
		return "disconnecting"
	}
	return "off"
}

// security classifies an access point from its flags.
func security(flags, wpa, rsn uint32) (sec string, secure, enterprise bool) {
	const (
		privacy  = 0x1
		mgmtPSK  = 0x100
		mgmt8021 = 0x200
		mgmtSAE  = 0x400
		mgmtOWE  = 0x800 | 0x1000
		suiteB   = 0x2000
	)
	all := wpa | rsn
	switch {
	case all&(mgmt8021|suiteB) != 0:
		return "802.1x", true, true
	case rsn&mgmtSAE != 0 && all&mgmtPSK == 0:
		return "sae", true, false
	case all&mgmtPSK != 0:
		return "wpa-psk", true, false
	case all&mgmtOWE != 0:
		return "owe", false, false
	case flags&privacy != 0 && all == 0:
		return "wep", true, false
	}
	return "open", false, false
}

// Snapshot reads NetworkManager's state.
func Snapshot(ctx context.Context, bus Bus) (State, error) {
	st := State{Connectivity: "unknown", Wired: []Wired{}, VPN: []Conn{}, Conns: []Conn{}, actives: map[string]activeInfo{}}
	nm, err := bus.GetAll(ctx, NMDest, NMPath, NMIf)
	if err != nil {
		return st, err
	}
	st.Available = true
	st.Networking, _ = nm["NetworkingEnabled"].(bool)
	st.Connectivity = connectivityName(u32(nm, "Connectivity"))
	wifiOn, _ := nm["WirelessEnabled"].(bool)
	wifiHW, _ := nm["WirelessHardwareEnabled"].(bool)
	primary := path(nm, "PrimaryConnection")

	// Active connections, by connection UUID.
	byPath := map[dbus.ObjectPath]activeInfo{}
	for _, ap := range paths(nm["ActiveConnections"]) {
		p, err := bus.GetAll(ctx, NMDest, ap, ActiveIf)
		if err != nil {
			continue // gone in the meantime
		}
		a := activeInfo{path: ap, uuid: str(p, "Uuid"), state: u32(p, "State")}
		a.vpn, _ = p["Vpn"].(bool)
		if a.vpn {
			if vp, err := bus.GetAll(ctx, NMDest, ap, VPNConnIf); err == nil {
				a.vpnSt = u32(vp, "VpnState")
			}
		}
		st.actives[a.uuid] = a
		byPath[ap] = a
	}

	// Saved connections.
	body, err := bus.Call(ctx, NMDest, SettingsPath, SettingsIf, "ListConnections", "")
	if err != nil {
		return st, err
	}
	var cpaths []dbus.ObjectPath
	if len(body) == 1 {
		cpaths = paths(body[0])
	}
	for _, cp := range cpaths {
		b, err := bus.Call(ctx, NMDest, cp, ConnIf, "GetSettings", "")
		if err != nil || len(b) != 1 {
			continue
		}
		s := asSettings(b[0])
		c := Conn{UUID: s.UUID(), Name: s.ID(), Kind: s.Kind(), Autoconnect: s.Bool("connection", "autoconnect", true), path: cp, settings: s, State: "off"}
		if c.Kind == "loopback" || c.UUID == "" {
			continue
		}
		if c.Kind == "vpn" {
			c.Plugin = s.VPNPlugin()
		}
		if c.Kind == "wifi" {
			c.SSID = s.SSID()
		}
		perms, _ := s["connection"]["permissions"].([]any)
		c.Shared = len(perms) == 0
		if props, err := bus.GetAll(ctx, NMDest, cp, ConnIf); err == nil {
			c.Filename = str(props, "Filename")
		}
		if a, ok := st.actives[c.UUID]; ok {
			c.State = activeStateName(a)
		}
		st.Conns = append(st.Conns, c)
	}
	sort.SliceStable(st.Conns, func(i, j int) bool {
		ki, kj := kindOrder(st.Conns[i].Kind), kindOrder(st.Conns[j].Kind)
		if ki != kj {
			return ki < kj
		}
		return strings.ToLower(st.Conns[i].Name) < strings.ToLower(st.Conns[j].Name)
	})
	known := map[string]string{} // SSID -> UUID
	for _, c := range st.Conns {
		if c.Kind == "vpn" || c.Kind == "wireguard" {
			st.VPN = append(st.VPN, c)
			if c.State == "on" {
				st.VPNActive++
			}
		}
		if c.Kind == "wifi" && c.SSID != "" {
			if _, seen := known[c.SSID]; !seen {
				known[c.SSID] = c.UUID
			}
		}
	}
	if a, ok := byPath[primary]; ok {
		for _, c := range st.Conns {
			if c.UUID == a.uuid {
				st.Primary, st.PrimaryID = c.Kind, c.Name
			}
		}
	}

	// Devices.
	db, err := bus.Call(ctx, NMDest, NMPath, NMIf, "GetDevices", "")
	if err != nil {
		return st, err
	}
	var dpaths []dbus.ObjectPath
	if len(db) == 1 {
		dpaths = paths(db[0])
	}
	for _, dp := range dpaths {
		p, err := bus.GetAll(ctx, NMDest, dp, DeviceIf)
		if err != nil {
			continue
		}
		d := deviceInfo{path: dp, iface: str(p, "Interface"), typ: u32(p, "DeviceType"), state: u32(p, "State"), active: path(p, "ActiveConnection")}
		st.devices = append(st.devices, d)
		connName, connUUID := "", ""
		if a, ok := byPath[d.active]; ok {
			connUUID = a.uuid
			for i := range st.Conns {
				if st.Conns[i].UUID == a.uuid {
					connName = st.Conns[i].Name
					st.Conns[i].Device = d.iface
				}
			}
		}
		switch d.typ {
		case devEthernet:
			w := Wired{Device: d.iface, State: deviceStateName(d.state), Connection: connName, UUID: connUUID}
			if wp, err := bus.GetAll(ctx, NMDest, dp, WiredIf); err == nil {
				w.Carrier, _ = wp["Carrier"].(bool)
				w.Speed = u32(wp, "Speed")
			}
			st.Wired = append(st.Wired, w)
		case devWifi:
			if st.Wifi != nil {
				continue // the first Wi-Fi device only
			}
			wf := &Wifi{Device: d.iface, Enabled: wifiOn, Hardware: wifiHW, State: deviceStateName(d.state), Networks: []Network{}}
			wp, _ := bus.GetAll(ctx, NMDest, dp, WirelessIf)
			activeAP := path(wp, "ActiveAccessPoint")
			if wifiOn {
				wf.Networks = accessPoints(ctx, bus, dp, activeAP, known)
				for _, n := range wf.Networks {
					if n.Active {
						wf.Active = n.SSID
					}
				}
			}
			st.Wifi = wf
		}
	}
	return st, nil
}

func kindOrder(k string) int {
	switch k {
	case "wired":
		return 0
	case "wifi":
		return 1
	case "vpn", "wireguard":
		return 2
	}
	return 3
}

func accessPoints(ctx context.Context, bus Bus, dev, activeAP dbus.ObjectPath, known map[string]string) []Network {
	b, err := bus.Call(ctx, NMDest, dev, WirelessIf, "GetAllAccessPoints", "")
	if err != nil || len(b) != 1 {
		return []Network{}
	}
	by := map[string]Network{}
	for _, ap := range paths(b[0]) {
		p, err := bus.GetAll(ctx, NMDest, ap, APIf)
		if err != nil {
			continue
		}
		raw, _ := p["Ssid"].([]byte)
		if len(raw) == 0 {
			continue // hidden network
		}
		ssid := strings.ToValidUTF8(string(raw), "�")
		strength, _ := p["Strength"].(byte)
		sec, secure, ent := security(u32(p, "Flags"), u32(p, "WpaFlags"), u32(p, "RsnFlags"))
		n := Network{SSID: ssid, Signal: int(strength), Security: sec, Secure: secure, Enterprise: ent, Active: ap == activeAP, ap: ap}
		n.UUID, n.Known = known[ssid], known[ssid] != ""
		if old, seen := by[ssid]; seen {
			n.Active = n.Active || old.Active
			if old.Signal > n.Signal {
				n.Signal, n.Security, n.Secure, n.Enterprise, n.ap = old.Signal, old.Security, old.Secure, old.Enterprise, old.ap
			}
		}
		by[ssid] = n
	}
	list := make([]Network, 0, len(by))
	for _, n := range by {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Active != list[j].Active {
			return list[i].Active
		}
		if list[i].Signal != list[j].Signal {
			return list[i].Signal > list[j].Signal
		}
		return strings.ToLower(list[i].SSID) < strings.ToLower(list[j].SSID)
	})
	return list
}

// Find is the saved connection with this UUID.
func (s State) Find(uuid string) (Conn, bool) {
	for _, c := range s.Conns {
		if c.UUID == uuid {
			return c, true
		}
	}
	return Conn{}, false
}

// Status is the coarse view agents may read: whether the computer is
// online and over what kind of link, and whether a VPN is up. No names,
// networks, addresses or settings.
type Status struct {
	Available    bool   `json:"available"`
	Online       bool   `json:"online"`
	Connectivity string `json:"connectivity"`
	Via          string `json:"via"` // wired, wifi, vpn, wireguard, other, ""
	VPN          bool   `json:"vpn"`
	WifiEnabled  bool   `json:"wifi_enabled"`
}

// Status of a state.
func (s State) Status() Status {
	st := Status{Available: s.Available, Connectivity: s.Connectivity, Via: s.Primary, VPN: s.VPNActive > 0}
	st.Online = s.Connectivity == "full" || s.Connectivity == "limited" || s.Connectivity == "portal" || s.Primary != ""
	if s.Wifi != nil {
		st.WifiEnabled = s.Wifi.Enabled
	}
	return st
}
