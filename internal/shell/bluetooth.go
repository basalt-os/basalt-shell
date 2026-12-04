package shell

import (
	"context"
	"encoding/binary"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/bluez"
	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Bluetooth: the panel's Bluetooth item and its popover, quick settings'
// Bluetooth tile, and Settings, Bluetooth. The daemon follows BlueZ over
// the system bus (internal/bluez) and sends the state to the shell UI and
// Settings as the "bluetooth" event; it is also BlueZ's pairing agent for
// the session, and every question of the agent is the person's: a sheet
// of the shell UI.
//
// Who may do what:
//
//   - The person (the shell UI, Settings) turns Bluetooth on or off, makes
//     the computer visible, scans, pairs, connects, disconnects, forgets
//     and trusts devices, each change audited with the device's name.
//   - Only the shell UI sees and answers a pairing question
//     ("bluetooth-question" events go to the shell UI's connection only;
//     bluetooth.answer is the shell UI's), never right after agent input.
//   - Agents read bluetooth.status only: whether there is Bluetooth, on or
//     off, blocked, and how many devices are connected by type. No names
//     or addresses, no typed action or MCP tool that changes anything.
//
// Airplane mode stays one switch with Bluetooth: airplane mode blocks
// every radio with rfkill (network.go); turning Bluetooth on while it is
// blocked unblocks only the Bluetooth radio (and so leaves airplane mode,
// as on a phone), then powers the adapter.

// scanFor is how long a scan the person starts runs (Settings restarts
// it while the page stays open).
const scanFor = 60 * time.Second

type btState struct {
	once  sync.Once
	mon   *bluez.Monitor
	agent *bluez.Agent

	mu        sync.Mutex
	questions map[string]*btQuestion
	// initiated: devices the person is pairing from Settings (the agent
	// shows their questions as the person's, not as a device asking).
	initiated map[dbus.ObjectPath]time.Time
	// busy and errs: what each device is doing and why its last action
	// failed (by device id), for the pages.
	busy      map[string]string
	errs      map[string]string
	scanTimer *time.Timer
}

type btQuestion struct {
	q  bluez.Question
	ch chan bluez.Answer
}

func (c *Core) btInit() *btState {
	c.bt.once.Do(func() {
		c.bt.mon = bluez.NewMonitor()
		c.bt.questions = map[string]*btQuestion{}
		c.bt.initiated = map[dbus.ObjectPath]time.Time{}
		c.bt.busy = map[string]string{}
		c.bt.errs = map[string]string{}
	})
	return &c.bt
}

// WatchBluetooth follows BlueZ and, in a session with a person, is its
// pairing agent. It returns when ctx ends.
func (c *Core) WatchBluetooth(ctx context.Context, agent bool) {
	b := c.btInit()
	b.mon.OnChange = func(st bluez.State) { c.Broadcast("bluetooth", c.bluetoothView(st)) }
	if agent {
		b.agent = &bluez.Agent{Prompter: btPrompter{c}, Lookup: c.btLookup, Initiated: c.btInitiated,
			Audit: func(kind, decision string, incoming bool) {
				typ := decision
				if typ == "show" {
					typ = "ask"
				}
				_, _ = c.Audit.Append(actBtPairing, typ, "bluetooth", "Bluetooth pairing question", map[string]any{"question": kind, "incoming": incoming})
			}}
		b.mon.OnBus = func(ctx context.Context, bus *dbus.Conn) {
			rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if err := b.agent.Register(rctx, bus); err != nil {
				log.Printf("bluetooth: the pairing agent could not register: %v", err)
				return
			}
			log.Printf("bluetooth: pairing agent registered")
		}
	}
	b.mon.Run(ctx)
}

// BluetoothView is the "bluetooth" event and bluetooth.state: BlueZ's
// state, the radio's rfkill state and what each device is doing.
type BluetoothView struct {
	bluez.State
	// Radio: the kernel has a Bluetooth radio (rfkill). Blocked: it is
	// blocked by software (airplane mode or a Bluetooth switch);
	// HardBlocked: by a hardware switch.
	Radio       bool              `json:"radio"`
	Blocked     bool              `json:"blocked"`
	HardBlocked bool              `json:"hard_blocked"`
	Airplane    bool              `json:"airplane"`
	Busy        map[string]string `json:"busy"`
	Errors      map[string]string `json:"errors"`
	// Scanning: a scan the person started is going on.
	Scanning bool `json:"scanning"`
}

func (c *Core) bluetoothView(st bluez.State) BluetoothView {
	b := c.btInit()
	v := BluetoothView{State: st}
	if v.Devices == nil {
		v.Devices = []bluez.Device{}
	}
	v.Radio, v.Blocked, v.HardBlocked = c.btRfkill()
	_, v.Airplane = c.airplane()
	b.mu.Lock()
	v.Busy = make(map[string]string, len(b.busy))
	for k, x := range b.busy {
		v.Busy[k] = x
	}
	v.Errors = make(map[string]string, len(b.errs))
	for k, x := range b.errs {
		v.Errors[k] = x
	}
	v.Scanning = b.scanTimer != nil
	b.mu.Unlock()
	return v
}

// BluetoothState is the person's view.
func (c *Core) BluetoothState() BluetoothView { return c.bluetoothView(c.btInit().mon.State()) }

// BluetoothStatus is the coarse view any connection may read.
func (c *Core) BluetoothStatus() bluez.Status {
	_, soft, hard := c.btRfkill()
	return bluez.StatusOf(c.btInit().mon.State(), soft || hard)
}

func (c *Core) btPublish() { c.Broadcast("bluetooth", c.BluetoothState()) }

// btRfkill reads the Bluetooth radios' rfkill state.
func (c *Core) btRfkill() (radio, soft, hard bool) {
	n := c.netInit()
	dirs, _ := filepath.Glob(filepath.Join(n.rfkillDir, "rfkill*"))
	for _, d := range dirs {
		t, err := os.ReadFile(filepath.Join(d, "type"))
		if err != nil || strings.TrimSpace(string(t)) != "bluetooth" {
			continue
		}
		radio = true
		if s, _ := os.ReadFile(filepath.Join(d, "soft")); strings.TrimSpace(string(s)) == "1" {
			soft = true
		}
		if h, _ := os.ReadFile(filepath.Join(d, "hard")); strings.TrimSpace(string(h)) == "1" {
			hard = true
		}
	}
	return radio, soft, hard
}

// rfkillUnblockBluetooth unblocks the Bluetooth radios only
// (RFKILL_OP_CHANGE_ALL for RFKILL_TYPE_BLUETOOTH).
func (c *Core) rfkillUnblockBluetooth() error {
	n := c.netInit()
	f, err := os.OpenFile(n.rfkillDev, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	ev := make([]byte, 8)
	binary.LittleEndian.PutUint32(ev, 0)
	ev[4], ev[5], ev[6] = 2, 3, 0
	_, err = f.Write(ev)
	return err
}

func (c *Core) btBus() (*dbus.Conn, bluez.State, error) {
	b := c.btInit()
	bus := b.mon.Bus()
	if bus == nil {
		return nil, bluez.State{}, bluez.ErrNoService
	}
	st := b.mon.State()
	if !st.Available {
		return nil, st, bluez.ErrNoService
	}
	if st.Adapter == nil {
		return nil, st, bluez.ErrNoAdapter
	}
	return bus, st, nil
}

func (c *Core) btAudit(kind string, what string, data map[string]any, err error) {
	data["ok"] = err == nil
	if kind == "adapter" {
		_, _ = c.Audit.Append(actBtAdapter, "ui", "ui", what, data)
		return
	}
	_, _ = c.Audit.Append(actBtDevice, "ui", "ui", what, data)
}

func btErr(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(bluez.Explain(err))
}

// BluetoothPower turns Bluetooth on (unblocking its radio first when
// airplane mode or a switch blocked it in software) or off.
func (c *Core) BluetoothPower(ctx context.Context, on bool) (BluetoothView, error) {
	b := c.btInit()
	_, soft, hard := c.btRfkill()
	if on && hard {
		err := errors.New(i18n.G("A switch on the computer turns Bluetooth off. Turn it on there first."))
		c.btAudit("adapter", "bluetooth.power", map[string]any{"on": on}, err)
		return c.BluetoothState(), err
	}
	if on && soft {
		if err := c.rfkillUnblockBluetooth(); err != nil {
			c.btAudit("adapter", "bluetooth.power", map[string]any{"on": on}, err)
			return c.BluetoothState(), errors.New(i18n.G("Could not unblock Bluetooth: %s", err.Error()))
		}
		// Airplane mode is over: the network's view changes too.
		if n := c.netInit(); n.mon != nil {
			n.mon.Refresh()
		}
	}
	var err error
	// BlueZ sees the radio unblocked a moment after rfkill: try for two
	// seconds while it still says blocked.
	for i := 0; i < 20; i++ {
		var bus *dbus.Conn
		var st bluez.State
		bus, st, err = c.btBus()
		if err == nil {
			actx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err = bluez.SetPowered(actx, bus, st.Adapter.Path, on)
			cancel()
		}
		if err == nil || !on || !(bluez.Blocked(err) || errors.Is(err, bluez.ErrNoAdapter)) || !soft {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	c.btAudit("adapter", "bluetooth.power", map[string]any{"on": on}, err)
	b.mon.Refresh()
	return c.BluetoothState(), btErr(err)
}

// BluetoothDiscoverable makes the computer visible to other devices for
// two minutes, or hides it.
func (c *Core) BluetoothDiscoverable(ctx context.Context, on bool) (BluetoothView, error) {
	bus, st, err := c.btBus()
	if err == nil {
		actx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = bluez.SetDiscoverable(actx, bus, st.Adapter.Path, on)
		cancel()
	}
	c.btAudit("adapter", "bluetooth.discoverable", map[string]any{"on": on}, err)
	c.btInit().mon.Refresh()
	return c.BluetoothState(), btErr(err)
}

// BluetoothScan starts a search for nearby devices for scanFor (again
// from the start when asked while one runs), or stops it.
func (c *Core) BluetoothScan(ctx context.Context, on bool) (BluetoothView, error) {
	b := c.btInit()
	bus, st, err := c.btBus()
	if err != nil {
		return c.BluetoothState(), btErr(err)
	}
	actx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = bluez.Discovery(actx, bus, st.Adapter.Path, on)
	cancel()
	b.mu.Lock()
	if b.scanTimer != nil {
		b.scanTimer.Stop()
		b.scanTimer = nil
	}
	if on && err == nil {
		path := st.Adapter.Path
		b.scanTimer = time.AfterFunc(scanFor, func() {
			b.mu.Lock()
			b.scanTimer = nil
			b.mu.Unlock()
			if bus := b.mon.Bus(); bus != nil {
				sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = bluez.Discovery(sctx, bus, path, false)
				cancel()
			}
			c.btPublish()
		})
	}
	b.mu.Unlock()
	b.mon.Refresh()
	return c.BluetoothState(), btErr(err)
}

// btDevice resolves a device id from the UI against the current state.
func (c *Core) btDevice(id string) (*dbus.Conn, bluez.State, bluez.Device, error) {
	bus, st, err := c.btBus()
	if err != nil {
		return nil, st, bluez.Device{}, err
	}
	if !bluez.ValidDeviceID(id) {
		return nil, st, bluez.Device{}, bluez.ErrNoDevice
	}
	for _, d := range st.Devices {
		if d.ID == id {
			return bus, st, d, nil
		}
	}
	return nil, st, bluez.Device{}, bluez.ErrNoDevice
}

func (c *Core) btLookup(p dbus.ObjectPath) (string, string) {
	for _, d := range c.btInit().mon.State().Devices {
		if d.Path == p {
			return d.Name, d.Type
		}
	}
	return "", ""
}

func (c *Core) btInitiated(p dbus.ObjectPath) bool {
	b := c.btInit()
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.initiated[p]
	return ok && time.Since(t) < 3*time.Minute
}

func (c *Core) btSetBusy(id, what string) {
	b := c.btInit()
	b.mu.Lock()
	if what == "" {
		delete(b.busy, id)
	} else {
		b.busy[id] = what
		delete(b.errs, id)
	}
	b.mu.Unlock()
	c.btPublish()
}

func (c *Core) btFailed(id string, err error) {
	b := c.btInit()
	b.mu.Lock()
	if err == nil {
		delete(b.errs, id)
	} else {
		b.errs[id] = bluez.Explain(err)
	}
	b.mu.Unlock()
}

// BluetoothDevice runs the person's action on a device: pair, connect,
// disconnect, forget, trust, untrust or cancel (a pairing going on).
func (c *Core) BluetoothDevice(ctx context.Context, op, id string) (BluetoothView, error) {
	b := c.btInit()
	bus, st, d, err := c.btDevice(id)
	if err != nil {
		if op != "cancel" {
			c.btAudit("device", "bluetooth."+op, map[string]any{"op": op}, err)
		}
		return c.BluetoothState(), btErr(err)
	}
	data := map[string]any{"op": op, "device": d.Name, "type": d.Type}
	switch op {
	case "cancel":
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = bluez.CancelPairing(cctx, bus, d.Path)
		cancel()
		if b.agent != nil {
			b.agent.Done()
		}
		return c.BluetoothState(), btErr(err)
	case "pair":
		b.mu.Lock()
		b.initiated[d.Path] = time.Now()
		b.mu.Unlock()
		c.btSetBusy(id, "pairing")
		// Pairing waits for the person's answer on the sheet, and for
		// the other device: up to a minute and a half.
		pctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		err = bluez.Pair(pctx, bus, d.Path)
		cancel()
		if b.agent != nil {
			b.agent.Done()
		}
		if err == nil {
			// Paired at the person's request: trusted, so it connects
			// again without asking, and connected now (as GNOME does).
			tctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = bluez.SetTrusted(tctx, bus, d.Path, true)
			cancel()
			c.btSetBusy(id, "connecting")
			cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			if cerr := bluez.Connect(cctx, bus, d.Path); cerr != nil {
				c.btFailed(id, cerr)
			}
			cancel()
		}
		b.mu.Lock()
		delete(b.initiated, d.Path)
		b.mu.Unlock()
	case "connect":
		c.btSetBusy(id, "connecting")
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = bluez.Connect(cctx, bus, d.Path)
		cancel()
	case "disconnect":
		c.btSetBusy(id, "disconnecting")
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = bluez.Disconnect(cctx, bus, d.Path)
		cancel()
	case "forget":
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = bluez.Remove(cctx, bus, st.Adapter.Path, d.Path)
		cancel()
	case "trust", "untrust":
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = bluez.SetTrusted(cctx, bus, d.Path, op == "trust")
		cancel()
	default:
		return c.BluetoothState(), errors.New("bluetooth: unknown device action")
	}
	if op == "pair" || op == "connect" || err != nil {
		c.btFailed(id, err)
	}
	b.mu.Lock()
	delete(b.busy, id)
	b.mu.Unlock()
	c.btAudit("device", "bluetooth."+op, data, err)
	b.mon.Refresh()
	c.btPublish()
	return c.BluetoothState(), btErr(err)
}

// ---- The pairing questions: the agent's Prompter ---------------------------

type btPrompter struct{ c *Core }

func (p btPrompter) Ask(ctx context.Context, q bluez.Question) (bluez.Answer, error) {
	return p.c.btAsk(ctx, q)
}

func (p btPrompter) Show(q bluez.Question) func() { return p.c.btShow(q) }

// btAsk shows a question in the shell UI and waits for the person.
// Without a shell UI the answer is no.
func (c *Core) btAsk(ctx context.Context, q bluez.Question) (bluez.Answer, error) {
	b := c.btInit()
	if !c.hasUI() {
		return bluez.Answer{}, bluez.ErrNoUI
	}
	bq := &btQuestion{q: q, ch: make(chan bluez.Answer, 1)}
	b.mu.Lock()
	b.questions[q.ID] = bq
	b.mu.Unlock()
	defer c.btQuestionDone(q.ID)
	c.Broadcast("bluetooth-question", q)
	select {
	case a := <-bq.ch:
		return a, nil
	case <-ctx.Done():
		return bluez.Answer{}, ctx.Err()
	}
}

// btShow shows a code with nothing to answer until done is called.
func (c *Core) btShow(q bluez.Question) func() {
	b := c.btInit()
	b.mu.Lock()
	b.questions[q.ID] = &btQuestion{q: q}
	b.mu.Unlock()
	c.Broadcast("bluetooth-question", q)
	return func() { c.btQuestionDone(q.ID) }
}

func (c *Core) btQuestionDone(id string) {
	b := c.btInit()
	b.mu.Lock()
	_, ok := b.questions[id]
	delete(b.questions, id)
	b.mu.Unlock()
	if ok {
		c.Broadcast("bluetooth-question-done", map[string]any{"id": id})
	}
}

// BluetoothQuestions are the questions waiting (a shell UI that starts
// while one waits shows it).
func (c *Core) BluetoothQuestions() []bluez.Question {
	b := c.btInit()
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []bluez.Question{}
	for _, q := range b.questions {
		out = append(out, q.q)
	}
	return out
}

// BluetoothAnswer is the person's answer from the shell UI's sheet: yes
// or no, and the PIN or passkey typed (checked here, never logged).
func (c *Core) BluetoothAnswer(id string, accept bool, value string) error {
	b := c.btInit()
	b.mu.Lock()
	bq, ok := b.questions[id]
	b.mu.Unlock()
	if !ok {
		return errors.New(i18n.G("That question is over."))
	}
	if bq.ch == nil {
		// A code shown: the person's Cancel stops the pairing.
		c.btQuestionDone(id)
		if b.agent != nil {
			b.agent.Done()
		}
		return nil
	}
	if accept {
		switch bq.q.Kind {
		case bluez.AskPasskey:
			if _, ok := bluez.ParsePasskey(value); !ok {
				return errors.New(i18n.G("Type the six digits the other device shows."))
			}
		case bluez.AskPin:
			if !bluez.ValidPin(value) {
				return errors.New(i18n.G("A PIN is 1 to 16 letters or digits, without spaces."))
			}
		default:
			value = ""
		}
	} else {
		value = ""
	}
	select {
	case bq.ch <- bluez.Answer{Accept: accept, Value: value}:
	default:
	}
	return nil
}
