package dbus

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// Standard names.
const (
	BusName      = "org.freedesktop.DBus"
	BusPath      = ObjectPath("/org/freedesktop/DBus")
	PropertiesIf = "org.freedesktop.DBus.Properties"
)

// Handler answers a method call on an exported object: the reply's
// signature and values, or an error (a *Error names the D-Bus error).
type Handler func(m *Message) (sig string, body []any, err error)

// Match selects signals; empty fields match anything.
type Match struct {
	Sender    string // a well-known or unique name
	Path      ObjectPath
	Interface string
	Member    string
}

func (m Match) rule() string {
	parts := []string{"type='signal'"}
	if m.Sender != "" {
		parts = append(parts, "sender='"+m.Sender+"'")
	}
	if m.Path != "" {
		parts = append(parts, "path='"+string(m.Path)+"'")
	}
	if m.Interface != "" {
		parts = append(parts, "interface='"+m.Interface+"'")
	}
	if m.Member != "" {
		parts = append(parts, "member='"+m.Member+"'")
	}
	return strings.Join(parts, ",")
}

type subscription struct {
	match Match
	ch    chan *Message
}

// Conn is a connection to a bus.
type Conn struct {
	c      net.Conn
	wmu    sync.Mutex
	serial atomic.Uint32
	name   string

	mu       sync.Mutex
	calls    map[uint32]chan *Message
	handlers map[string]Handler
	subs     []*subscription
	owners   map[string]string // well-known name -> unique name, for matching signals
	err      error
	done     chan struct{}
	skips    atomic.Int64 // messages read but not decoded
}

// SystemBus connects to the system bus.
func SystemBus(ctx context.Context) (*Conn, error) {
	addr := os.Getenv("DBUS_SYSTEM_BUS_ADDRESS")
	if addr == "" {
		addr = "unix:path=/run/dbus/system_bus_socket"
	}
	return Dial(ctx, addr)
}

// SessionBus connects to the session bus of this login.
func SessionBus(ctx context.Context) (*Conn, error) {
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
			addr = "unix:path=" + rt + "/bus"
		} else {
			return nil, errors.New("dbus: no session bus address")
		}
	}
	return Dial(ctx, addr)
}

// socketPath picks the Unix socket of a bus address (the first unix:
// entry with path= or abstract=).
func socketPath(addr string) (string, error) {
	for _, a := range strings.Split(addr, ";") {
		if !strings.HasPrefix(a, "unix:") {
			continue
		}
		for _, kv := range strings.Split(strings.TrimPrefix(a, "unix:"), ",") {
			k, v, _ := strings.Cut(kv, "=")
			v = unescapeAddr(v)
			switch k {
			case "path":
				return v, nil
			case "abstract":
				return "@" + v, nil
			}
		}
	}
	return "", fmt.Errorf("dbus: no Unix socket in address %q", addr)
}

func unescapeAddr(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Dial connects to a bus address, authenticates and says Hello.
func Dial(ctx context.Context, addr string) (*Conn, error) {
	path, err := socketPath(addr)
	if err != nil {
		return nil, err
	}
	if err := host.CheckSocket(path); err != nil {
		return nil, err
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	conn, err := NewConn(ctx, c)
	if err != nil {
		c.Close()
		return nil, err
	}
	return conn, nil
}

// NewConn authenticates on an open stream (EXTERNAL, with this process's
// uid) and says Hello. Tests give it one end of a pipe.
func NewConn(ctx context.Context, c net.Conn) (*Conn, error) {
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	} else {
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	}
	r := bufio.NewReader(c)
	uid := hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))
	if _, err := c.Write([]byte("\x00AUTH EXTERNAL " + uid + "\r\n")); err != nil {
		return nil, err
	}
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "OK ") {
		return nil, fmt.Errorf("dbus: authentication refused: %s", strings.TrimSpace(line))
	}
	if _, err := c.Write([]byte("BEGIN\r\n")); err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	conn := &Conn{c: c, calls: map[uint32]chan *Message{}, handlers: map[string]Handler{}, owners: map[string]string{}, done: make(chan struct{})}
	go conn.loop(r)
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	body, err := conn.Call(hctx, BusName, BusPath, BusName, "Hello", "")
	if err != nil {
		conn.Close()
		return nil, err
	}
	if len(body) == 1 {
		conn.name, _ = body[0].(string)
	}
	return conn, nil
}

// Name is this connection's unique name.
func (c *Conn) Name() string { return c.name }

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close ends the connection.
func (c *Conn) Close() error { return c.c.Close() }

func (c *Conn) send(m *Message) error {
	b, err := m.marshal()
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_ = c.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err = c.c.Write(b)
	return err
}

func (c *Conn) nextSerial() uint32 {
	for {
		s := c.serial.Add(1)
		if s != 0 {
			return s
		}
	}
}

// Call calls a method and waits for its reply.
func (c *Conn) Call(ctx context.Context, dest string, path ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	return c.call(ctx, 0, dest, path, iface, member, sig, args...)
}

// CallInteractive is Call with the flag that lets the service ask for
// interactive authorization (polkit) on the caller's behalf.
func (c *Conn) CallInteractive(ctx context.Context, dest string, path ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	return c.call(ctx, FlagAllowInteractiveAuthoriz, dest, path, iface, member, sig, args...)
}

func (c *Conn) call(ctx context.Context, flags byte, dest string, path ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	m := &Message{Type: TypeMethodCall, Flags: flags, Serial: c.nextSerial(), Destination: dest, Path: path, Interface: iface, Member: member, Signature: sig, Body: args}
	ch := make(chan *Message, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return nil, c.err
	}
	c.calls[m.Serial] = ch
	c.mu.Unlock()
	if err := c.send(m); err != nil {
		c.mu.Lock()
		delete(c.calls, m.Serial)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return nil, errors.New("dbus: connection closed")
		}
		if r.Type == TypeError {
			msg := ""
			if len(r.Body) > 0 {
				msg, _ = r.Body[0].(string)
			}
			return nil, &Error{Name: r.ErrorName, Message: msg}
		}
		return r.Body, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.calls, m.Serial)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

// Emit sends a signal from this connection (a service's
// PropertiesChanged, InterfacesAdded; the tests' fake services).
func (c *Conn) Emit(path ObjectPath, iface, member, sig string, args ...any) error {
	return c.send(&Message{Type: TypeSignal, Serial: c.nextSerial(), Path: path, Interface: iface, Member: member, Signature: sig, Body: args})
}

// HasOwner reports whether a well-known name has an owner on the bus,
// without starting its service (a call to it would ask the bus to
// activate it).
func (c *Conn) HasOwner(ctx context.Context, name string) (bool, error) {
	body, err := c.Call(ctx, BusName, BusPath, BusName, "NameHasOwner", "s", name)
	if err != nil {
		return false, err
	}
	if len(body) != 1 {
		return false, errors.New("dbus: bad NameHasOwner reply")
	}
	ok, _ := body[0].(bool)
	return ok, nil
}

// Export answers method calls on path and interface with h.
func (c *Conn) Export(path ObjectPath, iface string, h Handler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h == nil {
		delete(c.handlers, string(path)+"\x00"+iface)
		return
	}
	c.handlers[string(path)+"\x00"+iface] = h
}

// Subscribe adds a match rule on the bus and returns its signals. The
// channel is buffered; signals that do not fit are dropped (callers treat
// a signal as "something changed", never as the only copy of a state).
func (c *Conn) Subscribe(ctx context.Context, m Match) (<-chan *Message, func(), error) {
	if _, err := c.Call(ctx, BusName, BusPath, BusName, "AddMatch", "s", m.rule()); err != nil {
		return nil, nil, err
	}
	// A well-known sender: signals carry the unique name of its owner.
	if m.Sender != "" && !strings.HasPrefix(m.Sender, ":") {
		if body, err := c.Call(ctx, BusName, BusPath, BusName, "GetNameOwner", "s", m.Sender); err == nil && len(body) == 1 {
			owner, _ := body[0].(string)
			c.mu.Lock()
			c.owners[m.Sender] = owner
			c.mu.Unlock()
		}
	}
	s := &subscription{match: m, ch: make(chan *Message, 256)}
	c.mu.Lock()
	c.subs = append(c.subs, s)
	c.mu.Unlock()
	cancel := func() {
		c.mu.Lock()
		for i, x := range c.subs {
			if x == s {
				c.subs = append(c.subs[:i], c.subs[i+1:]...)
				break
			}
		}
		c.mu.Unlock()
		ctx, cl := context.WithTimeout(context.Background(), 2*time.Second)
		defer cl()
		_, _ = c.Call(ctx, BusName, BusPath, BusName, "RemoveMatch", "s", m.rule())
	}
	return s.ch, cancel, nil
}

// SetOwner records the unique name that owns a well-known name (from
// NameOwnerChanged), so signals from the new owner still match.
func (c *Conn) SetOwner(name, owner string) {
	c.mu.Lock()
	c.owners[name] = owner
	c.mu.Unlock()
}

// Owner is the recorded unique name of a well-known name.
func (c *Conn) Owner(name string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.owners[name]
}

func (c *Conn) matches(s *subscription, m *Message) bool {
	if s.match.Sender != "" && s.match.Sender != m.Sender {
		if strings.HasPrefix(s.match.Sender, ":") || c.owners[s.match.Sender] != m.Sender {
			return false
		}
	}
	if s.match.Path != "" && s.match.Path != m.Path {
		return false
	}
	if s.match.Interface != "" && s.match.Interface != m.Interface {
		return false
	}
	if s.match.Member != "" && s.match.Member != m.Member {
		return false
	}
	return true
}

func (c *Conn) loop(r *bufio.Reader) {
	var err error
	defer func() {
		c.mu.Lock()
		if err == nil {
			err = errors.New("dbus: connection closed")
		}
		c.err = err
		for k, ch := range c.calls {
			close(ch)
			delete(c.calls, k)
		}
		for _, s := range c.subs {
			close(s.ch)
		}
		c.subs = nil
		c.mu.Unlock()
		close(c.done)
		c.c.Close()
	}()
	for {
		var m *Message
		m, err = readMessage(r)
		if err != nil {
			var se *skipError
			if errors.As(err, &se) {
				// One message the client does not decode: it was read
				// whole, the next one is intact. Dropping the connection
				// here would let any peer that may send to this one (on
				// the system bus, any local user's signal) cut it.
				err = nil
				c.skip(se)
				continue
			}
			return
		}
		c.handle(m)
	}
}

// handle routes one decoded message. A bug in routing must not end the
// connection's loop (the locks are released by defer for that reason).
func (c *Conn) handle(m *Message) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("dbus: a message from %s (%s.%s) panicked: %v", m.Sender, m.Interface, m.Member, p)
		}
	}()
	switch m.Type {
	case TypeMethodReturn, TypeError:
		if ch, ok := c.takeCall(m.ReplySerial); ok {
			ch <- m
		}
	case TypeSignal:
		c.deliver(m)
	case TypeMethodCall:
		c.mu.Lock()
		h := c.handlers[string(m.Path)+"\x00"+m.Interface]
		c.mu.Unlock()
		go c.dispatch(m, h)
	}
}

// takeCall removes and returns the channel of a call waiting for serial.
func (c *Conn) takeCall(serial uint32) (chan *Message, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.calls[serial]
	delete(c.calls, serial)
	return ch, ok
}

// deliver passes a signal to every matching subscription that has room.
func (c *Conn) deliver(m *Message) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.subs {
		if c.matches(s, m) {
			select {
			case s.ch <- m:
			default:
			}
		}
	}
}

// skip answers what waits on a message that was not decoded: a call of
// this connection gets an error instead of waiting until its context
// ends, and a caller of an exported method gets an error reply. Signals
// are dropped. The first skips are logged, then one in a thousand.
func (c *Conn) skip(se *skipError) {
	if n := c.skips.Add(1); n <= 5 || n%1000 == 0 {
		from := ""
		if se.msg != nil {
			from = " from " + se.msg.Sender
		}
		log.Printf("dbus: skipped a message%s (%d so far): %v", from, n, se.err)
	}
	m := se.msg
	if m == nil {
		return
	}
	switch m.Type {
	case TypeMethodReturn, TypeError:
		if ch, ok := c.takeCall(m.ReplySerial); ok {
			ch <- &Message{Type: TypeError, ReplySerial: m.ReplySerial, Sender: m.Sender,
				ErrorName: "org.freedesktop.DBus.Error.InvalidArgs", Signature: "s", Body: []any{"reply not decoded: " + se.err.Error()}}
		}
	case TypeMethodCall:
		if m.Flags&FlagNoReplyExpected != 0 || m.Sender == "" {
			return
		}
		go func() {
			_ = c.send(&Message{Type: TypeError, Serial: c.nextSerial(), ReplySerial: m.Serial, Destination: m.Sender,
				ErrorName: "org.freedesktop.DBus.Error.InvalidArgs", Signature: "s", Body: []any{"message not decoded"}})
		}()
	}
}

func (c *Conn) dispatch(m *Message, h Handler) {
	var sig string
	var body []any
	var err error
	switch {
	case m.Interface == "org.freedesktop.DBus.Peer" && m.Member == "Ping":
	case h == nil:
		err = &Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: "no such method"}
	default:
		sig, body, err = c.runHandler(h, m)
	}
	if m.Flags&FlagNoReplyExpected != 0 {
		return
	}
	r := &Message{Serial: c.nextSerial(), ReplySerial: m.Serial, Destination: m.Sender}
	if err != nil {
		var de *Error
		if !errors.As(err, &de) {
			de = &Error{Name: "org.freedesktop.DBus.Error.Failed", Message: err.Error()}
		}
		r.Type, r.ErrorName, r.Signature, r.Body = TypeError, de.Name, "s", []any{de.Message}
	} else {
		r.Type, r.Signature, r.Body = TypeMethodReturn, sig, body
	}
	if err := c.send(r); err != nil {
		// The reply could not be encoded: say so rather than leave the
		// caller waiting.
		_ = c.send(&Message{Type: TypeError, Serial: c.nextSerial(), ReplySerial: m.Serial, Destination: m.Sender,
			ErrorName: "org.freedesktop.DBus.Error.Failed", Signature: "s", Body: []any{"reply could not be encoded"}})
	}
}

// runHandler runs an exported method's handler; a panic in it becomes an error
// reply instead of the end of the daemon.
func (c *Conn) runHandler(h Handler, m *Message) (sig string, body []any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("dbus: the handler of %s.%s panicked: %v", m.Interface, m.Member, p)
			sig, body, err = "", nil, &Error{Name: "org.freedesktop.DBus.Error.Failed", Message: "internal error"}
		}
	}()
	return h(m)
}

// GetProperty reads one property.
func (c *Conn) GetProperty(ctx context.Context, dest string, path ObjectPath, iface, prop string) (any, error) {
	body, err := c.Call(ctx, dest, path, PropertiesIf, "Get", "ss", iface, prop)
	if err != nil {
		return nil, err
	}
	if len(body) != 1 {
		return nil, errors.New("dbus: bad Get reply")
	}
	v, _ := body[0].(Variant)
	return v.Value, nil
}

// GetAll reads every property of an interface.
func (c *Conn) GetAll(ctx context.Context, dest string, path ObjectPath, iface string) (map[string]any, error) {
	body, err := c.Call(ctx, dest, path, PropertiesIf, "GetAll", "s", iface)
	if err != nil {
		return nil, err
	}
	if len(body) != 1 {
		return nil, errors.New("dbus: bad GetAll reply")
	}
	m, _ := body[0].(map[string]any)
	out := map[string]any{}
	for k, v := range m {
		if vv, ok := v.(Variant); ok {
			out[k] = vv.Value
		}
	}
	return out, nil
}

// SetProperty writes one property.
func (c *Conn) SetProperty(ctx context.Context, dest string, path ObjectPath, iface, prop string, v Variant) error {
	_, err := c.CallInteractive(ctx, dest, path, PropertiesIf, "Set", "ssv", iface, prop, v)
	return err
}
