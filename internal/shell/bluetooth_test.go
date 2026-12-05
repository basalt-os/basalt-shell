package shell

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/bluez"
	"github.com/basalt-os/basalt-shell/internal/bluez/fakebluez"
	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// btCore is a core following a fake BlueZ on a private bus, with the
// pairing agent registered.
func btCore(t *testing.T) (*Core, *fakebluez.Fake, string) {
	t.Helper()
	addr, stop, err := fakebluez.StartBus(t.TempDir())
	if errors.Is(err, fakebluez.ErrNoDaemon) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	fbus, err := dbus.Dial(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fbus.Close() })
	fb, err := fakebluez.New(context.Background(), fbus, true, []*fakebluez.Device{
		{Address: "AA:BB:CC:00:00:01", Name: "Person's Headphones", Icon: "audio-headphones", Paired: true, Trusted: true, Connected: true, Battery: 55},
		{Address: "AA:BB:CC:00:00:03", Name: "Person's Phone", Icon: "phone", Nearby: true, RSSI: -40, Method: fakebluez.PairConfirm, Code: 123456},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, _, dir := newCore(t)
	// No rfkill radios in the test (and never the host's /dev/rfkill).
	n := c.netInit()
	n.rfkillDir = filepath.Join(dir, "rfkill")
	n.rfkillDev = filepath.Join(dir, "rfkill-dev")
	b := c.btInit()
	b.mon.Dial = func(ctx context.Context) (*dbus.Conn, error) { return dbus.Dial(ctx, addr) }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go c.WatchBluetooth(ctx, true)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if owner, _ := fb.Agent(); owner != "" && c.BluetoothState().Adapter != nil {
			return c, fb, dir
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("BlueZ was never followed")
	return nil, nil, ""
}

func TestBluetoothAgentsSeeNoNames(t *testing.T) {
	c, _, dir := btCore(t)
	agent := netSession(c, RoleAgent)
	for _, op := range []string{"bluetooth.state", "bluetooth.questions", "bluetooth.power", "bluetooth.discoverable", "bluetooth.scan",
		"bluetooth.pair", "bluetooth.connect", "bluetooth.disconnect", "bluetooth.forget", "bluetooth.trust", "bluetooth.untrust",
		"bluetooth.cancel", "bluetooth.answer"} {
		if _, err := netCall(agent, op, map[string]any{"device": "dev_AA_BB_CC_00_00_01", "on": false, "id": "bt-1", "accept": true}); err == nil {
			t.Errorf("%s from an agent was accepted", op)
		}
	}
	res, err := netCall(agent, "bluetooth.status", nil)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(res)
	if strings.Contains(string(js), "Person") || strings.Contains(string(js), "AA_BB") || !strings.Contains(string(js), `"audio":1`) {
		t.Fatalf("status for agents: %s", js)
	}
	// Settings may change things, but never answers a question.
	settings := netSession(c, RoleSettings)
	if _, err := netCall(settings, "bluetooth.answer", map[string]any{"id": "x", "accept": true}); err == nil {
		t.Fatal("Settings answered a pairing question")
	}
	if _, err := netCall(settings, "bluetooth.state", nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if n := strings.Count(string(b), "Bluetooth refused: not the shell UI"); n != 14 {
		t.Fatalf("%d refusals audited", n)
	}
}

// The person pairs from Settings: the question goes to the shell UI only
// (not to Settings, not to agents), the person confirms, the device is
// paired, trusted and connected; the activity log has no code.
func TestBluetoothPairThroughTheShell(t *testing.T) {
	c, fb, dir := btCore(t)
	ui, cancelUI := c.Subscribe()
	defer cancelUI()
	setCh, cancelSet := c.subscribeSettings()
	defer cancelSet()
	settings := netSession(c, RoleSettings)
	shell := netSession(c, RoleUI)
	if _, err := netCall(settings, "bluetooth.scan", map[string]any{"on": true}); err != nil {
		t.Fatal(err)
	}
	var phone bluez.Device
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && phone.ID == "" {
		for _, d := range c.BluetoothState().Devices {
			if d.Name == "Person's Phone" {
				phone = d
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if phone.ID == "" {
		t.Fatal("the phone never showed")
	}
	done := make(chan error, 1)
	go func() {
		_, err := netCall(settings, "bluetooth.pair", map[string]any{"device": phone.ID})
		done <- err
	}()
	var q bluez.Question
	for q.ID == "" {
		select {
		case ev := <-ui:
			if ev.Event == "bluetooth-question" {
				q = ev.Data.(bluez.Question)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no question reached the shell UI")
		}
	}
	if q.Kind != bluez.AskConfirm || q.Code != "123456" || q.Incoming || q.Device != "Person's Phone" {
		t.Fatalf("question %+v", q)
	}
	if _, err := netCall(shell, "bluetooth.answer", map[string]any{"id": q.ID, "accept": true}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("pair: %v", err)
	}
	st := c.BluetoothState()
	for _, d := range st.Devices {
		if d.ID == phone.ID && !(d.Paired && d.Trusted && d.Connected) {
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
				for _, x := range c.BluetoothState().Devices {
					if x.ID == phone.ID {
						d = x
					}
				}
				if d.Paired && d.Trusted && d.Connected {
					break
				}
			}
			if !(d.Paired && d.Trusted && d.Connected) {
				t.Fatalf("after pairing %+v", d)
			}
		}
	}
	// Settings never got the question.
	for {
		select {
		case ev := <-setCh:
			if strings.HasPrefix(ev.Event, "bluetooth-question") {
				t.Fatalf("Settings got %s", ev.Event)
			}
			continue
		case <-time.After(200 * time.Millisecond):
		}
		break
	}
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if strings.Contains(string(b), "123456") {
		t.Fatal("the code reached the activity log")
	}
	if !strings.Contains(string(b), `"kind":"bluetooth.pairing"`) || !strings.Contains(string(b), `"bluetooth.pair"`) {
		t.Fatalf("pairing not audited:\n%s", b)
	}
	// An incoming pairing with no shell UI answering: refused.
	cancelUI()
	ok, err := fb.IncomingPair(context.Background(), "AA:BB:CC:00:00:01")
	if ok || err != nil {
		t.Fatalf("incoming without a shell UI: %v %v", ok, err)
	}
	if fb.Answers[len(fb.Answers)-1] != "authorize false" {
		t.Fatalf("answers %v", fb.Answers)
	}
	// Agents read the records without names.
	for _, r := range c.Audit.Tail(100) {
		v, _ := agentView("agent:other", r)
		vb, _ := json.Marshal(v)
		if strings.Contains(string(vb), "Person") {
			t.Fatalf("an agent reads a device name: %s", vb)
		}
	}
}

// A wrong PIN or passkey typed in the sheet is refused before it reaches
// BlueZ, and a question that is over cannot be answered.
func TestBluetoothAnswerChecks(t *testing.T) {
	c, _, _ := btCore(t)
	b := c.btInit()
	ch := make(chan bluez.Answer, 1)
	b.mu.Lock()
	b.questions["bt-x"] = &btQuestion{q: bluez.Question{ID: "bt-x", Kind: bluez.AskPasskey}, ch: ch}
	b.questions["bt-y"] = &btQuestion{q: bluez.Question{ID: "bt-y", Kind: bluez.AskPin}, ch: make(chan bluez.Answer, 1)}
	b.mu.Unlock()
	if err := c.BluetoothAnswer("bt-x", true, "12ab"); err == nil {
		t.Fatal("letters taken for a passkey")
	}
	if err := c.BluetoothAnswer("bt-y", true, "00 00\n"); err == nil {
		t.Fatal("a PIN with a space and a newline")
	}
	if err := c.BluetoothAnswer("bt-x", true, "654321"); err != nil {
		t.Fatal(err)
	}
	if a := <-ch; !a.Accept || a.Value != "654321" {
		t.Fatalf("answer %+v", a)
	}
	if err := c.BluetoothAnswer("bt-gone", true, ""); err == nil {
		t.Fatal("answered a question that is over")
	}
}
