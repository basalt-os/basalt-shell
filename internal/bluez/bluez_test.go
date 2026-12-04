package bluez_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/bluez"
	"github.com/basalt-os/basalt-shell/internal/bluez/fakebluez"
	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// privateBus starts a dbus-daemon of the test's own (no system policy:
// the sender check is the agent's own) and returns its address.
func privateBus(t *testing.T) string {
	t.Helper()
	addr, stop, err := fakebluez.StartBus(t.TempDir())
	if errors.Is(err, fakebluez.ErrNoDaemon) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return addr
}

func dial(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	c, err := dbus.Dial(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func devices() []*fakebluez.Device {
	return []*fakebluez.Device{
		{Address: "AA:BB:CC:00:00:01", Name: "Example Headphones", Icon: "audio-headphones", Paired: true, Trusted: true, Connected: true, Battery: 80, Method: fakebluez.PairJustWorks},
		{Address: "AA:BB:CC:00:00:02", Name: "Example Mouse", Icon: "input-mouse", Paired: true, Trusted: true, FailConnect: true},
		{Address: "AA:BB:CC:00:00:03", Name: "Example Phone", Icon: "phone", Nearby: true, RSSI: -50, Method: fakebluez.PairConfirm, Code: 42195},
		{Address: "AA:BB:CC:00:00:04", Name: "Example Keyboard", Icon: "input-keyboard", Nearby: true, RSSI: -70, Method: fakebluez.PairPasskey, Code: 123456},
		{Address: "AA:BB:CC:00:00:05", Name: "Old Headset", Icon: "audio-headset", Nearby: true, RSSI: -80, Method: fakebluez.PairPin, Pin: "0000"},
		{Address: "AA:BB:CC:00:00:06", Name: "Example Watch", Icon: "", Nearby: true, RSSI: -60, Method: fakebluez.PairDisplayPasskey, Code: 7},
		{Address: "AA:BB:CC:00:00:07", Name: "Old Keyboard", Icon: "input-keyboard", Nearby: true, RSSI: -65, Method: fakebluez.PairDisplayPin, Pin: "4812"},
	}
}

// waitState waits for the monitor's state to satisfy ok.
func waitState(t *testing.T, m *bluez.Monitor, ok func(bluez.State) bool) bluez.State {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s := m.State(); ok(s) {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	s := m.State()
	b, _ := json.Marshal(s)
	t.Fatalf("state never came: %s", b)
	return s
}

func find(s bluez.State, name string) (bluez.Device, bool) {
	for _, d := range s.Devices {
		if d.Name == name {
			return d, true
		}
	}
	return bluez.Device{}, false
}

// scripted is a Prompter that answers from a function and records what
// it was shown.
type scripted struct {
	mu     sync.Mutex
	answer func(bluez.Question) (bluez.Answer, error)
	asked  []bluez.Question
	shown  []bluez.Question
	closed int
}

func (p *scripted) Ask(ctx context.Context, q bluez.Question) (bluez.Answer, error) {
	p.mu.Lock()
	p.asked = append(p.asked, q)
	p.mu.Unlock()
	if p.answer == nil {
		<-ctx.Done()
		return bluez.Answer{}, ctx.Err()
	}
	return p.answer(q)
}

func (p *scripted) Show(q bluez.Question) func() {
	p.mu.Lock()
	p.shown = append(p.shown, q)
	p.mu.Unlock()
	return func() { p.mu.Lock(); p.closed++; p.mu.Unlock() }
}

// setup starts a private bus, the fake BlueZ, the monitor and the agent.
func setup(t *testing.T, pr *scripted, powered bool) (*fakebluez.Fake, *bluez.Monitor, *dbus.Conn, string) {
	t.Helper()
	addr := privateBus(t)
	fb, err := fakebluez.New(context.Background(), dial(t, addr), powered, devices())
	if err != nil {
		t.Fatal(err)
	}
	m := bluez.NewMonitor()
	var initiated sync.Map
	ag := &bluez.Agent{Prompter: pr, Timeout: 2 * time.Second,
		Lookup: func(p dbus.ObjectPath) (string, string) {
			for _, d := range m.State().Devices {
				if d.Path == p {
					return d.Name, d.Type
				}
			}
			return "", ""
		},
		Initiated: func(p dbus.ObjectPath) bool { _, ok := initiated.Load(p); return ok }}
	m.Dial = func(ctx context.Context) (*dbus.Conn, error) { return dbus.Dial(ctx, addr) }
	m.OnBus = func(ctx context.Context, bus *dbus.Conn) {
		if err := ag.Register(ctx, bus); err != nil {
			t.Errorf("register: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go m.Run(ctx)
	waitState(t, m, func(s bluez.State) bool { return s.Adapter != nil })
	for _, d := range devices() {
		if d.Nearby {
			initiated.Store(fakebluez.DevicePath(d.Address), true)
		}
	}
	return fb, m, m.Bus(), addr
}

func TestMonitorAndActions(t *testing.T) {
	_, m, bus, _ := setup(t, &scripted{}, true)
	s := m.State()
	if !s.Available || s.Adapter == nil || !s.Adapter.Powered || s.Adapter.Name != "basalt-laptop" || s.Adapters != 1 {
		t.Fatalf("adapter %+v", s.Adapter)
	}
	hp, ok := find(s, "Example Headphones")
	if !ok || hp.Type != "audio" || !hp.Connected || hp.Battery != 80 || hp.ID != "dev_AA_BB_CC_00_00_01" {
		t.Fatalf("headphones %+v", hp)
	}
	if _, ok := find(s, "Example Phone"); ok {
		t.Fatal("a nearby device showed before scanning")
	}
	st := bluez.StatusOf(s, false)
	if !st.On || st.Connected["audio"] != 1 || st.Connected["input"] != 0 {
		t.Fatalf("status %+v", st)
	}
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), "Example") || strings.Contains(string(b), "AA_BB") || strings.Contains(string(b), "AA:BB") {
		t.Fatalf("the agents' status names a device: %s", b)
	}
	ctx := context.Background()
	a := s.Adapter.Path
	if err := bluez.Discovery(ctx, bus, a, true); err != nil {
		t.Fatal(err)
	}
	s = waitState(t, m, func(s bluez.State) bool { _, ok := find(s, "Example Phone"); return ok && s.Adapter.Discovering })
	ph, _ := find(s, "Example Phone")
	if ph.Paired || ph.RSSI != -50 || ph.Type != "phone" {
		t.Fatalf("phone %+v", ph)
	}
	// Out of range: the person reads why.
	ms, _ := find(s, "Example Mouse")
	err := bluez.Connect(ctx, bus, ms.Path)
	if err == nil || !strings.Contains(bluez.Explain(err), "out of range") {
		t.Fatalf("connect out of range: %v (%s)", err, bluez.Explain(err))
	}
	if err := bluez.Disconnect(ctx, bus, hp.Path); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, func(s bluez.State) bool { d, _ := find(s, "Example Headphones"); return !d.Connected })
	if err := bluez.SetDiscoverable(ctx, bus, a, true); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, func(s bluez.State) bool {
		return s.Adapter.Discoverable && s.Adapter.DiscoverableTimeout == bluez.DiscoverableSeconds
	})
	if err := bluez.Remove(ctx, bus, a, hp.Path); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, func(s bluez.State) bool { _, ok := find(s, "Example Headphones"); return !ok })
	if err := bluez.SetPowered(ctx, bus, a, false); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, func(s bluez.State) bool { return !s.Adapter.Powered })
}

func TestPoweredBlocked(t *testing.T) {
	fb, m, bus, _ := setup(t, &scripted{}, false)
	fb.Blocked = true
	err := bluez.SetPowered(context.Background(), bus, m.State().Adapter.Path, true)
	if !bluez.Blocked(err) || !strings.Contains(bluez.Explain(err), "airplane") {
		t.Fatalf("blocked: %v (%s)", err, bluez.Explain(err))
	}
}

// Every pairing method, through the agent and the person's answer.
func TestPairingMethods(t *testing.T) {
	pr := &scripted{answer: func(q bluez.Question) (bluez.Answer, error) {
		switch q.Kind {
		case bluez.AskConfirm:
			return bluez.Answer{Accept: q.Code == "042195"}, nil
		case bluez.AskPasskey:
			return bluez.Answer{Accept: true, Value: "123456"}, nil
		case bluez.AskPin:
			return bluez.Answer{Accept: true, Value: "0000"}, nil
		}
		return bluez.Answer{}, nil
	}}
	fb, m, bus, _ := setup(t, pr, true)
	ctx := context.Background()
	if err := bluez.Discovery(ctx, bus, m.State().Adapter.Path, true); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, func(s bluez.State) bool { _, ok := find(s, "Old Keyboard"); return ok })
	for _, name := range []string{"Example Phone", "Example Keyboard", "Old Headset", "Example Watch", "Old Keyboard"} {
		d, _ := find(m.State(), name)
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := bluez.Pair(pctx, bus, d.Path)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		waitState(t, m, func(s bluez.State) bool { d, _ := find(s, name); return d.Paired })
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	kinds := []string{}
	for _, q := range pr.asked {
		kinds = append(kinds, q.Kind)
		if q.Incoming {
			t.Errorf("a pairing the person started was shown as incoming: %+v", q)
		}
		if q.Device == "" || q.Deadline.IsZero() {
			t.Errorf("question without a device or a deadline: %+v", q)
		}
	}
	if strings.Join(kinds, " ") != "confirm passkey pin" {
		t.Fatalf("asked %v", kinds)
	}
	if len(pr.shown) < 2 || pr.shown[0].Kind != bluez.AskDisplayPasskey || pr.shown[0].Code != "000007" ||
		pr.shown[len(pr.shown)-1].Kind != bluez.AskDisplayPin || pr.shown[len(pr.shown)-1].Code != "4812" {
		t.Fatalf("shown %+v", pr.shown)
	}
	// BlueZ's Cancel closed what was shown.
	if pr.closed < len(pr.shown) {
		t.Fatalf("shown %d, closed %d", len(pr.shown), pr.closed)
	}
	fb.Answers = nil
}

func TestPairingRefusedAndDefaultDeny(t *testing.T) {
	pr := &scripted{answer: func(q bluez.Question) (bluez.Answer, error) { return bluez.Answer{Accept: false}, nil }}
	fb, m, bus, _ := setup(t, pr, true)
	ctx := context.Background()
	_ = bluez.Discovery(ctx, bus, m.State().Adapter.Path, true)
	waitState(t, m, func(s bluez.State) bool { _, ok := find(s, "Example Phone"); return ok })
	d, _ := find(m.State(), "Example Phone")
	err := bluez.Pair(ctx, bus, d.Path)
	if err == nil || !strings.Contains(bluez.Explain(err), "refused") {
		t.Fatalf("declined pairing: %v (%s)", err, bluez.Explain(err))
	}
	// A device that asks to pair by itself: declined, and with no
	// answer at all, refused when the time is up.
	ok, err := fb.IncomingPair(ctx, "AA:BB:CC:00:00:02")
	if ok || err != nil {
		t.Fatalf("incoming declined: %v %v", ok, err)
	}
	pr.mu.Lock()
	pr.answer = nil
	pr.mu.Unlock()
	start := time.Now()
	ok, err = fb.IncomingPair(ctx, "AA:BB:CC:00:00:02")
	if ok || err != nil || time.Since(start) < 1500*time.Millisecond {
		t.Fatalf("incoming unanswered: %v %v after %v", ok, err, time.Since(start))
	}
	ok, _ = fb.IncomingService(ctx, "AA:BB:CC:00:00:02", "00001124-0000-1000-8000-00805f9b34fb")
	if ok {
		t.Fatal("a service allowed without the person")
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	var incoming int
	for _, q := range pr.asked {
		if q.Kind == bluez.AskAuthorize && q.Incoming {
			incoming++
		}
		if q.Kind == bluez.AskService && q.Service != "keyboard, mouse or controller input" {
			t.Errorf("service %q", q.Service)
		}
	}
	if incoming != 2 {
		t.Fatalf("incoming questions %d", incoming)
	}
}

// Calls that do not come from bluetoothd, or that are malformed, are
// refused before anything is shown.
func TestAgentHostileCalls(t *testing.T) {
	pr := &scripted{answer: func(q bluez.Question) (bluez.Answer, error) { return bluez.Answer{Accept: true, Value: "12x"}, nil }}
	fb, _, bus, addr := setup(t, pr, true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	agentName := bus.Name()
	dev := fakebluez.DevicePath("AA:BB:CC:00:00:01")
	// Another program of the person (an agent among them) calls the
	// shell's agent directly.
	other := dial(t, addr)
	for _, c := range []struct {
		member, sig string
		args        []any
	}{
		{"RequestConfirmation", "ou", []any{dev, uint32(1)}},
		{"RequestAuthorization", "o", []any{dev}},
		{"RequestPinCode", "o", []any{dev}},
		{"Cancel", "", nil},
	} {
		_, err := other.Call(ctx, agentName, bluez.AgentPath, bluez.AgentIf, c.member, c.sig, c.args...)
		if dbus.ErrorName(err) != "org.freedesktop.DBus.Error.AccessDenied" {
			t.Errorf("%s from a stranger: %v", c.member, err)
		}
	}
	// From bluetoothd's own connection, but malformed.
	for _, c := range []struct {
		member, sig string
		args        []any
	}{
		{"RequestConfirmation", "ou", []any{dbus.ObjectPath("/org/bluez/hci0/dev_AA_BB/x"), uint32(1)}},
		{"RequestConfirmation", "ou", []any{dbus.ObjectPath("/org/evil"), uint32(1)}},
		{"RequestConfirmation", "ou", []any{dev, uint32(1000000)}},
		{"RequestConfirmation", "os", []any{dev, "123456"}},
		{"DisplayPinCode", "os", []any{dev, "12\n34"}},
		{"DisplayPinCode", "os", []any{dev, strings.Repeat("1", 17)}},
		{"DisplayPasskey", "ouq", []any{dev, uint32(5), uint16(9)}},
		// The person typed something that is not a passkey.
		{"RequestPasskey", "o", []any{dev}},
	} {
		_, err := fb.Bus.Call(ctx, agentName, bluez.AgentPath, bluez.AgentIf, c.member, c.sig, c.args...)
		if dbus.ErrorName(err) != "org.bluez.Error.Rejected" {
			t.Errorf("%s %v: %v", c.member, c.args, err)
		}
	}
	if _, err := fb.Bus.Call(ctx, agentName, bluez.AgentPath, bluez.AgentIf, "Unknown", ""); dbus.ErrorName(err) != "org.freedesktop.DBus.Error.UnknownMethod" {
		t.Errorf("unknown method: %v", err)
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	if len(pr.asked) != 1 || pr.asked[0].Kind != bluez.AskPasskey {
		t.Fatalf("the person was asked by hostile calls: %+v", pr.asked)
	}
}

func TestParseHostileNames(t *testing.T) {
	v := func(x any) dbus.Variant { return dbus.MakeVariant(x) }
	objs := map[string]any{
		"/org/bluez/hci0": map[string]any{bluez.AdapterIf: map[string]any{"Alias": v("laptop"), "Powered": v(true)}},
		"/org/bluez/hci0/dev_AA_BB_CC_DD_EE_FF": map[string]any{bluez.DeviceIf: map[string]any{
			"Alias": v("Head‮phones\x07\n" + strings.Repeat("x", 100)), "Name": v("x"), "Icon": v("audio-headset"),
			"Paired": v("yes"), "RSSI": v(int16(-40))}},
		"/org/bluez/hci0/dev_../../etc": map[string]any{bluez.DeviceIf: map[string]any{"Alias": v("bad path")}},
		"/org/evil":                     map[string]any{bluez.AdapterIf: map[string]any{"Alias": v("evil")}},
		"/org/bluez/hci0/dev_11_22_33_44_55_66": map[string]any{bluez.DeviceIf: map[string]any{"Alias": v("Battery liar")},
			bluez.BatteryIf: map[string]any{"Percentage": v(byte(250))}},
	}
	s := bluez.Parse(objs)
	if s.Adapters != 1 || len(s.Devices) != 2 {
		t.Fatalf("parsed %+v", s)
	}
	for _, d := range s.Devices {
		if strings.ContainsAny(d.Name, "‮\x07\n") || len([]rune(d.Name)) > 64 {
			t.Errorf("name not cleaned: %q", d.Name)
		}
		if d.Paired {
			t.Error("a string taken for a bool")
		}
		if d.Name == "Battery liar" && d.Battery != -1 {
			t.Errorf("battery %d", d.Battery)
		}
	}
	if !bluez.ValidDeviceID("dev_AA_BB_CC_DD_EE_FF") || bluez.ValidDeviceID("dev_AA_BB/../x") || bluez.ValidDeviceID("") {
		t.Fatal("device ids")
	}
	if pk, ok := bluez.ParsePasskey("012345"); !ok || pk != 12345 {
		t.Fatal("passkey")
	}
	for _, bad := range []string{"", "1234567", "12a", "-1"} {
		if _, ok := bluez.ParsePasskey(bad); ok {
			t.Errorf("passkey %q", bad)
		}
	}
	if !bluez.ValidPin("0000") || bluez.ValidPin("") || bluez.ValidPin("00 00") || bluez.ValidPin("é") {
		t.Fatal("pins")
	}
	if errors.Is(nil, bluez.ErrBlocked) {
		t.Fatal()
	}
}
