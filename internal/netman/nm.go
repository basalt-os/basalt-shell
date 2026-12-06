// Package netman is the desktop's view of NetworkManager over D-Bus:
// the wired and Wi-Fi devices, the networks in range, the saved
// connections (VPN and WireGuard among them) and what is active, the
// person's actions on them, the reasons activations fail, and a secret
// agent that answers NetworkManager when a connection needs a password
// it does not hold (from the person's keyring, or by asking the person
// in the shell).
//
// Nothing here runs nmcli: the daemon talks to NetworkManager itself
// (internal/dbus). Importing a VPN file is the one exception, in
// internal/shell, because the parsers of .ovpn files live in the VPN
// plugins' libraries, which only libnm clients load.
package netman

import (
	"context"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// NetworkManager's D-Bus names.
const (
	NMDest        = "org.freedesktop.NetworkManager"
	NMPath        = dbus.ObjectPath("/org/freedesktop/NetworkManager")
	NMIf          = "org.freedesktop.NetworkManager"
	SettingsPath  = dbus.ObjectPath("/org/freedesktop/NetworkManager/Settings")
	SettingsIf    = "org.freedesktop.NetworkManager.Settings"
	ConnIf        = "org.freedesktop.NetworkManager.Settings.Connection"
	ActiveIf      = "org.freedesktop.NetworkManager.Connection.Active"
	VPNConnIf     = "org.freedesktop.NetworkManager.VPN.Connection"
	DeviceIf      = "org.freedesktop.NetworkManager.Device"
	WiredIf       = "org.freedesktop.NetworkManager.Device.Wired"
	WirelessIf    = "org.freedesktop.NetworkManager.Device.Wireless"
	APIf          = "org.freedesktop.NetworkManager.AccessPoint"
	AgentMgrPath  = dbus.ObjectPath("/org/freedesktop/NetworkManager/AgentManager")
	AgentMgrIf    = "org.freedesktop.NetworkManager.AgentManager"
	SecretAgentIf = "org.freedesktop.NetworkManager.SecretAgent"
	AgentPath     = dbus.ObjectPath("/org/freedesktop/NetworkManager/SecretAgent")
)

// Bus is what netman needs of a bus connection (*dbus.Conn; a fake
// NetworkManager in the tests).
type Bus interface {
	Call(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error)
	CallInteractive(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error)
	GetAll(ctx context.Context, dest string, path dbus.ObjectPath, iface string) (map[string]any, error)
}

// Device types (NMDeviceType).
const (
	devEthernet  = 1
	devWifi      = 2
	devWireGuard = 29
	devLoopback  = 32
)

// Device states (NMDeviceState).
const (
	devStateUnmanaged    = 10
	devStateUnavailable  = 20
	devStateDisconnected = 30
	devStatePrepare      = 40
	devStateNeedAuth     = 60
	devStateActivated    = 100
	devStateDeactivating = 110
	devStateFailed       = 120
)

// Active connection states (NMActiveConnectionState).
const (
	acActivating   = 1
	acActivated    = 2
	acDeactivating = 3
	acDeactivated  = 4
)

// VPN connection states (NMVpnConnectionState).
const (
	vpnActivated = 5
	vpnFailed    = 6
	vpnStopped   = 7
)

// Secret flags (NMSettingSecretFlags).
const (
	SecretAgentOwned  = 0x1
	SecretNotSaved    = 0x2
	SecretNotRequired = 0x4
)

// GetSecrets flags (NMSecretAgentGetSecretsFlags).
const (
	GetAllowInteraction = 0x1
	GetRequestNew       = 0x2
	GetUserRequested    = 0x4
	GetOnlySystem       = 0x80000000
	GetNoErrors         = 0x40000000
)

// Settings is a connection's settings as NetworkManager sends them
// (a{sa{sv}}, values unwrapped from their variants by asSettings).
type Settings map[string]map[string]any

// asSettings turns a decoded a{sa{sv}} into Settings.
func asSettings(v any) Settings {
	out := Settings{}
	m, _ := v.(map[string]any)
	for name, sv := range m {
		props := map[string]any{}
		pm, _ := sv.(map[string]any)
		for k, x := range pm {
			if vv, ok := x.(dbus.Variant); ok {
				props[k] = vv.Value
			} else {
				props[k] = x
			}
		}
		out[name] = props
	}
	return out
}

// Str is a string property of a setting ("" when missing).
func (s Settings) Str(setting, key string) string {
	v, _ := s[setting][key].(string)
	return v
}

// Map is an a{ss} property (vpn.data, vpn.secrets).
func (s Settings) Map(setting, key string) map[string]string {
	out := map[string]string{}
	m, _ := s[setting][key].(map[string]any)
	for k, v := range m {
		if str, ok := v.(string); ok {
			out[k] = str
		}
	}
	return out
}

// Bool is a boolean property with a default.
func (s Settings) Bool(setting, key string, def bool) bool {
	if v, ok := s[setting][key].(bool); ok {
		return v
	}
	return def
}

// ID, UUID and Type of the connection.
func (s Settings) ID() string   { return s.Str("connection", "id") }
func (s Settings) UUID() string { return s.Str("connection", "uuid") }
func (s Settings) Type() string { return s.Str("connection", "type") }

// Kind is the connection's kind for people: wired, wifi, vpn, wireguard
// or other.
func (s Settings) Kind() string { return kindOf(s.Type()) }

func kindOf(t string) string {
	switch t {
	case "802-3-ethernet", "ethernet":
		return "wired"
	case "802-11-wireless", "wifi":
		return "wifi"
	case "vpn":
		return "vpn"
	case "wireguard":
		return "wireguard"
	case "loopback":
		return "loopback"
	}
	return "other"
}

// VPNPlugin is the short name of a VPN connection's plugin ("openvpn"
// for org.freedesktop.NetworkManager.openvpn).
func (s Settings) VPNPlugin() string {
	st := s.Str("vpn", "service-type")
	if i := strings.LastIndex(st, "."); i >= 0 {
		return st[i+1:]
	}
	return st
}

// SSID of a Wi-Fi connection (as text; non-UTF-8 bytes are replaced).
func (s Settings) SSID() string {
	b, _ := s["802-11-wireless"]["ssid"].([]byte)
	return strings.ToValidUTF8(string(b), "�")
}

// toVariants turns Settings back into the D-Bus shape for an update.
func toVariants(s Settings) (map[string]map[string]dbus.Variant, error) {
	out := map[string]map[string]dbus.Variant{}
	for name, props := range s {
		m := map[string]dbus.Variant{}
		for k, v := range props {
			vv, err := variantOf(v)
			if err != nil {
				return nil, err
			}
			m[k] = vv
		}
		out[name] = m
	}
	return out, nil
}

// sigOf names the signature of a decoded value (the shapes decoding
// produces), so settings read from NetworkManager can be sent back.
func sigOf(v any) (string, bool) {
	switch x := v.(type) {
	case byte:
		return "y", true
	case bool:
		return "b", true
	case int16:
		return "n", true
	case uint16:
		return "q", true
	case int32:
		return "i", true
	case uint32:
		return "u", true
	case int64:
		return "x", true
	case uint64:
		return "t", true
	case float64:
		return "d", true
	case string:
		return "s", true
	case dbus.ObjectPath:
		return "o", true
	case dbus.Signature:
		return "g", true
	case dbus.Variant:
		return "v", true
	case []byte:
		return "ay", true
	case map[string]any:
		// a{ss} or a{sv}: string values, or variants.
		vs := "s"
		for _, e := range x {
			if _, ok := e.(dbus.Variant); ok {
				vs = "v"
			}
			break
		}
		return "a{s" + vs + "}", true
	case []any:
		// An array: the element signature from the first element (empty
		// arrays are dropped by the caller).
		if len(x) == 0 {
			return "", false
		}
		es, ok := sigOf(x[0])
		if !ok {
			return "", false
		}
		return "a" + es, true
	}
	return "", false
}

func variantOf(v any) (dbus.Variant, error) {
	if vv, ok := v.(dbus.Variant); ok {
		return vv, nil
	}
	s, ok := sigOf(v)
	if !ok {
		return dbus.Variant{}, errUnsupported
	}
	return dbus.Variant{Sig: dbus.Signature(s), Value: v}, nil
}
