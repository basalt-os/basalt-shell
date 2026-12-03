package dbus

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	settings := map[string]map[string]Variant{
		"connection": {
			"id":          MakeVariant("Office"),
			"uuid":        MakeVariant("0f1e2d3c-0000-4000-8000-000000000001"),
			"type":        MakeVariant("vpn"),
			"autoconnect": MakeVariant(false),
		},
		"vpn": {
			"service-type": MakeVariant("org.freedesktop.NetworkManager.openvpn"),
			"data":         MakeVariant(map[string]string{"remote": "192.0.2.1", "password-flags": "1"}),
		},
	}
	m := &Message{Type: TypeMethodCall, Serial: 7, Path: "/org/freedesktop/NetworkManager/Settings", Interface: "org.freedesktop.NetworkManager.Settings",
		Member: "AddConnection", Destination: "org.freedesktop.NetworkManager", Signature: "a{sa{sv}}ua(yv)adx",
		Body: []any{settings, uint32(3), []any{[]any{byte(1), MakeVariant("x")}}, []any{1.5, -2.25}, int64(-9)}}
	b, err := m.marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := readMessage(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if got.Member != "AddConnection" || got.Serial != 7 || got.Signature != m.Signature || len(got.Body) != 5 {
		t.Fatalf("header: %+v", got)
	}
	s := got.Body[0].(map[string]any)
	conn := s["connection"].(map[string]any)
	if conn["id"].(Variant).Value != "Office" || conn["autoconnect"].(Variant).Value != false {
		t.Fatalf("connection: %v", conn)
	}
	data := s["vpn"].(map[string]any)["data"].(Variant).Value.(map[string]any)
	if data["remote"] != "192.0.2.1" || data["password-flags"] != "1" {
		t.Fatalf("data: %v", data)
	}
	if got.Body[1] != uint32(3) || got.Body[4] != int64(-9) {
		t.Fatalf("scalars: %v %v", got.Body[1], got.Body[4])
	}
	if !reflect.DeepEqual(got.Body[3], []any{1.5, -2.25}) {
		t.Fatalf("doubles: %v", got.Body[3])
	}
	// Encoding the decoded values again gives the same bytes.
	m2 := *got
	b2, err := m2.marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, b2) {
		t.Fatal("decoded values do not encode to the same message")
	}
}

func TestEmptyArrayAlignment(t *testing.T) {
	// An empty array of 8-aligned elements still pads after its length.
	m := &Message{Type: TypeMethodReturn, Serial: 2, ReplySerial: 1, Signature: "ya{sv}y", Body: []any{byte(1), map[string]Variant{}, byte(2)}}
	b, err := m.marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := readMessage(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if got.Body[0] != byte(1) || got.Body[2] != byte(2) || len(got.Body[1].(map[string]any)) != 0 {
		t.Fatalf("body: %v", got.Body)
	}
}

func TestBadValues(t *testing.T) {
	for _, m := range []*Message{
		{Type: TypeMethodCall, Serial: 1, Signature: "o", Body: []any{ObjectPath("not/a/path")}},
		{Type: TypeMethodCall, Serial: 1, Signature: "s", Body: []any{"\xff"}},
		{Type: TypeMethodCall, Serial: 1, Signature: "u", Body: []any{"x"}},
		{Type: TypeMethodCall, Serial: 1, Signature: "a{s", Body: []any{nil}},
		{Type: TypeMethodCall, Serial: 1, Signature: "ss", Body: []any{"one"}},
	} {
		if _, err := m.marshal(); err == nil {
			t.Errorf("%q %v: encoded", m.Signature, m.Body)
		}
	}
	// A truncated message is refused, not a panic.
	m := &Message{Type: TypeMethodCall, Serial: 1, Signature: "as", Body: []any{[]string{"a", "b"}}}
	b, _ := m.marshal()
	for n := 0; n < len(b); n++ {
		if _, err := readMessage(bytes.NewReader(b[:n])); err == nil {
			t.Fatalf("a message cut at %d bytes was read", n)
		}
	}
}

func TestSocketPath(t *testing.T) {
	for in, want := range map[string]string{
		"unix:path=/run/user/1000/bus":                   "/run/user/1000/bus",
		"unix:path=/run/dbus/system_bus_socket,guid=abc": "/run/dbus/system_bus_socket",
		"tcp:host=x;unix:abstract=/tmp/dbus-x":           "@/tmp/dbus-x",
		"unix:path=/tmp/a%20b":                           "/tmp/a b",
	} {
		got, err := socketPath(in)
		if err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
}

// fakeBus plays the bus on one end of a pipe: the authentication, Hello,
// AddMatch, and whatever the test does with the messages it receives.
type fakeBus struct {
	t   *testing.T
	c   net.Conn
	r   *bufio.Reader
	ser uint32
}

func newFakeBus(t *testing.T) (*Conn, *fakeBus) {
	a, b := net.Pipe()
	fb := &fakeBus{t: t, c: b, r: bufio.NewReader(b)}
	done := make(chan *Conn)
	go func() {
		c, err := NewConn(context.Background(), a)
		if err != nil {
			t.Error(err)
		}
		done <- c
	}()
	line, _ := fb.r.ReadString('\n')
	if !strings.HasPrefix(line, "\x00AUTH EXTERNAL ") {
		t.Fatalf("auth: %q", line)
	}
	b.Write([]byte("OK 0123456789abcdef\r\n"))
	if line, _ := fb.r.ReadString('\n'); line != "BEGIN\r\n" {
		t.Fatalf("begin: %q", line)
	}
	hello := fb.read()
	if hello.Member != "Hello" {
		t.Fatalf("hello: %+v", hello)
	}
	fb.reply(hello, "s", ":1.42")
	return <-done, fb
}

func (fb *fakeBus) read() *Message {
	fb.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	m, err := readMessage(fb.r)
	if err != nil {
		fb.t.Fatal(err)
	}
	return m
}

func (fb *fakeBus) write(m *Message) {
	fb.ser++
	m.Serial = fb.ser
	b, err := m.marshal()
	if err != nil {
		fb.t.Fatal(err)
	}
	fb.c.Write(b)
}

func (fb *fakeBus) reply(to *Message, sig string, body ...any) {
	fb.write(&Message{Type: TypeMethodReturn, ReplySerial: to.Serial, Sender: BusName, Signature: sig, Body: body})
}

func TestConn(t *testing.T) {
	c, fb := newFakeBus(t)
	defer c.Close()
	if c.Name() != ":1.42" {
		t.Fatalf("name %q", c.Name())
	}

	// A call and its reply.
	res := make(chan []any)
	go func() {
		body, err := c.Call(context.Background(), "org.example", "/org/example", "org.example.I", "Echo", "s", "hi")
		if err != nil {
			t.Error(err)
		}
		res <- body
	}()
	call := fb.read()
	if call.Member != "Echo" || call.Body[0] != "hi" || call.Destination != "org.example" {
		t.Fatalf("call: %+v", call)
	}
	fb.reply(call, "s", "hi back")
	if body := <-res; body[0] != "hi back" {
		t.Fatalf("reply %v", body)
	}

	// An error reply.
	errc := make(chan error)
	go func() {
		_, err := c.Call(context.Background(), "org.example", "/org/example", "org.example.I", "Fail", "")
		errc <- err
	}()
	call = fb.read()
	fb.write(&Message{Type: TypeError, ReplySerial: call.Serial, ErrorName: "org.example.Error.Nope", Signature: "s", Body: []any{"no"}})
	if err := <-errc; ErrorName(err) != "org.example.Error.Nope" {
		t.Fatalf("error: %v", err)
	}

	// An exported object answers a call from the bus; an unknown one is an
	// error reply.
	c.Export("/org/example/Agent", "org.example.Agent", func(m *Message) (string, []any, error) {
		if m.Member == "Refuse" {
			return "", nil, &Error{Name: "org.example.Error.Refused", Message: "no"}
		}
		return "u", []any{uint32(len(m.Body[0].(string)))}, nil
	})
	fb.write(&Message{Type: TypeMethodCall, Sender: ":1.7", Path: "/org/example/Agent", Interface: "org.example.Agent", Member: "Len", Signature: "s", Body: []any{"four"}})
	r := fb.read()
	if r.Type != TypeMethodReturn || r.Body[0] != uint32(4) || r.Destination != ":1.7" {
		t.Fatalf("export reply: %+v", r)
	}
	fb.write(&Message{Type: TypeMethodCall, Sender: ":1.7", Path: "/org/example/Agent", Interface: "org.example.Agent", Member: "Refuse"})
	if r := fb.read(); r.Type != TypeError || r.ErrorName != "org.example.Error.Refused" {
		t.Fatalf("refusal: %+v", r)
	}
	fb.write(&Message{Type: TypeMethodCall, Sender: ":1.7", Path: "/nowhere", Interface: "org.example.Agent", Member: "Len"})
	if r := fb.read(); r.Type != TypeError || r.ErrorName != "org.freedesktop.DBus.Error.UnknownMethod" {
		t.Fatalf("unknown: %+v", r)
	}

	// Signals: a match on a well-known sender follows its unique name.
	subc := make(chan (<-chan *Message))
	go func() {
		ch, _, err := c.Subscribe(context.Background(), Match{Sender: "org.example", Interface: "org.example.I"})
		if err != nil {
			t.Error(err)
		}
		subc <- ch
	}()
	add := fb.read()
	if add.Member != "AddMatch" || !strings.Contains(add.Body[0].(string), "sender='org.example'") {
		t.Fatalf("AddMatch: %+v", add)
	}
	fb.reply(add, "")
	own := fb.read()
	if own.Member != "GetNameOwner" {
		t.Fatalf("GetNameOwner: %+v", own)
	}
	fb.reply(own, "s", ":1.9")
	ch := <-subc
	fb.write(&Message{Type: TypeSignal, Sender: ":1.10", Path: "/org/example", Interface: "org.example.I", Member: "Changed"})
	fb.write(&Message{Type: TypeSignal, Sender: ":1.9", Path: "/org/example", Interface: "org.example.I", Member: "Changed", Signature: "u", Body: []any{uint32(5)}})
	select {
	case s := <-ch:
		if s.Sender != ":1.9" || s.Body[0] != uint32(5) {
			t.Fatalf("signal from the wrong sender: %+v", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no signal")
	}

	// Closing the bus ends the calls waiting.
	go func() {
		_, err := c.Call(context.Background(), "org.example", "/org/example", "org.example.I", "Hang", "")
		errc <- err
	}()
	fb.read()
	fb.c.Close()
	if err := <-errc; err == nil {
		t.Fatal("a call survived the connection")
	}
}
