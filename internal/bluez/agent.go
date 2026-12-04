package bluez

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// The pairing agent. BlueZ asks the session's agent whenever pairing
// needs the person: to compare a number shown on both devices, to type a
// passkey or a PIN the other device shows, to see a passkey or a PIN to
// type on the other device, to allow a device that asks to pair, or to
// allow a service of a device that is not trusted.
//
// How it is kept the person's:
//
//  1. Only bluetoothd may ask: the system bus's policy for BlueZ lets only
//     root send to the org.bluez.Agent1 interface, and the agent answers
//     only the current owner of org.bluez (the sender of the call, as the
//     bus stamps it) and refuses everyone else.
//  2. Every call is checked: its member, its signature, its arguments
//     (device paths of BlueZ's form, passkeys of six digits at most, PINs
//     of printable characters), before anything is shown.
//  3. Every question goes to the person in the shell UI (Prompter): a
//     sheet that opens on its refusing button. No answer within the time
//     limit is a refusal; a device that asks to pair by itself is never
//     accepted without the person. Agents and the Settings program never
//     see a question, a PIN or a passkey (the shell sends them to the
//     shell UI's connection only), and the activity log records that a
//     question was asked and what the person decided, never a code.
//  4. A handler that fails refuses: errors become org.bluez.Error.Rejected,
//     and a panic in a handler is an error reply (internal/dbus).

// Agent errors BlueZ understands.
var (
	errRejected = &dbus.Error{Name: "org.bluez.Error.Rejected", Message: "refused"}
	errCanceled = &dbus.Error{Name: "org.bluez.Error.Canceled", Message: "cancelled"}
	errNotOwner = &dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied", Message: "only bluetoothd may ask"}
)

// ErrNoUI is a Prompter's answer when there is no shell UI to ask.
var ErrNoUI = errors.New("no shell UI to ask")

// Kinds of questions.
const (
	AskConfirm        = "confirm"         // the same number on both devices? (numeric comparison)
	AskPasskey        = "passkey"         // type the six digits the other device shows
	AskPin            = "pin"             // type the PIN (older devices: often 0000)
	AskDisplayPasskey = "display-passkey" // type this number on the other device
	AskDisplayPin     = "display-pin"     // type this PIN on the other device
	AskAuthorize      = "authorize"       // a device asks to pair
	AskService        = "service"         // a device asks to use a service
)

// Question is one question for the person.
type Question struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Device is the device's name; Type its kind (audio, input, ...).
	Device string `json:"device"`
	Type   string `json:"type"`
	// Code is the number to compare or to type on the other device
	// ("042195"), or the PIN to type there.
	Code string `json:"code,omitempty"`
	// Entered is how many digits of Code were typed on the other device
	// (display-passkey).
	Entered int `json:"entered,omitempty"`
	// Service is the service asked for, in words.
	Service string `json:"service,omitempty"`
	// Incoming: the device asked; the person did not start this pairing.
	Incoming bool `json:"incoming"`
	// Deadline is when the question is refused without an answer.
	Deadline time.Time `json:"deadline"`
}

// Answer is the person's answer: Accept, and the value typed (a PIN or a
// passkey).
type Answer struct {
	Accept bool
	Value  string
}

// Prompter asks the person (the shell UI). Ask waits for the answer;
// Show shows a code with nothing to answer (the display kinds) until the
// returned function is called.
type Prompter interface {
	Ask(ctx context.Context, q Question) (Answer, error)
	Show(q Question) (done func())
}

// Agent is BlueZ's pairing agent for the session.
type Agent struct {
	Prompter Prompter
	// Lookup gives a device's name and type from the current state.
	Lookup func(dbus.ObjectPath) (name, typ string)
	// Initiated reports whether the person started pairing with the device
	// (from Settings) in the last minutes.
	Initiated func(dbus.ObjectPath) bool
	// Timeout bounds the wait for the person (BlueZ itself gives up after
	// about half a minute for some methods; a question still open then is
	// refused).
	Timeout time.Duration
	// Audit records that a question was asked and the decision.
	Audit func(kind, decision string, incoming bool)

	mu     sync.Mutex
	owner  func() string
	cancel context.CancelFunc // the question waiting
	shown  func()             // the code shown
}

// Register exports the agent on a system bus connection and makes it
// BlueZ's default agent ("KeyboardDisplay": the computer has both, so
// BlueZ picks the strongest pairing the other device allows).
func (a *Agent) Register(ctx context.Context, bus *dbus.Conn) error {
	a.mu.Lock()
	a.owner = func() string { return bus.Owner(Dest) }
	a.mu.Unlock()
	if bus.Owner(Dest) == "" {
		if b, err := bus.Call(ctx, dbus.BusName, dbus.BusPath, dbus.BusName, "GetNameOwner", "s", Dest); err == nil && len(b) == 1 {
			o, _ := b[0].(string)
			bus.SetOwner(Dest, o)
		}
	}
	bus.Export(AgentPath, AgentIf, a.Handle)
	if _, err := bus.Call(ctx, Dest, ManagerPath, AgentMgrIf, "RegisterAgent", "os", AgentPath, "KeyboardDisplay"); err != nil &&
		dbus.ErrorName(err) != "org.bluez.Error.AlreadyExists" {
		return err
	}
	_, err := bus.Call(ctx, Dest, ManagerPath, AgentMgrIf, "RequestDefaultAgent", "o", AgentPath)
	return err
}

func newQuestionID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "bt-" + hex.EncodeToString(b)
}

// signatures of Agent1's methods.
var agentSigs = map[string]string{
	"Release": "", "Cancel": "",
	"RequestPinCode": "o", "DisplayPinCode": "os", "RequestPasskey": "o", "DisplayPasskey": "ouq",
	"RequestConfirmation": "ou", "RequestAuthorization": "o", "AuthorizeService": "os",
}

// Handle answers BlueZ's calls.
func (a *Agent) Handle(m *dbus.Message) (string, []any, error) {
	a.mu.Lock()
	owner := a.owner
	a.mu.Unlock()
	if owner == nil || m.Sender == "" || m.Sender != owner() {
		log.Printf("bluetooth agent: refused %s from %s (not bluetoothd)", m.Member, m.Sender)
		return "", nil, errNotOwner
	}
	want, ok := agentSigs[m.Member]
	if !ok {
		return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: m.Member}
	}
	if m.Signature != want || len(m.Body) != len(want) {
		return "", nil, errRejected
	}
	switch m.Member {
	case "Release":
		a.stop()
		return "", nil, nil
	case "Cancel":
		// BlueZ gave up on the question (the other device cancelled, a
		// timeout): close what is shown.
		a.stop()
		return "", nil, nil
	}
	dev, _ := m.Body[0].(dbus.ObjectPath)
	if !ValidDevice(dev) {
		return "", nil, errRejected
	}
	q := Question{ID: newQuestionID(), Incoming: a.Initiated == nil || !a.Initiated(dev)}
	if a.Lookup != nil {
		q.Device, q.Type = a.Lookup(dev)
	}
	if q.Device == "" {
		q.Device = i18n.G("A Bluetooth device")
		q.Type = "other"
	}
	switch m.Member {
	case "RequestConfirmation":
		pk, _ := m.Body[1].(uint32)
		if pk > 999999 {
			return "", nil, errRejected
		}
		q.Kind, q.Code = AskConfirm, fmt.Sprintf("%06d", pk)
		ans, err := a.ask(q)
		if err != nil || !ans.Accept {
			return "", nil, refusal(err)
		}
		return "", nil, nil
	case "RequestAuthorization":
		// A device asks to pair with no code to compare ("just works"):
		// only the person decides, and a device that asks by itself is
		// never taken without them.
		q.Kind = AskAuthorize
		ans, err := a.ask(q)
		if err != nil || !ans.Accept {
			return "", nil, refusal(err)
		}
		return "", nil, nil
	case "AuthorizeService":
		uuid, _ := m.Body[1].(string)
		q.Kind, q.Service = AskService, ServiceName(uuid)
		ans, err := a.ask(q)
		if err != nil || !ans.Accept {
			return "", nil, refusal(err)
		}
		return "", nil, nil
	case "RequestPasskey":
		q.Kind = AskPasskey
		ans, err := a.ask(q)
		if err != nil || !ans.Accept {
			return "", nil, refusal(err)
		}
		pk, ok := ParsePasskey(ans.Value)
		if !ok {
			return "", nil, errRejected
		}
		return "u", []any{pk}, nil
	case "RequestPinCode":
		q.Kind = AskPin
		ans, err := a.ask(q)
		if err != nil || !ans.Accept {
			return "", nil, refusal(err)
		}
		if !ValidPin(ans.Value) {
			return "", nil, errRejected
		}
		return "s", []any{ans.Value}, nil
	case "DisplayPasskey":
		pk, _ := m.Body[1].(uint32)
		entered, _ := m.Body[2].(uint16)
		if pk > 999999 || entered > 6 {
			return "", nil, errRejected
		}
		q.Kind, q.Code, q.Entered = AskDisplayPasskey, fmt.Sprintf("%06d", pk), int(entered)
		a.show(q)
		return "", nil, nil
	case "DisplayPinCode":
		pin, _ := m.Body[1].(string)
		if !ValidPin(pin) {
			return "", nil, errRejected
		}
		q.Kind, q.Code = AskDisplayPin, pin
		a.show(q)
		return "", nil, nil
	}
	return "", nil, errRejected
}

func refusal(err error) error {
	if errors.Is(err, context.Canceled) {
		return errCanceled
	}
	return errRejected
}

// ask puts one question to the person and waits, at most Timeout. A new
// question replaces one still waiting (BlueZ asks one at a time; a second
// one means the first is over).
func (a *Agent) ask(q Question) (Answer, error) {
	if a.Prompter == nil {
		return Answer{}, ErrNoUI
	}
	to := a.Timeout
	if to <= 0 {
		to = 60 * time.Second
	}
	q.Deadline = time.Now().Add(to)
	ctx, cancel := context.WithTimeout(context.Background(), to)
	defer cancel()
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	if a.shown != nil {
		a.shown()
		a.shown = nil
	}
	a.cancel = cancel
	a.mu.Unlock()
	if a.Audit != nil {
		a.Audit(q.Kind, "ask", q.Incoming)
	}
	ans, err := a.Prompter.Ask(ctx, q)
	a.mu.Lock()
	a.cancel = nil
	a.mu.Unlock()
	if err != nil {
		ans = Answer{}
	}
	if a.Audit != nil {
		d := "decline"
		switch {
		case err == nil && ans.Accept:
			d = "confirm"
		case errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded:
			d = "expire"
		}
		a.Audit(q.Kind, d, q.Incoming)
	}
	return ans, err
}

// show shows a code until BlueZ cancels, pairing ends, or the time limit.
func (a *Agent) show(q Question) {
	if a.Prompter == nil {
		return
	}
	to := a.Timeout
	if to <= 0 {
		to = 60 * time.Second
	}
	q.Deadline = time.Now().Add(to)
	a.mu.Lock()
	if a.shown != nil {
		a.shown()
	}
	done := a.Prompter.Show(q)
	var once sync.Once
	stop := func() { once.Do(done) }
	a.shown = stop
	a.mu.Unlock()
	if a.Audit != nil {
		a.Audit(q.Kind, "show", q.Incoming)
	}
	time.AfterFunc(to, stop)
}

// stop ends what the agent asks or shows.
func (a *Agent) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if a.shown != nil {
		a.shown()
		a.shown = nil
	}
}

// Done closes a code shown for a device once pairing is over (the shell
// calls it when the device is paired or the pairing failed).
func (a *Agent) Done() { a.stop() }

// ParsePasskey reads a passkey the person typed: one to six digits.
func ParsePasskey(s string) (uint32, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 6 {
		return 0, false
	}
	var n uint32
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + uint32(r-'0')
	}
	return n, true
}

// ValidPin checks a PIN: 1 to 16 printable ASCII characters (BlueZ's
// limit for legacy pairing).
func ValidPin(s string) bool {
	if len(s) == 0 || len(s) > 16 {
		return false
	}
	for _, r := range s {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

// ServiceName names a profile's UUID in words for the person.
func ServiceName(uuid string) string {
	u := strings.ToLower(uuid)
	if len(u) == 36 && strings.HasSuffix(u, "-0000-1000-8000-00805f9b34fb") && strings.HasPrefix(u, "0000") {
		switch u[4:8] {
		case "110a", "110b", "110d":
			return i18n.G("audio")
		case "110c", "110e", "110f":
			return i18n.G("media controls")
		case "1108", "1112", "111e", "111f", "1131":
			return i18n.G("calls (headset)")
		case "1124", "1812":
			return i18n.G("keyboard, mouse or controller input")
		case "1105", "1106":
			return i18n.G("file transfer")
		case "1115", "1116", "1117":
			return i18n.G("network sharing")
		case "112f", "1132", "1133":
			return i18n.G("contacts and messages")
		case "180f":
			return i18n.G("battery level")
		}
	}
	return i18n.G("a service")
}
