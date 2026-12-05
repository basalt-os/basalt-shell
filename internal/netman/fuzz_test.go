package netman

import (
	"testing"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// FuzzAgentHandle calls the secret agent's methods, as NetworkManager's
// connection, with arbitrary settings, hints and flags: a refusal or an
// answer, never a panic. (Wrong signatures and missing values are
// TestAgentHandle's.)
func FuzzAgentHandle(f *testing.F) {
	f.Add("GetSecrets", "vpn", "service-type", "org.freedesktop.NetworkManager.openvpn", "password", "x-vpn-message:Code", uint32(1), "/C/3")
	f.Add("GetSecrets", "802-11-wireless-security", "key-mgmt", "wpa-psk", "psk", "", uint32(4), "/C/1")
	f.Add("SaveSecrets", "vpn", "secrets", "s3cret", "password", "", uint32(0), "/C/3")
	f.Add("DeleteSecrets", "connection", "uuid", "u-1", "id", "", uint32(0), "")
	f.Add("CancelGetSecrets", "vpn", "", "", "", "", uint32(0), "/C/3")
	f.Fuzz(func(t *testing.T, member, setting, key, value, field, hint string, flags uint32, path string) {
		var seen []string
		kr := &fakeKeyring{items: map[string]string{}}
		a := agentFor(t, kr, &fakePrompter{cancel: true}, &seen)
		a.owner = func() string { return ":1.5" }
		conn := map[string]map[string]dbus.Variant{
			setting:      {key: dbus.MakeVariant(value), "data": dbus.MakeVariant(map[string]string{field: value})},
			"connection": {"uuid": dbus.MakeVariant(value), "id": dbus.MakeVariant(field), "type": dbus.MakeVariant(setting)},
		}
		m := &dbus.Message{Sender: ":1.5", Member: member}
		switch member {
		case "GetSecrets":
			m.Signature, m.Body = "a{sa{sv}}osasu", []any{conn, dbus.ObjectPath(path), setting, []any{hint, field}, flags}
		case "CancelGetSecrets":
			m.Signature, m.Body = "os", []any{dbus.ObjectPath(path), setting}
		default:
			m.Signature, m.Body = "a{sa{sv}}o", []any{conn, dbus.ObjectPath(path)}
		}
		_, _, _ = a.Handle(m)
	})
}
