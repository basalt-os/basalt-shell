package netman

import (
	"context"
	"errors"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// The person's actions. Each one asks NetworkManager, which checks them
// with polkit (network-control, settings.modify.own or .system: allowed to
// the person of the active local session on Fedora and Basalt OS).

// ErrNotFound is a connection that is not there (any more).
var ErrNotFound = errors.New("not found")

func (s State) device(iface string) (deviceInfo, bool) {
	for _, d := range s.devices {
		if d.iface == iface {
			return d, true
		}
	}
	return deviceInfo{}, false
}

// Activate brings a saved connection up. For a wired or Wi-Fi connection
// the device is the one it names or the first of its kind; a VPN or
// WireGuard connection picks its own. It returns the active connection's
// path.
func Activate(ctx context.Context, bus Bus, st State, uuid string) (dbus.ObjectPath, error) {
	c, ok := st.Find(uuid)
	if !ok {
		return "", ErrNotFound
	}
	dev, spec := dbus.ObjectPath("/"), dbus.ObjectPath("/")
	switch c.Kind {
	case "wired", "wifi":
		want := c.settings.Str("connection", "interface-name")
		typ := uint32(devEthernet)
		if c.Kind == "wifi" {
			typ = devWifi
		}
		for _, d := range st.devices {
			if d.typ == typ && (want == "" || d.iface == want) {
				dev = d.path
				break
			}
		}
		if dev == "/" {
			if c.Kind == "wifi" {
				return "", errors.New(i18n.G("This computer has no Wi-Fi adapter that works."))
			}
			return "", errors.New(i18n.G("There is no network cable port for this connection."))
		}
	}
	body, err := bus.CallInteractive(ctx, NMDest, NMPath, NMIf, "ActivateConnection", "ooo", c.path, dev, spec)
	if err != nil {
		return "", activationError(err)
	}
	if len(body) == 1 {
		p, _ := body[0].(dbus.ObjectPath)
		return p, nil
	}
	return "", nil
}

// Deactivate takes an active connection down.
func Deactivate(ctx context.Context, bus Bus, st State, uuid string) error {
	a, ok := st.actives[uuid]
	if !ok {
		return nil // already down
	}
	_, err := bus.CallInteractive(ctx, NMDest, NMPath, NMIf, "DeactivateConnection", "o", a.path)
	if err != nil && strings.Contains(dbus.ErrorName(err), "ConnectionNotActive") {
		return nil
	}
	return err
}

// Delete forgets a saved connection (and its secrets in NetworkManager;
// the agent forgets the keyring's copy when NetworkManager asks it to).
func Delete(ctx context.Context, bus Bus, st State, uuid string) error {
	c, ok := st.Find(uuid)
	if !ok {
		return ErrNotFound
	}
	_, err := bus.CallInteractive(ctx, NMDest, c.path, ConnIf, "Delete", "")
	return err
}

// SetAutoconnect turns automatic connection on or off. The update sends
// the settings as NetworkManager gave them, without secrets: it keeps the
// secrets it holds when an update carries none.
func SetAutoconnect(ctx context.Context, bus Bus, st State, uuid string, on bool) error {
	c, ok := st.Find(uuid)
	if !ok {
		return ErrNotFound
	}
	s := prepareUpdate(c.settings)
	s["connection"]["autoconnect"] = on
	v, err := toVariants(s)
	if err != nil {
		return err
	}
	// Saved to disk when it was, kept in memory when it was only there.
	flags := uint32(0x1)
	if c.Filename == "" {
		flags = 0x2
	}
	_, err = bus.CallInteractive(ctx, NMDest, c.path, ConnIf, "Update2", "a{sa{sv}}ua{sv}", v, flags, map[string]dbus.Variant{})
	return err
}

// prepareUpdate copies settings for an update: the deprecated forms of
// addresses, routes and DNS servers go (NetworkManager ignores the new
// "-data" forms when the old ones are sent), and so do empty arrays and
// values whose type cannot be named.
func prepareUpdate(in Settings) Settings {
	out := Settings{}
	for name, props := range in {
		m := map[string]any{}
		for k, v := range props {
			if (name == "ipv4" || name == "ipv6") && props[k+"-data"] != nil {
				continue
			}
			if _, ok := sigOf(v); !ok {
				continue
			}
			m[k] = v
		}
		out[name] = m
	}
	if out["connection"] == nil {
		out["connection"] = map[string]any{}
	}
	return out
}

// SetWifi turns the Wi-Fi radio on or off.
func SetWifi(ctx context.Context, bus Bus, on bool) error {
	_, err := bus.CallInteractive(ctx, NMDest, NMPath, dbus.PropertiesIf, "Set", "ssv", NMIf, "WirelessEnabled", dbus.MakeVariant(on))
	return err
}

// RequestScan asks the Wi-Fi device to look for networks again.
func RequestScan(ctx context.Context, bus Bus, st State) error {
	if st.Wifi == nil {
		return errors.New(i18n.G("This computer has no Wi-Fi adapter that works."))
	}
	d, ok := st.device(st.Wifi.Device)
	if !ok {
		return ErrNotFound
	}
	_, err := bus.CallInteractive(ctx, NMDest, d.path, WirelessIf, "RequestScan", "a{sv}", map[string]dbus.Variant{})
	return err
}

// ConnectWifi joins a network in range. A saved network is brought up
// (NetworkManager asks the agent for a password it lacks); a new one is
// added with the password, which NetworkManager keeps with the
// connection (only readable by root), as nm-connection-editor and nmcli
// do. It returns the UUID of the connection, the active connection's
// path and whether the connection is new.
func ConnectWifi(ctx context.Context, bus Bus, st State, ssid, password string) (string, dbus.ObjectPath, bool, error) {
	if st.Wifi == nil {
		return "", "", false, errors.New(i18n.G("This computer has no Wi-Fi adapter that works."))
	}
	var net *Network
	for i := range st.Wifi.Networks {
		if st.Wifi.Networks[i].SSID == ssid {
			net = &st.Wifi.Networks[i]
		}
	}
	if net == nil {
		return "", "", false, errors.New(i18n.G("That network is not in range any more."))
	}
	dev, ok := st.device(st.Wifi.Device)
	if !ok {
		return "", "", false, errors.New(i18n.G("This computer has no Wi-Fi adapter that works."))
	}
	if net.Known {
		c, ok := st.Find(net.UUID)
		if !ok {
			return "", "", false, ErrNotFound
		}
		body, err := bus.CallInteractive(ctx, NMDest, NMPath, NMIf, "ActivateConnection", "ooo", c.path, dev.path, net.ap)
		if err != nil {
			return net.UUID, "", false, activationError(err)
		}
		var active dbus.ObjectPath
		if len(body) == 1 {
			active, _ = body[0].(dbus.ObjectPath)
		}
		return net.UUID, active, false, nil
	}
	if net.Enterprise || net.Security == "wep" {
		return "", "", false, errors.New(i18n.G("%s uses a company login (802.1X) or WEP: join it in the network settings.", ssid))
	}
	if net.Secure && password == "" {
		return "", "", false, errors.New(i18n.G("%s needs a password.", ssid))
	}
	if net.Secure && !ValidWifiPassword(net.Security, password) {
		return "", "", false, errors.New(i18n.G("A Wi-Fi password has 8 to 63 characters (or 64 hexadecimal digits), on one line."))
	}
	s := map[string]map[string]dbus.Variant{
		"connection":      {"id": dbus.MakeVariant(ssid), "type": dbus.MakeVariant("802-11-wireless")},
		"802-11-wireless": {"ssid": dbus.MakeVariant([]byte(ssid)), "mode": dbus.MakeVariant("infrastructure")},
	}
	switch net.Security {
	case "wpa-psk", "sae":
		s["802-11-wireless-security"] = map[string]dbus.Variant{"key-mgmt": dbus.MakeVariant(net.Security), "psk": dbus.MakeVariant(password)}
	case "owe":
		s["802-11-wireless-security"] = map[string]dbus.Variant{"key-mgmt": dbus.MakeVariant("owe")}
	}
	body, err := bus.CallInteractive(ctx, NMDest, NMPath, NMIf, "AddAndActivateConnection", "a{sa{sv}}oo", s, dev.path, net.ap)
	if err != nil {
		return "", "", true, activationError(err)
	}
	uuid := ""
	var active dbus.ObjectPath
	if len(body) == 2 {
		active, _ = body[1].(dbus.ObjectPath)
	}
	if len(body) >= 1 {
		if cp, ok := body[0].(dbus.ObjectPath); ok {
			if b, err := bus.Call(ctx, NMDest, cp, ConnIf, "GetSettings", ""); err == nil && len(b) == 1 {
				uuid = asSettings(b[0]).UUID()
			}
		}
	}
	return uuid, active, true, nil
}

// ValidWifiPassword checks a password for a network's key management as
// NetworkManager does: WPA-PSK takes 8 to 63 bytes or 64 hexadecimal
// digits, WPA3-SAE 1 to 128 bytes; one line only.
func ValidWifiPassword(mgmt, pw string) bool {
	if strings.ContainsAny(pw, "\n\r\x00") {
		return false
	}
	if mgmt == "sae" {
		return len(pw) >= 1 && len(pw) <= 128
	}
	if len(pw) == 64 {
		for _, c := range pw {
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
		return true
	}
	return len(pw) >= 8 && len(pw) <= 63
}

// activationError turns NetworkManager's refusal into words for people.
func activationError(err error) error {
	name := dbus.ErrorName(err)
	switch {
	case strings.HasSuffix(name, ".PermissionDenied") || strings.HasSuffix(name, "AccessDenied"):
		return errors.New(i18n.G("You are not allowed to change this connection."))
	case strings.HasSuffix(name, ".UnknownConnection"), strings.HasSuffix(name, ".UnknownDevice"):
		return errors.New(i18n.G("That connection or device is not there any more."))
	case strings.HasSuffix(name, ".ConnectionActivating") || strings.HasSuffix(name, ".ConnectionAlreadyActive"):
		return errors.New(i18n.G("It is already connecting."))
	}
	var de *dbus.Error
	if errors.As(err, &de) && de.Message != "" {
		return errors.New(i18n.G("NetworkManager refused: %s", de.Message))
	}
	return err
}
