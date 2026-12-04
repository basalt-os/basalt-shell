package dbus

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// A subscription pinned to a well-known sender (the portal's Response,
// NetworkManager's signals) takes signals from that name's owner only: a
// Response another program of the session sends on the same path, with
// the same interface and member, is dropped, and the portal's own
// arrives.
func TestSpoofedSignalDropped(t *testing.T) {
	c, fb := newFakeBus(t)
	defer c.Close()
	const portal = "org.freedesktop.portal.Desktop"
	path := ObjectPath("/org/freedesktop/portal/desktop/request/1_42/basalt1")
	subc := make(chan (<-chan *Message))
	go func() {
		ch, _, err := c.Subscribe(context.Background(), Match{Sender: portal, Path: path, Interface: "org.freedesktop.portal.Request", Member: "Response"})
		if err != nil {
			t.Error(err)
		}
		subc <- ch
	}()
	add := fb.read()
	if add.Member != "AddMatch" || !strings.Contains(add.Body[0].(string), "sender='"+portal+"'") {
		t.Fatalf("AddMatch: %+v", add)
	}
	fb.reply(add, "")
	own := fb.read()
	fb.reply(own, "s", ":1.10")
	ch := <-subc
	response := func(sender, file string) *Message {
		return &Message{Type: TypeSignal, Sender: sender, Path: path, Interface: "org.freedesktop.portal.Request", Member: "Response",
			Signature: "ua{sv}", Body: []any{uint32(0), map[string]Variant{"uris": MakeVariant([]string{"file://" + file})}}}
	}
	fb.write(response(":1.66", "/home/p/attacker.ovpn"))
	fb.write(response(":1.10", "/home/p/office.ovpn"))
	select {
	case m := <-ch:
		if m.Sender != ":1.10" {
			t.Fatalf("a Response from %s was taken for the portal's", m.Sender)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the portal's Response did not arrive")
	}
	select {
	case m := <-ch:
		t.Fatalf("another Response arrived: %+v", m)
	case <-time.After(200 * time.Millisecond):
	}
}

// FuzzConnHandle routes any decodable message through a connection with an
// exported method: no input panics the routing (handle recovers, so a
// recovered panic is caught here in the log) or closes the connection.
func FuzzConnHandle(f *testing.F) {
	seeds := []*Message{
		{Type: TypeMethodCall, Serial: 1, Sender: ":1.5", Path: "/org/freedesktop/NetworkManager/SecretAgent", Interface: "org.freedesktop.NetworkManager.SecretAgent", Member: "GetSecrets",
			Signature: "a{sa{sv}}osasu", Body: []any{map[string]map[string]Variant{"vpn": {"data": MakeVariant(map[string]string{"a": "b"})}}, ObjectPath("/C/1"), "vpn", []string{}, uint32(1)}},
		{Type: TypeMethodCall, Serial: 2, Sender: ":1.5", Path: "/x", Interface: "org.freedesktop.DBus.Peer", Member: "Ping"},
		{Type: TypeMethodReturn, Serial: 3, ReplySerial: 1, Signature: "s", Body: []any{"x"}},
		{Type: TypeError, Serial: 4, ReplySerial: 2, ErrorName: "a.b", Signature: "s", Body: []any{"e"}},
		{Type: TypeSignal, Serial: 5, Sender: ":1.1", Path: "/a", Interface: "a.b", Member: "C", Signature: "sa{sv}", Body: []any{"x", map[string]Variant{"k": MakeVariant(uint32(1))}}},
	}
	for _, m := range seeds {
		b, err := m.marshal()
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	var logMu sync.Mutex
	var logged bytes.Buffer
	log.SetOutput(&lockedWriter{mu: &logMu, w: &logged})
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := readMessage(bytes.NewReader(data))
		var se *skipError
		if err != nil && !errors.As(err, &se) {
			return
		}
		c := &Conn{c: nopConn{}, calls: map[uint32]chan *Message{}, handlers: map[string]Handler{}, owners: map[string]string{}, done: make(chan struct{})}
		c.handlers["/org/freedesktop/NetworkManager/SecretAgent\x00org.freedesktop.NetworkManager.SecretAgent"] = func(m *Message) (string, []any, error) {
			return "s", []any{m.Member}, nil
		}
		c.calls[1] = make(chan *Message, 1)
		c.subs = append(c.subs, &subscription{match: Match{Sender: "org.freedesktop.portal.Desktop"}, ch: make(chan *Message, 4)})
		c.owners["org.freedesktop.portal.Desktop"] = ":1.10"
		if se != nil {
			c.skip(se)
		} else {
			c.handle(m)
		}
		time.Sleep(time.Millisecond)
		logMu.Lock()
		out := logged.String()
		logged.Reset()
		logMu.Unlock()
		if strings.Contains(out, "panicked") {
			t.Fatalf("routing panicked: %s", out)
		}
	})
}

type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// nopConn is a connection that takes every write (replies the routing
// sends) and never has anything to read.
type nopConn struct{ net.Conn }

func (nopConn) Write(p []byte) (int, error)      { return len(p), nil }
func (nopConn) Close() error                     { return nil }
func (nopConn) SetWriteDeadline(time.Time) error { return nil }
func (nopConn) SetReadDeadline(time.Time) error  { return nil }
func (nopConn) SetDeadline(time.Time) error      { return nil }
