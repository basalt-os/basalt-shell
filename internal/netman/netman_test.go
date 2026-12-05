package netman

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/userunit"
)

// fakeNM is NetworkManager as the tests see it: objects with properties
// and the methods the package calls, answering like NetworkManager 1.56.
type fakeNM struct {
	mu      sync.Mutex
	props   map[dbus.ObjectPath]map[string]map[string]any // path -> interface -> props
	conns   map[dbus.ObjectPath]Settings
	devices []dbus.ObjectPath
	aps     map[dbus.ObjectPath][]dbus.ObjectPath
	calls   []string
	updated map[string]map[string]dbus.Variant
	flags   uint32
	fail    map[string]error // member -> error
}

func v(x any) dbus.Variant { return dbus.MakeVariant(x) }

func newFakeNM() *fakeNM {
	f := &fakeNM{props: map[dbus.ObjectPath]map[string]map[string]any{}, conns: map[dbus.ObjectPath]Settings{}, aps: map[dbus.ObjectPath][]dbus.ObjectPath{}, fail: map[string]error{}}
	f.set(NMPath, NMIf, map[string]any{"NetworkingEnabled": true, "WirelessEnabled": true, "WirelessHardwareEnabled": true,
		"Connectivity": uint32(4), "PrimaryConnection": dbus.ObjectPath("/A/1"), "ActiveConnections": []any{dbus.ObjectPath("/A/1"), dbus.ObjectPath("/A/2"), dbus.ObjectPath("/A/3")}})
	// Saved connections: a wired one, a Wi-Fi one, two VPNs, WireGuard.
	f.conns["/C/1"] = Settings{"connection": {"id": "Wired connection 1", "uuid": "u-wired", "type": "802-3-ethernet"}}
	f.conns["/C/2"] = Settings{"connection": {"id": "Home", "uuid": "u-home", "type": "802-11-wireless", "autoconnect": true},
		"802-11-wireless": {"ssid": []byte("Home")}, "802-11-wireless-security": {"key-mgmt": "wpa-psk"}}
	f.conns["/C/3"] = Settings{"connection": {"id": "Office", "uuid": "u-office", "type": "vpn", "autoconnect": false, "permissions": []any{"user:person:"}},
		"vpn":  {"service-type": "org.freedesktop.NetworkManager.openvpn", "data": map[string]any{"remote": "192.0.2.1", "password-flags": "1", "challenge-response-flags": "2"}},
		"ipv4": {"method": "auto", "dns": []any{uint32(0x01020304)}, "dns-data": []any{"4.3.2.1"}, "addresses": []any{}, "address-data": []any{}}}
	f.conns["/C/4"] = Settings{"connection": {"id": "Lab L2TP", "uuid": "u-l2tp", "type": "vpn", "autoconnect": false},
		"vpn": {"service-type": "org.freedesktop.NetworkManager.l2tp", "data": map[string]any{"gateway": "192.0.2.2", "password-flags": "0"}}}
	f.conns["/C/5"] = Settings{"connection": {"id": "wg0", "uuid": "u-wg", "type": "wireguard", "autoconnect": false},
		"wireguard": {"private-key-flags": uint32(1)}}
	f.conns["/C/6"] = Settings{"connection": {"id": "lo", "uuid": "u-lo", "type": "loopback"}}
	for p := range f.conns {
		f.set(p, ConnIf, map[string]any{"Filename": "/etc/NetworkManager/system-connections/x.nmconnection"})
	}
	f.set("/C/5", ConnIf, map[string]any{"Filename": ""})
	// Active: wired up, the office VPN connecting (needs its password),
	// WireGuard up.
	f.set("/A/1", ActiveIf, map[string]any{"Uuid": "u-wired", "State": uint32(2), "Vpn": false})
	f.set("/A/2", ActiveIf, map[string]any{"Uuid": "u-office", "State": uint32(1), "Vpn": true})
	f.set("/A/2", VPNConnIf, map[string]any{"VpnState": uint32(2)})
	f.set("/A/3", ActiveIf, map[string]any{"Uuid": "u-wg", "State": uint32(2), "Vpn": false})
	// Devices: Ethernet, Wi-Fi, loopback.
	f.devices = []dbus.ObjectPath{"/D/1", "/D/2", "/D/3"}
	f.set("/D/1", DeviceIf, map[string]any{"Interface": "enp1s0", "DeviceType": uint32(1), "State": uint32(100), "ActiveConnection": dbus.ObjectPath("/A/1")})
	f.set("/D/1", WiredIf, map[string]any{"Carrier": true, "Speed": uint32(1000)})
	f.set("/D/2", DeviceIf, map[string]any{"Interface": "wlp2s0", "DeviceType": uint32(2), "State": uint32(30), "ActiveConnection": dbus.ObjectPath("/")})
	f.set("/D/2", WirelessIf, map[string]any{"ActiveAccessPoint": dbus.ObjectPath("/")})
	f.set("/D/3", DeviceIf, map[string]any{"Interface": "lo", "DeviceType": uint32(32), "State": uint32(100)})
	// Access points: two of "Home" (the stronger wins), an open café, a
	// company network, a WPA3-only one, a hidden one.
	f.aps["/D/2"] = []dbus.ObjectPath{"/AP/1", "/AP/2", "/AP/3", "/AP/4", "/AP/5", "/AP/6"}
	f.set("/AP/1", APIf, map[string]any{"Ssid": []byte("Home"), "Strength": byte(40), "Flags": uint32(1), "WpaFlags": uint32(0), "RsnFlags": uint32(0x188)})
	f.set("/AP/2", APIf, map[string]any{"Ssid": []byte("Home"), "Strength": byte(80), "Flags": uint32(1), "WpaFlags": uint32(0), "RsnFlags": uint32(0x188)})
	f.set("/AP/3", APIf, map[string]any{"Ssid": []byte("Cafe"), "Strength": byte(60), "Flags": uint32(0), "WpaFlags": uint32(0), "RsnFlags": uint32(0)})
	f.set("/AP/4", APIf, map[string]any{"Ssid": []byte("Corp"), "Strength": byte(70), "Flags": uint32(1), "WpaFlags": uint32(0), "RsnFlags": uint32(0x288)})
	f.set("/AP/5", APIf, map[string]any{"Ssid": []byte("New"), "Strength": byte(50), "Flags": uint32(1), "WpaFlags": uint32(0), "RsnFlags": uint32(0x488)})
	f.set("/AP/6", APIf, map[string]any{"Ssid": []byte{}, "Strength": byte(90), "Flags": uint32(1), "RsnFlags": uint32(0x188)})
	return f
}

func (f *fakeNM) set(p dbus.ObjectPath, iface string, m map[string]any) {
	if f.props[p] == nil {
		f.props[p] = map[string]map[string]any{}
	}
	if f.props[p][iface] == nil {
		f.props[p][iface] = map[string]any{}
	}
	for k, x := range m {
		f.props[p][iface][k] = x
	}
}

func (f *fakeNM) GetAll(ctx context.Context, dest string, p dbus.ObjectPath, iface string) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.props[p][iface]
	if !ok {
		return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownObject"}
	}
	out := map[string]any{}
	for k, x := range m {
		out[k] = x
	}
	return out, nil
}

// wire turns Settings into what decoding a{sa{sv}} gives.
func wire(s Settings) map[string]any {
	out := map[string]any{}
	for name, props := range s {
		m := map[string]any{}
		for k, x := range props {
			sig, ok := sigOf(x)
			if !ok {
				sig = "as"
			}
			m[k] = dbus.Variant{Sig: dbus.Signature(sig), Value: x}
		}
		out[name] = m
	}
	return out
}

func (f *fakeNM) CallInteractive(ctx context.Context, dest string, p dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	return f.Call(ctx, dest, p, iface, member, sig, args...)
}

func (f *fakeNM) Call(ctx context.Context, dest string, p dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("%s %s %v", p, member, args))
	if err := f.fail[member]; err != nil {
		return nil, err
	}
	switch member {
	case "ListConnections":
		var out []any
		for i := 1; i <= 9; i++ {
			cp := dbus.ObjectPath(fmt.Sprintf("/C/%d", i))
			if _, ok := f.conns[cp]; ok {
				out = append(out, cp)
			}
		}
		return []any{out}, nil
	case "GetSettings":
		s, ok := f.conns[p]
		if !ok {
			return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownObject"}
		}
		return []any{wire(s)}, nil
	case "GetDevices":
		var out []any
		for _, d := range f.devices {
			out = append(out, d)
		}
		return []any{out}, nil
	case "GetAllAccessPoints":
		var out []any
		for _, a := range f.aps[p] {
			out = append(out, a)
		}
		return []any{out}, nil
	case "ActivateConnection":
		return []any{dbus.ObjectPath("/A/9")}, nil
	case "AddAndActivateConnection":
		f.conns["/C/9"] = Settings{"connection": {"id": "New", "uuid": "u-new", "type": "802-11-wireless"}}
		return []any{dbus.ObjectPath("/C/9"), dbus.ObjectPath("/A/9")}, nil
	case "DeactivateConnection", "Delete", "Set":
		return nil, nil
	case "Update2":
		f.updated, _ = args[0].(map[string]map[string]dbus.Variant)
		f.flags, _ = args[1].(uint32)
		return []any{map[string]any{}}, nil
	}
	return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: member}
}

func (f *fakeNM) called(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

func TestSnapshot(t *testing.T) {
	nm := newFakeNM()
	st, err := Snapshot(context.Background(), nm)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.Connectivity != "full" || st.Primary != "wired" || st.PrimaryID != "Wired connection 1" {
		t.Fatalf("summary: %+v", st)
	}
	if len(st.Wired) != 1 || st.Wired[0].State != "connected" || !st.Wired[0].Carrier || st.Wired[0].Connection != "Wired connection 1" {
		t.Fatalf("wired: %+v", st.Wired)
	}
	// The loopback connection is not listed; wired, Wi-Fi, then VPNs by name.
	var names []string
	for _, c := range st.Conns {
		names = append(names, c.Name+":"+c.Kind+":"+c.State)
	}
	if got := strings.Join(names, " "); got != "Wired connection 1:wired:on Home:wifi:off Lab L2TP:vpn:off Office:vpn:connecting wg0:wireguard:on" {
		t.Fatalf("connections: %s", got)
	}
	if len(st.VPN) != 3 || st.VPNActive != 1 {
		t.Fatalf("vpn: %+v active %d", st.VPN, st.VPNActive)
	}
	office, _ := st.Find("u-office")
	if office.Plugin != "openvpn" || office.Shared || office.Autoconnect {
		t.Fatalf("office: %+v", office)
	}
	l2tp, _ := st.Find("u-l2tp")
	if !l2tp.Shared {
		t.Fatal("a connection without permissions is shared")
	}
	w := st.Wifi
	if w == nil || w.Device != "wlp2s0" || !w.Enabled || w.State != "disconnected" {
		t.Fatalf("wifi: %+v", w)
	}
	var nets []string
	for _, n := range w.Networks {
		nets = append(nets, fmt.Sprintf("%s:%d:%s:%v:%v", n.SSID, n.Signal, n.Security, n.Known, n.Secure))
	}
	if got := strings.Join(nets, " "); got != "Home:80:wpa-psk:true:true Corp:70:802.1x:false:true Cafe:60:open:false:false New:50:sae:false:true" {
		t.Fatalf("networks: %s", got)
	}
	s := st.Status()
	if !s.Online || s.Via != "wired" || !s.VPN || !s.WifiEnabled {
		t.Fatalf("status: %+v", s)
	}

	// Wi-Fi off: no networks are listed.
	nm.set(NMPath, NMIf, map[string]any{"WirelessEnabled": false})
	st, _ = Snapshot(context.Background(), nm)
	if st.Wifi.Enabled || len(st.Wifi.Networks) != 0 {
		t.Fatalf("radio off: %+v", st.Wifi)
	}

	// NetworkManager not there.
	nm.fail["GetAll"] = errors.New("x")
	delete(nm.props, NMPath)
	st, err = Snapshot(context.Background(), nm)
	if err == nil || st.Available {
		t.Fatal("a state without NetworkManager")
	}
}

func TestSecurity(t *testing.T) {
	for _, c := range []struct {
		flags, wpa, rsn uint32
		want            string
	}{
		{0, 0, 0, "open"},
		{1, 0, 0, "wep"},
		{1, 0x188, 0, "wpa-psk"},
		{1, 0, 0x588, "wpa-psk"}, // WPA2 and WPA3 together: WPA2 is enough
		{1, 0, 0x488, "sae"},
		{1, 0, 0x288, "802.1x"},
		{0, 0, 0x800, "owe"},
	} {
		if got, _, _ := security(c.flags, c.wpa, c.rsn); got != c.want {
			t.Errorf("%x %x %x: %s, want %s", c.flags, c.wpa, c.rsn, got, c.want)
		}
	}
}

func TestActions(t *testing.T) {
	nm := newFakeNM()
	ctx := context.Background()
	st, _ := Snapshot(ctx, nm)

	// A VPN picks its own device.
	if p, err := Activate(ctx, nm, st, "u-l2tp"); err != nil || p != "/A/9" || !nm.called("/org/freedesktop/NetworkManager ActivateConnection [/C/4 / /]") {
		t.Fatalf("activate vpn: %v %v %v", p, err, nm.calls)
	}
	// A wired connection goes on the Ethernet device.
	if _, err := Activate(ctx, nm, st, "u-wired"); err != nil || !nm.called("ActivateConnection [/C/1 /D/1 /]") {
		t.Fatalf("activate wired: %v", err)
	}
	if _, err := Activate(ctx, nm, st, "u-none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if err := Deactivate(ctx, nm, st, "u-wg"); err != nil || !nm.called("DeactivateConnection [/A/3]") {
		t.Fatalf("deactivate: %v", err)
	}
	if err := Deactivate(ctx, nm, st, "u-l2tp"); err != nil {
		t.Fatalf("deactivate a connection that is down: %v", err)
	}
	if err := Delete(ctx, nm, st, "u-home"); err != nil || !nm.called("/C/2 Delete") {
		t.Fatalf("delete: %v", err)
	}

	// Autoconnect: the whole settings go back, without the deprecated
	// forms NetworkManager would prefer, and to disk.
	if err := SetAutoconnect(ctx, nm, st, "u-office", true); err != nil {
		t.Fatal(err)
	}
	if nm.updated["connection"]["autoconnect"].Value != true || nm.updated["connection"]["id"].Value != "Office" || nm.flags != 1 {
		t.Fatalf("update: %v flags %d", nm.updated["connection"], nm.flags)
	}
	if _, ok := nm.updated["ipv4"]["dns"]; ok {
		t.Fatal("the deprecated ipv4.dns was sent next to dns-data")
	}
	if nm.updated["ipv4"]["dns-data"].Sig != "as" || nm.updated["vpn"]["data"].Sig != "a{ss}" {
		t.Fatalf("types: %v %v", nm.updated["ipv4"]["dns-data"], nm.updated["vpn"]["data"])
	}
	if _, ok := nm.updated["ipv4"]["address-data"]; ok {
		t.Fatal("an empty array of unknown type was sent")
	}
	// A connection that lives in memory only stays there.
	if err := SetAutoconnect(ctx, nm, st, "u-wg", true); err != nil || nm.flags != 2 {
		t.Fatalf("in memory: %v %d", err, nm.flags)
	}

	// Wi-Fi: a saved network is brought up on its access point; a new
	// one is added with its password; a company network is refused.
	if uuid, active, isNew, err := ConnectWifi(ctx, nm, st, "Home", ""); err != nil || uuid != "u-home" || active != "/A/9" || isNew || !nm.called("ActivateConnection [/C/2 /D/2 /AP/2]") {
		t.Fatalf("known wifi: %v %v %v %v", uuid, active, isNew, err)
	}
	if _, _, _, err := ConnectWifi(ctx, nm, st, "New", ""); err == nil {
		t.Fatal("a protected network was joined without a password")
	}
	if _, _, _, err := ConnectWifi(ctx, nm, st, "New", "two\nlines"); err == nil {
		t.Fatal("a password of two lines was accepted")
	}
	if uuid, active, isNew, err := ConnectWifi(ctx, nm, st, "New", "correct horse"); err != nil || uuid != "u-new" || active != "/A/9" || !isNew {
		t.Fatalf("new wifi: %v %v %v %v", uuid, active, isNew, err)
	}
	if _, _, _, err := ConnectWifi(ctx, nm, st, "Corp", "x"); err == nil {
		t.Fatal("an 802.1X network was joined from the list")
	}
	if _, _, _, err := ConnectWifi(ctx, nm, st, "Gone", ""); err == nil {
		t.Fatal("a network out of range was joined")
	}
	nm.fail["ActivateConnection"] = &dbus.Error{Name: "org.freedesktop.NetworkManager.PermissionDenied", Message: "Not authorized"}
	if _, err := Activate(ctx, nm, st, "u-l2tp"); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("refused: %v", err)
	}
}

func TestMonitorFailures(t *testing.T) {
	m := NewMonitor()
	nm := newFakeNM()
	st, _ := Snapshot(context.Background(), nm)
	m.state = st
	m.Started("u-l2tp", "/A/7")
	// The VPN fails with a refused login.
	m.signal(&dbus.Message{Path: "/A/7", Interface: VPNConnIf, Member: "VpnStateChanged", Body: []any{uint32(6), uint32(10)}})
	got, _ := m.State().Find("u-l2tp")
	if !strings.Contains(got.Error, "login was refused") {
		t.Fatalf("failure: %q", got.Error)
	}
	var vpnErr string
	for _, c := range m.State().VPN {
		if c.UUID == "u-l2tp" {
			vpnErr = c.Error
		}
	}
	if vpnErr != got.Error {
		t.Fatal("the VPN list does not carry the failure")
	}
	// The person turning it off is not a failure; connecting clears it.
	m.signal(&dbus.Message{Path: "/A/7", Interface: ActiveIf, Member: "StateChanged", Body: []any{uint32(4), uint32(2)}})
	if got, _ := m.State().Find("u-l2tp"); got.Error == "" {
		t.Fatal("a user disconnect replaced the failure")
	}
	m.signal(&dbus.Message{Path: "/A/7", Interface: ActiveIf, Member: "StateChanged", Body: []any{uint32(2), uint32(1)}})
	if got, _ := m.State().Find("u-l2tp"); got.Error != "" {
		t.Fatal("connected, the failure stays")
	}
	// A timeout on another path that is not known is ignored.
	m.signal(&dbus.Message{Path: "/A/99", Interface: ActiveIf, Member: "StateChanged", Body: []any{uint32(4), uint32(6)}})
	// A connection that is on shows no error.
	m.Fail("u-wired", "x")
	if got, _ := m.State().Find("u-wired"); got.Error != "" {
		t.Fatal("an active connection shows an error")
	}
}

// fakeKeyring keeps secrets in memory.
type fakeKeyring struct {
	mu     sync.Mutex
	items  map[string]string // uuid/setting/key -> value
	stored []string
}

func (k *fakeKeyring) Lookup(ctx context.Context, uuid, setting string, interactive bool) (map[string]string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := map[string]string{}
	for key, val := range k.items {
		p := strings.SplitN(key, "/", 3)
		if p[0] == uuid && p[1] == setting {
			out[p[2]] = val
		}
	}
	return out, nil
}

func (k *fakeKeyring) Store(ctx context.Context, uuid, name, setting, key, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.items[uuid+"/"+setting+"/"+key] = value
	k.stored = append(k.stored, uuid+"/"+setting+"/"+key)
	return nil
}

func (k *fakeKeyring) Delete(ctx context.Context, uuid string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for key := range k.items {
		if strings.HasPrefix(key, uuid+"/") {
			delete(k.items, key)
		}
	}
	return nil
}

// fakePrompter answers with fixed values, or cancels, and records what it
// was asked.
type fakePrompter struct {
	answer Answer
	cancel bool
	wait   bool
	asked  []Prompt
}

func (p *fakePrompter) Ask(ctx context.Context, pr Prompt) (Answer, error) {
	p.asked = append(p.asked, pr)
	if p.wait {
		<-ctx.Done()
		return Answer{}, ErrCanceled
	}
	if p.cancel {
		return Answer{}, ErrCanceled
	}
	return p.answer, nil
}

// openvpnDialog stands in for nm-openvpn-auth-dialog in external UI mode:
// it asks for the password unless the keyring had it (or it is a retry),
// and for the challenge response every time.
func openvpnDialog(t *testing.T, seen *[]string) DialogRunner {
	return func(ctx context.Context, argv []string, input []byte) ([]byte, error) {
		*seen = append(*seen, strings.Join(argv, " "))
		in := string(input)
		if !strings.Contains(in, "DATA_KEY=remote\nDATA_VAL=192.0.2.1\n") || !strings.HasSuffix(in, "DONE\n\n") {
			t.Errorf("dialog input: %q", in)
		}
		pw := ""
		if strings.Contains(in, "SECRET_KEY=password\nSECRET_VAL=") {
			pw = strings.SplitN(strings.SplitN(in, "SECRET_KEY=password\nSECRET_VAL=", 2)[1], "\n", 2)[0]
		}
		retry := strings.Contains(strings.Join(argv, " "), " -r")
		return []byte(fmt.Sprintf("[VPN Plugin UI]\nVersion=2\nDescription=You need to authenticate to access the Virtual Private Network \\\"Office\\\".\nTitle=Authenticate VPN Office\n\n[password]\nValue=%s\nLabel=Password:\nIsSecret=true\nShouldAsk=%v\n\n[challenge-response]\nValue=\nLabel=Code:\nIsSecret=true\nShouldAsk=true\n", pw, pw == "" || retry)), nil
	}
}

func agentFor(t *testing.T, kr *fakeKeyring, pr *fakePrompter, seen *[]string) *Agent {
	return &Agent{Keyring: kr, Prompter: pr, Run: openvpnDialog(t, seen), Timeout: time.Second,
		Plugin: func(service string) (Plugin, bool) {
			if service == "org.freedesktop.NetworkManager.openvpn" {
				return Plugin{Name: "openvpn", Service: service, AuthDialog: "/usr/libexec/nm-openvpn-auth-dialog", ExternalUI: true, SupportHints: true}, true
			}
			return Plugin{}, false
		},
		Trust: func(string) error { return nil }}
}

func vpnSecretsOf(t *testing.T, out map[string]map[string]dbus.Variant) map[string]string {
	t.Helper()
	m, ok := out["vpn"]["secrets"].Value.(map[string]string)
	if !ok {
		t.Fatalf("no vpn secrets: %v", out)
	}
	return m
}

func TestAgentVPN(t *testing.T) {
	nm := newFakeNM()
	office := nm.conns["/C/3"]
	ctx := context.Background()
	var seen []string

	// The password is in the keyring (saved under GNOME): only the one
	// time code is asked; the stored password is never sent to the UI.
	kr := &fakeKeyring{items: map[string]string{"u-office/vpn/password": "s3cret"}}
	pr := &fakePrompter{answer: Answer{Values: map[string]string{"challenge-response": "123456"}}}
	a := agentFor(t, kr, pr, &seen)
	out, err := a.GetSecrets(ctx, office, "vpn", []string{"x-dynamic-challenge:abc"}, GetAllowInteraction|GetUserRequested)
	if err != nil {
		t.Fatal(err)
	}
	got := vpnSecretsOf(t, out)
	if got["password"] != "s3cret" || got["challenge-response"] != "123456" {
		t.Fatalf("secrets: %v", got)
	}
	if len(pr.asked) != 1 || len(pr.asked[0].Fields) != 1 || pr.asked[0].Fields[0].Key != "challenge-response" || pr.asked[0].Fields[0].Label != "Code:" {
		t.Fatalf("asked: %+v", pr.asked)
	}
	if pr.asked[0].Title != "Authenticate VPN Office" || !strings.Contains(pr.asked[0].Description, `"Office"`) {
		t.Fatalf("title: %+v", pr.asked[0])
	}
	if pr.asked[0].Fields[0].Remember {
		t.Fatal("a secret that is never saved (flags 2) offered to be remembered")
	}
	if !strings.Contains(seen[0], "--external-ui-mode -i -t x-dynamic-challenge:abc") || !strings.HasPrefix(seen[0], "/usr/libexec/nm-openvpn-auth-dialog -u u-office -n Office -s org.freedesktop.NetworkManager.openvpn") {
		t.Fatalf("argv: %s", seen[0])
	}
	for _, p := range pr.asked {
		for _, f := range p.Fields {
			if f.Value != "" {
				t.Fatal("a value went to the prompt")
			}
		}
	}

	// Nothing saved: the password and the code are asked; the password,
	// agent-owned, is kept when the person asks for it.
	kr = &fakeKeyring{items: map[string]string{}}
	pr = &fakePrompter{answer: Answer{Values: map[string]string{"password": "typed", "challenge-response": "654321"}, Remember: true}}
	a = agentFor(t, kr, pr, &seen)
	out, err = a.GetSecrets(ctx, office, "vpn", nil, GetAllowInteraction)
	if err != nil {
		t.Fatal(err)
	}
	if got := vpnSecretsOf(t, out); got["password"] != "typed" || got["challenge-response"] != "654321" {
		t.Fatalf("secrets: %v", got)
	}
	if len(pr.asked[0].Fields) != 2 || !pr.asked[0].Fields[0].Remember {
		t.Fatalf("fields: %+v", pr.asked[0].Fields)
	}
	if strings.Join(kr.stored, ",") != "u-office/vpn/password" {
		t.Fatalf("stored: %v (the code must never be stored)", kr.stored)
	}

	// A retry after a refused login asks again, even with a saved value.
	pr = &fakePrompter{answer: Answer{Values: map[string]string{"password": "again", "challenge-response": "1"}}}
	a = agentFor(t, &fakeKeyring{items: map[string]string{"u-office/vpn/password": "old"}}, pr, &seen)
	out, err = a.GetSecrets(ctx, office, "vpn", nil, GetAllowInteraction|GetRequestNew)
	if err != nil || vpnSecretsOf(t, out)["password"] != "again" || !pr.asked[0].Retry {
		t.Fatalf("retry: %v %v", err, pr.asked)
	}

	// Without permission to interact nothing is asked.
	pr = &fakePrompter{}
	a = agentFor(t, &fakeKeyring{items: map[string]string{}}, pr, &seen)
	if _, err := a.GetSecrets(ctx, office, "vpn", nil, 0); dbus.ErrorName(err) != errNoSecrets.Name || len(pr.asked) != 0 {
		t.Fatalf("non-interactive: %v %v", err, pr.asked)
	}
	// System-only requests are not for agents.
	if _, err := a.GetSecrets(ctx, office, "vpn", nil, GetAllowInteraction|GetOnlySystem); dbus.ErrorName(err) != errNoSecrets.Name {
		t.Fatalf("system only: %v", err)
	}

	// The person cancels: UserCanceled, and the connection's failure says
	// why.
	var failed string
	pr = &fakePrompter{cancel: true}
	a = agentFor(t, &fakeKeyring{items: map[string]string{}}, pr, &seen)
	a.Failed = func(uuid, why string) { failed = uuid + ": " + why }
	if _, err := a.GetSecrets(ctx, office, "vpn", nil, GetAllowInteraction); dbus.ErrorName(err) != errUserCanceled.Name {
		t.Fatalf("cancel: %v", err)
	}
	if failed != "u-office: No password was given." {
		t.Fatalf("failure: %q", failed)
	}

	// No usable dialog (an untrusted program): the secrets the flags name.
	pr = &fakePrompter{answer: Answer{Values: map[string]string{"password": "p", "challenge-response": "c"}}}
	a = agentFor(t, &fakeKeyring{items: map[string]string{}}, pr, &seen)
	a.Trust = func(string) error { return errors.New("writable by others") }
	n := len(seen)
	if _, err := a.GetSecrets(ctx, office, "vpn", nil, GetAllowInteraction); err != nil {
		t.Fatal(err)
	}
	if len(seen) != n {
		t.Fatal("an untrusted dialog ran")
	}
	if len(pr.asked[0].Fields) != 2 || pr.asked[0].Fields[0].Key != "challenge-response" || pr.asked[0].Fields[1].Key != "password" {
		t.Fatalf("generic fields: %+v", pr.asked[0].Fields)
	}
}

func TestAgentWifiAndWireGuard(t *testing.T) {
	nm := newFakeNM()
	ctx := context.Background()
	var seen []string
	// A Wi-Fi password refused: asked again.
	pr := &fakePrompter{answer: Answer{Values: map[string]string{"psk": "new password"}}}
	a := agentFor(t, &fakeKeyring{items: map[string]string{}}, pr, &seen)
	out, err := a.GetSecrets(ctx, nm.conns["/C/2"], "802-11-wireless-security", nil, GetAllowInteraction|GetRequestNew)
	if err != nil || out["802-11-wireless-security"]["psk"].Value != "new password" {
		t.Fatalf("wifi: %v %v", out, err)
	}
	if pr.asked[0].Kind != "wifi" || pr.asked[0].Fields[0].Remember {
		t.Fatalf("wifi prompt: %+v", pr.asked[0])
	}
	// WireGuard's agent-owned private key from the keyring.
	pr = &fakePrompter{}
	a = agentFor(t, &fakeKeyring{items: map[string]string{"u-wg/wireguard/private-key": "key="}}, pr, &seen)
	out, err = a.GetSecrets(ctx, nm.conns["/C/5"], "wireguard", nil, GetAllowInteraction)
	if err != nil || out["wireguard"]["private-key"].Value != "key=" || len(pr.asked) != 0 {
		t.Fatalf("wireguard: %v %v %v", out, err, pr.asked)
	}
	// A setting the agent does not know.
	if _, err := a.GetSecrets(ctx, nm.conns["/C/1"], "802-3-ethernet", nil, GetAllowInteraction); dbus.ErrorName(err) != errNoSecrets.Name {
		t.Fatalf("unknown setting: %v", err)
	}
}

func TestAgentHandle(t *testing.T) {
	nm := newFakeNM()
	var seen []string
	kr := &fakeKeyring{items: map[string]string{"u-office/vpn/password": "s3cret"}}
	pr := &fakePrompter{wait: true}
	a := agentFor(t, kr, pr, &seen)
	a.owner = func() string { return ":1.5" }
	call := func(sender, member, sig string, body ...any) (string, []any, error) {
		return a.Handle(&dbus.Message{Sender: sender, Member: member, Signature: sig, Body: body})
	}
	office := wire(nm.conns["/C/3"])

	// Only NetworkManager's connection may ask.
	if _, _, err := call(":1.66", "GetSecrets", "a{sa{sv}}osasu", office, dbus.ObjectPath("/C/3"), "vpn", []any{}, uint32(1)); dbus.ErrorName(err) != errNotAllowed.Name {
		t.Fatalf("another process: %v", err)
	}
	if len(seen) != 0 {
		t.Fatal("the dialog ran for a caller that is not NetworkManager")
	}

	// NetworkManager cancels a request that waits for the person.
	done := make(chan error)
	go func() {
		_, _, err := call(":1.5", "GetSecrets", "a{sa{sv}}osasu", office, dbus.ObjectPath("/C/3"), "vpn", []any{}, uint32(1))
		done <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		a.mu.Lock()
		n := len(a.pending)
		a.mu.Unlock()
		if n == 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, err := call(":1.5", "CancelGetSecrets", "os", dbus.ObjectPath("/C/3"), "vpn"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if dbus.ErrorName(err) != errUserCanceled.Name {
			t.Fatalf("cancelled: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CancelGetSecrets did not end the request")
	}

	// SaveSecrets keeps agent-owned VPN secrets; DeleteSecrets forgets.
	withSecret := nm.conns["/C/3"]
	withSecret["vpn"]["secrets"] = map[string]any{"password": "saved", "challenge-response": "never"}
	if _, _, err := call(":1.5", "SaveSecrets", "a{sa{sv}}o", wire(withSecret), dbus.ObjectPath("/C/3")); err != nil {
		t.Fatal(err)
	}
	if kr.items["u-office/vpn/password"] != "saved" || kr.items["u-office/vpn/challenge-response"] != "" {
		t.Fatalf("saved: %v", kr.items)
	}
	if _, _, err := call(":1.5", "DeleteSecrets", "a{sa{sv}}o", office, dbus.ObjectPath("/C/3")); err != nil {
		t.Fatal(err)
	}
	if len(kr.items) != 0 {
		t.Fatalf("deleted: %v", kr.items)
	}

	// Every method checks its arguments before reading them: a call with
	// a wrong signature or too few values is refused, never a panic.
	for _, member := range []string{"GetSecrets", "CancelGetSecrets", "SaveSecrets", "DeleteSecrets"} {
		for _, c := range []struct {
			sig  string
			body []any
		}{{"", nil}, {"s", []any{"x"}}, {"os", nil}, {"a{sa{sv}}osasu", []any{office}}} {
			if _, _, err := call(":1.5", member, c.sig, c.body...); err == nil && !(member == "CancelGetSecrets" && c.sig == "os" && len(c.body) == 2) {
				t.Errorf("%s with %q %v: accepted", member, c.sig, c.body)
			}
		}
	}
}

func TestDialogUI(t *testing.T) {
	ui, err := parseDialogUI([]byte("[VPN Plugin UI]\nVersion=2\nDescription=Line\\sone\\nTwo\nTitle=T\n\n[password]\nValue=\nLabel=Password:\nIsSecret=true\nShouldAsk=true\n\n[bad key!]\nValue=x\n\n[username]\nValue=me\nLabel=User\nIsSecret=false\nShouldAsk=false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ui.Description != "Line one\nTwo" || len(ui.Fields) != 2 || ui.Fields[0].Key != "password" || !ui.Fields[0].ShouldAsk || ui.Fields[1].Value != "me" || ui.Fields[1].Secret {
		t.Fatalf("ui: %+v", ui)
	}
	if _, err := parseDialogUI([]byte("garbage")); err == nil {
		t.Fatal("garbage parsed")
	}
	in := string(dialogInput(map[string]string{"remote": "192.0.2.1\nDONE"}, map[string]string{"password": "p"}))
	if strings.Count(in, "DONE") != 2 || !strings.Contains(in, "DATA_VAL=192.0.2.1 DONE\n") {
		t.Fatalf("a newline in a value ended the input early: %q", in)
	}
}

func TestTrustedProgram(t *testing.T) {
	if err := trustedProgram("/usr/bin/true"); err != nil {
		t.Skipf("no root-owned /usr/bin/true here: %v", err)
	}
	for _, p := range []string{"relative/dialog", "/tmp/dialog", "/usr/libexec/../../tmp/x", "/home/x/dialog"} {
		if err := trustedProgram(p); err == nil {
			t.Errorf("%s trusted", p)
		}
	}
}

// The keyring's Completed signal is taken from the Secret Service only
// (dbus.Conn matches a well-known sender against its current owner).
func TestPromptMatchPinsSender(t *testing.T) {
	m := promptMatch("/org/freedesktop/secrets/prompt/p1")
	if m.Sender != "org.freedesktop.secrets" || m.Path != "/org/freedesktop/secrets/prompt/p1" || m.Member != "Completed" {
		t.Fatalf("match %+v", m)
	}
}

// The VPN plugin's dialog runs as a unit of the user manager (outside the
// daemon's domain) with exactly the small environment, and the secrets
// stay on its standard input.
func TestDialogCommandOutsideDaemon(t *testing.T) {
	old := useUserUnit
	t.Cleanup(func() { useUserUnit = old })
	useUserUnit = func() bool { return true }
	cmd := dialogCommand(context.Background(), []string{"/usr/libexec/nm-openvpn-auth-dialog", "-u", "u-1", "-n", "Office", "-s", "org.freedesktop.NetworkManager.openvpn", "--external-ui-mode"},
		[]string{"PATH=/usr/bin:/bin", "HOME=/home/p"})
	line := strings.Join(cmd.Args, " ")
	if cmd.Args[0] != userunit.SystemdRun || !strings.Contains(line, "--pipe") || strings.Contains(line, "--scope") ||
		!strings.Contains(line, "/usr/bin/env -i PATH=/usr/bin:/bin HOME=/home/p /usr/libexec/nm-openvpn-auth-dialog -u u-1") {
		t.Fatalf("dialog command: %s", line)
	}
	if cmd.Env != nil {
		t.Fatal("systemd-run must keep the daemon's environment to reach the user manager")
	}
	useUserUnit = func() bool { return false }
	cmd = dialogCommand(context.Background(), []string{"/usr/libexec/d"}, []string{"PATH=/usr/bin"})
	if cmd.Args[0] != "/usr/libexec/d" || len(cmd.Env) != 1 {
		t.Fatalf("fallback: %v %v", cmd.Args, cmd.Env)
	}
}
