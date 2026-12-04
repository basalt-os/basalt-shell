package dbus

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

// rawWriter writes a message by hand, in either byte order and with any
// signature (the encoder refuses what these tests need to send).
type rawWriter struct {
	b  []byte
	bo byteOrder
}

type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

func (w *rawWriter) pad(n int) {
	for len(w.b)%n != 0 {
		w.b = append(w.b, 0)
	}
}

func (w *rawWriter) u32(v uint32) { w.pad(4); w.b = w.bo.AppendUint32(w.b, v) }

func (w *rawWriter) str(s string) { w.u32(uint32(len(s))); w.b = append(append(w.b, s...), 0) }

func (w *rawWriter) sig(s string) { w.b = append(append(append(w.b, byte(len(s))), s...), 0) }

// rawMessage is a signal (or another type) with the given header fields,
// body signature and body bytes (encoded from offset 0 of the body, which
// starts 8-aligned).
func rawMessage(bo byteOrder, typ byte, serial, replySerial uint32, sender, path, iface, member, sig string, body []byte) []byte {
	order := byte('l')
	if bo == binary.BigEndian {
		order = 'B'
	}
	h := &rawWriter{bo: bo}
	h.b = append(h.b, order, typ, 0, 1)
	h.b = bo.AppendUint32(h.b, uint32(len(body)))
	h.b = bo.AppendUint32(h.b, serial)
	h.b = bo.AppendUint32(h.b, 0) // the fields' length, set below
	start := len(h.b)
	field := func(code byte, vsig string, write func()) {
		h.pad(8)
		h.b = append(h.b, code)
		h.sig(vsig)
		write()
	}
	if path != "" {
		field(fieldPath, "o", func() { h.str(path) })
	}
	if iface != "" {
		field(fieldInterface, "s", func() { h.str(iface) })
	}
	if member != "" {
		field(fieldMember, "s", func() { h.str(member) })
	}
	if replySerial != 0 {
		field(fieldReplySerial, "u", func() { h.u32(replySerial) })
	}
	if sender != "" {
		field(fieldSender, "s", func() { h.str(sender) })
	}
	if sig != "" {
		field(fieldSignature, "g", func() { h.sig(sig) })
	}
	bo.PutUint32(h.b[12:16], uint32(len(h.b)-start))
	h.pad(8)
	return append(h.b, body...)
}

// nestedVariants is a body of signature "v": n variants inside each other
// around a byte.
func nestedVariants(n int) []byte {
	var b []byte
	for i := 0; i < n; i++ {
		b = append(b, 1, 'v', 0)
	}
	return append(b, 1, 'y', 0, 7)
}

// bigByteArray is a body of signature "ay" of n bytes.
func bigByteArray(n int) []byte {
	w := &rawWriter{bo: binary.LittleEndian}
	w.u32(uint32(n))
	return append(w.b, make([]byte, n)...)
}

// variantBody is a body of signature "v" holding a value of signature
// vsig with the given bytes.
func variantBody(vsig string, value []byte) []byte {
	w := &rawWriter{bo: binary.LittleEndian}
	w.sig(vsig)
	w.pad(4)
	return append(w.b, value...)
}

// The probes that dbus-broker delivers to any unique name on the system
// bus (another local user may send them) and that used to close the
// connection, then the parser's latent bugs (unhashable dictionary keys,
// empty structures, which the broker refuses today): each one is skipped,
// the connection stays up, and the next signal still arrives.
func TestHostileSignalsKeepConnection(t *testing.T) {
	c, fb := newFakeBus(t)
	defer c.Close()
	subc := make(chan (<-chan *Message))
	go func() {
		ch, _, err := c.Subscribe(context.Background(), Match{Sender: BusName, Member: "NameOwnerChanged"})
		if err != nil {
			t.Error(err)
		}
		subc <- ch
	}()
	add := fb.read()
	fb.reply(add, "")
	own := fb.read()
	if own.Member != "GetNameOwner" {
		t.Fatalf("GetNameOwner: %+v", own)
	}
	fb.reply(own, "s", BusName)
	ch := <-subc

	be := binary.BigEndian
	beBody := (&rawWriter{bo: be})
	beBody.str("hello from a big endian peer")
	probes := []struct {
		name string
		msg  []byte
		// delivered: the message is valid and is decoded now.
		delivered bool
	}{
		{"string, big endian", rawMessage(be, TypeSignal, 1, 0, ":1.666", "/x", "x.y", "Z", "s", beBody.b), true},
		{"variant nested 40 deep", rawMessage(le, TypeSignal, 2, 0, ":1.666", "/x", "x.y", "Z", "v", nestedVariants(40)), true},
		{"ay of 17 MiB", rawMessage(le, TypeSignal, 3, 0, ":1.666", "/x", "x.y", "Z", "ay", bigByteArray(17<<20)), true},
		{"variant nested 200 deep", rawMessage(le, TypeSignal, 4, 0, ":1.666", "/x", "x.y", "Z", "v", nestedVariants(200)), false},
		{"message of 40 MiB", rawMessage(le, TypeSignal, 5, 0, ":1.666", "/x", "x.y", "Z", "ay", bigByteArray(40<<20)), false},
		{"variant a{ayy}", rawMessage(le, TypeSignal, 6, 0, ":1.666", "/x", "x.y", "Z", "v", variantBody("a{ayy}", []byte{8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2})), false},
		{"variant a()", rawMessage(le, TypeSignal, 7, 0, ":1.666", "/x", "x.y", "Z", "v", variantBody("a()", []byte{0, 0, 0, 0})), false},
		{"body signature a()", rawMessage(le, TypeSignal, 8, 0, ":1.666", "/x", "x.y", "Z", "a()", []byte{0, 0, 0, 0, 0, 0, 0, 0}), false},
		{"string without its NUL", rawMessage(le, TypeSignal, 9, 0, ":1.666", "/x", "x.y", "Z", "s", []byte{3, 0, 0, 0, 'a', 'b', 'c', 'd'}), false},
	}
	for _, p := range probes {
		// Decoding alone: delivered or skipped, never a framing error.
		m, err := readMessage(bytes.NewReader(p.msg))
		var se *skipError
		switch {
		case p.delivered && err != nil:
			t.Errorf("%s: %v", p.name, err)
		case !p.delivered && !errors.As(err, &se):
			t.Errorf("%s: want a skip, got %v %v", p.name, m, err)
		}
		if _, err := fb.c.Write(p.msg); err != nil {
			t.Fatalf("%s: the connection is gone: %v", p.name, err)
		}
	}
	// The bus's own signal still arrives, after all of them.
	fb.write(&Message{Type: TypeSignal, Sender: BusName, Path: BusPath, Interface: BusName, Member: "NameOwnerChanged",
		Signature: "sss", Body: []any{"org.freedesktop.NetworkManager", "", ":1.8"}})
	select {
	case m := <-ch:
		if m.Member != "NameOwnerChanged" || m.Body[2] != ":1.8" {
			t.Fatalf("signal: %+v", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the connection no longer delivers signals")
	}
	select {
	case <-c.done:
		t.Fatalf("the connection closed: %v", c.err)
	default:
	}
	if c.skips.Load() != 6 {
		t.Errorf("%d messages skipped, want 6", c.skips.Load())
	}
}

// A reply the client cannot decode ends the call with an error at once,
// and a method call it cannot decode gets an error reply.
func TestUndecodableReplyAndCall(t *testing.T) {
	c, fb := newFakeBus(t)
	defer c.Close()
	errc := make(chan error, 1)
	go func() {
		_, err := c.Call(context.Background(), "org.example", "/org/example", "org.example.I", "Get", "")
		errc <- err
	}()
	call := fb.read()
	fb.c.Write(rawMessage(le, TypeMethodReturn, 50, call.Serial, "org.example", "", "", "", "v", nestedVariants(200)))
	select {
	case err := <-errc:
		if ErrorName(err) != "org.freedesktop.DBus.Error.InvalidArgs" {
			t.Fatalf("call: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call still waits")
	}
	c.Export("/org/example/Agent", "org.example.Agent", func(m *Message) (string, []any, error) {
		t.Error("the handler ran on a message that was not decoded")
		return "", nil, nil
	})
	fb.c.Write(rawMessage(le, TypeMethodCall, 51, 0, ":1.7", "/org/example/Agent", "org.example.Agent", "Len", "v", variantBody("a{ayy}", []byte{0, 0, 0, 0})))
	r := fb.read()
	if r.Type != TypeError || r.ReplySerial != 51 || r.ErrorName != "org.freedesktop.DBus.Error.InvalidArgs" {
		t.Fatalf("reply: %+v", r)
	}
}

// A handler that panics answers with an error; the connection goes on.
func TestHandlerPanic(t *testing.T) {
	c, fb := newFakeBus(t)
	defer c.Close()
	c.Export("/p", "org.example.P", func(m *Message) (string, []any, error) {
		var s []any
		_ = s[3]
		return "", nil, nil
	})
	fb.write(&Message{Type: TypeMethodCall, Sender: ":1.7", Path: "/p", Interface: "org.example.P", Member: "Boom"})
	if r := fb.read(); r.Type != TypeError || r.ErrorName != "org.freedesktop.DBus.Error.Failed" {
		t.Fatalf("reply: %+v", r)
	}
	fb.write(&Message{Type: TypeMethodCall, Sender: ":1.7", Path: "/org/freedesktop/DBus", Interface: "org.freedesktop.DBus.Peer", Member: "Ping"})
	if r := fb.read(); r.Type != TypeMethodReturn {
		t.Fatalf("ping after a panic: %+v", r)
	}
}

// What the stream cannot survive still closes the connection: a header
// that is not D-Bus, a length beyond the specification.
func TestFramingErrorsClose(t *testing.T) {
	bad := rawMessage(le, TypeSignal, 1, 0, ":1.6", "/x", "x.y", "Z", "", nil)
	bad[0] = 'X'
	huge := rawMessage(le, TypeSignal, 1, 0, ":1.6", "/x", "x.y", "Z", "", nil)
	le.PutUint32(huge[4:8], 200<<20)
	for name, b := range map[string][]byte{"byte order": bad, "length": huge} {
		_, err := readMessage(bytes.NewReader(b))
		var se *skipError
		if err == nil || errors.As(err, &se) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The signature parser follows the specification.
func TestSignatures(t *testing.T) {
	good := []string{"y", "a{sv}", "a{oa{sa{sv}}}", "(i)", "a(yv)", "aay", "a{yv}", "(a{sv}as)", "v",
		strings.Repeat("a", 32) + "y", strings.Repeat("(", 32) + "y" + strings.Repeat(")", 32)}
	bad := []string{"", "a", "()", "a()", "{sv}", "a{ayy}", "a{vy}", "a{(i)y}", "a{s}", "a{svv}", "(s", "s)", "a{sv",
		strings.Repeat("a", 33) + "y", strings.Repeat("(", 33) + "y" + strings.Repeat(")", 33), "z", "(a{sv)}"}
	for _, s := range good {
		if !validSig(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range bad {
		if s != "" && validSig(s) {
			t.Errorf("%q accepted", s)
		}
		if _, _, err := nextType(s); err == nil && s != "" && validSig(s) {
			t.Errorf("%q split", s)
		}
	}
}

// The decoder itself refuses unhashable keys and elements of no size,
// even when handed a signature the parser would refuse.
func TestDecoderGuards(t *testing.T) {
	d := &decoder{buf: []byte{8, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 1, 2, 9, 0}}
	if _, err := d.decode("a{ayy}", 0); err == nil {
		t.Fatal("a dictionary with a byte array key decoded")
	}
	d = &decoder{buf: []byte{16, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}
	done := make(chan error, 1)
	go func() { _, err := d.decode("a()", 0); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("an array of empty structures decoded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("an array of empty structures loops")
	}
}

// Big endian values decode to the same Go values.
func TestBigEndianValues(t *testing.T) {
	w := &rawWriter{bo: binary.BigEndian}
	w.u32(7)     // u
	w.str("abc") // s
	w.pad(8)     // x
	w.b = binary.BigEndian.AppendUint64(w.b, uint64(1)<<40)
	msg := rawMessage(binary.BigEndian, TypeSignal, 3, 0, ":1.2", "/x", "x.y", "Z", "usx", w.b)
	m, err := readMessage(bytes.NewReader(msg))
	if err != nil {
		t.Fatal(err)
	}
	if m.Serial != 3 || m.Member != "Z" || m.Body[0] != uint32(7) || m.Body[1] != "abc" || m.Body[2] != int64(1)<<40 {
		t.Fatalf("big endian: %+v", m)
	}
}

// FuzzReadMessage: no input panics or hangs the reader, and whatever it
// decodes can be encoded again.
func FuzzReadMessage(f *testing.F) {
	seeds := []*Message{
		{Type: TypeSignal, Serial: 1, Sender: ":1.1", Path: "/a", Interface: "a.b", Member: "C", Signature: "sa{sv}", Body: []any{"x", map[string]Variant{"k": MakeVariant(uint32(1))}}},
		{Type: TypeMethodCall, Serial: 2, Path: "/a", Interface: "a.b", Member: "C", Signature: "a{sa{sv}}osasu",
			Body: []any{map[string]map[string]Variant{"vpn": {"data": MakeVariant(map[string]string{"a": "b"})}}, ObjectPath("/c/1"), "vpn", []string{"x"}, uint32(1)}},
		{Type: TypeMethodReturn, Serial: 3, ReplySerial: 2, Signature: "(iv)ad", Body: []any{[]any{int32(1), MakeVariant("s")}, []any{1.5}}},
	}
	for _, m := range seeds {
		b, err := m.marshal()
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add(rawMessage(binary.BigEndian, TypeSignal, 1, 0, ":1.6", "/x", "x.y", "Z", "v", nestedVariants(3)))
	f.Add(rawMessage(le, TypeSignal, 1, 0, ":1.6", "/x", "x.y", "Z", "v", variantBody("a{ayy}", []byte{0, 0, 0, 0})))
	f.Fuzz(func(t *testing.T, data []byte) {
		r := bytes.NewReader(data)
		for i := 0; i < 4; i++ {
			m, err := readMessage(r)
			var se *skipError
			if err != nil && !errors.As(err, &se) {
				return
			}
			if m != nil && m.Signature != "" {
				if _, err := m.marshal(); err != nil && !strings.Contains(err.Error(), "dbus:") {
					t.Fatalf("re-encode: %v", err)
				}
			}
		}
	})
}

// FuzzDecode drives the decoder with any valid signature over any bytes.
func FuzzDecode(f *testing.F) {
	f.Add("a{sv}", []byte{0, 0, 0, 0})
	f.Add("(ya{oa{sv}}v)", []byte{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add("aav", []byte{8, 0, 0, 0, 4, 0, 0, 0, 1, 'y', 0, 5})
	f.Fuzz(func(t *testing.T, sig string, data []byte) {
		if !validSig(sig) {
			return
		}
		types, err := splitTypes(sig)
		if err != nil {
			t.Fatalf("validSig accepted %q, splitTypes refused it: %v", sig, err)
		}
		for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
			d := &decoder{buf: data, bo: bo}
			for _, ty := range types {
				if _, err := d.decode(ty, 0); err != nil {
					break
				}
			}
		}
	})
}
