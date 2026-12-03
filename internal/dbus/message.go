package dbus

import (
	"errors"
	"fmt"
	"io"
)

// Message types.
const (
	TypeMethodCall   = 1
	TypeMethodReturn = 2
	TypeError        = 3
	TypeSignal       = 4
)

// Message flags.
const (
	FlagNoReplyExpected          = 0x1
	FlagNoAutoStart              = 0x2
	FlagAllowInteractiveAuthoriz = 0x4
)

// Header field codes.
const (
	fieldPath        = 1
	fieldInterface   = 2
	fieldMember      = 3
	fieldErrorName   = 4
	fieldReplySerial = 5
	fieldDestination = 6
	fieldSender      = 7
	fieldSignature   = 8
	fieldUnixFDs     = 9
)

// maxMessage is the largest message read (the specification allows 128
// MiB; the daemon's peers send a few kilobytes).
const maxMessage = 32 << 20

// Message is one D-Bus message.
type Message struct {
	Type        byte
	Flags       byte
	Serial      uint32
	Path        ObjectPath
	Interface   string
	Member      string
	ErrorName   string
	ReplySerial uint32
	Destination string
	Sender      string
	Signature   string
	Body        []any
}

// marshal encodes the message with the given serial.
func (m *Message) marshal() ([]byte, error) {
	if m.Signature != "" && !validSig(m.Signature) {
		return nil, fmt.Errorf("dbus: bad body signature %q", m.Signature)
	}
	types, err := splitTypes(m.Signature)
	if err != nil {
		return nil, err
	}
	if len(types) != len(m.Body) {
		return nil, fmt.Errorf("dbus: signature %q wants %d values, got %d", m.Signature, len(types), len(m.Body))
	}
	// The body first, aligned as if it started at offset 0 (it starts on
	// an 8-byte boundary in the message, so alignments agree).
	body := &encoder{}
	for i, t := range types {
		if err := body.encode(t, m.Body[i], 0); err != nil {
			return nil, err
		}
	}
	var fields []any
	add := func(code byte, sig string, v any) {
		fields = append(fields, []any{code, Variant{Sig: Signature(sig), Value: v}})
	}
	if m.Path != "" {
		add(fieldPath, "o", m.Path)
	}
	if m.Interface != "" {
		add(fieldInterface, "s", m.Interface)
	}
	if m.Member != "" {
		add(fieldMember, "s", m.Member)
	}
	if m.ErrorName != "" {
		add(fieldErrorName, "s", m.ErrorName)
	}
	if m.ReplySerial != 0 {
		add(fieldReplySerial, "u", m.ReplySerial)
	}
	if m.Destination != "" {
		add(fieldDestination, "s", m.Destination)
	}
	if m.Sender != "" {
		// Set by the bus; only the tests' fake bus writes it.
		add(fieldSender, "s", m.Sender)
	}
	if m.Signature != "" {
		add(fieldSignature, "g", Signature(m.Signature))
	}
	h := &encoder{}
	h.buf = append(h.buf, 'l', m.Type, m.Flags, 1)
	h.buf = le.AppendUint32(h.buf, uint32(len(body.buf)))
	h.buf = le.AppendUint32(h.buf, m.Serial)
	if err := h.encode("a(yv)", fields, 0); err != nil {
		return nil, err
	}
	h.pad(8)
	return append(h.buf, body.buf...), nil
}

// readMessage reads one message.
func readMessage(r io.Reader) (*Message, error) {
	fixed := make([]byte, 16)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return nil, err
	}
	if fixed[0] != 'l' && fixed[0] != 'B' {
		return nil, errors.New("dbus: bad byte order")
	}
	if fixed[3] != 1 {
		return nil, errors.New("dbus: unknown protocol version")
	}
	big := fixed[0] == 'B'
	u32 := func(b []byte) uint32 {
		if big {
			return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		}
		return le.Uint32(b)
	}
	bodyLen := u32(fixed[4:8])
	fieldsLen := u32(fixed[12:16])
	if bodyLen > maxMessage || fieldsLen > maxMessage {
		return nil, errors.New("dbus: message too large")
	}
	hdr := 16 + int(fieldsLen)
	padded := (hdr + 7) &^ 7
	total := padded + int(bodyLen)
	if total > maxMessage {
		return nil, errors.New("dbus: message too large")
	}
	buf := make([]byte, total)
	copy(buf, fixed)
	if _, err := io.ReadFull(r, buf[16:]); err != nil {
		return nil, err
	}
	if big {
		// Every peer the daemon talks to (dbus-broker, dbus-daemon, the
		// services behind them) writes little endian on x86 and ARM.
		return nil, errors.New("dbus: big endian messages are not supported")
	}
	m := &Message{Type: buf[1], Flags: buf[2], Serial: le.Uint32(buf[8:12])}
	d := &decoder{buf: buf[:hdr], pos: 12}
	fv, err := d.decode("a(yv)", 0)
	if err != nil {
		return nil, err
	}
	for _, f := range fv.([]any) {
		st := f.([]any)
		code := st[0].(byte)
		v := st[1].(Variant).Value
		switch code {
		case fieldPath:
			m.Path, _ = v.(ObjectPath)
		case fieldInterface:
			m.Interface, _ = v.(string)
		case fieldMember:
			m.Member, _ = v.(string)
		case fieldErrorName:
			m.ErrorName, _ = v.(string)
		case fieldReplySerial:
			m.ReplySerial, _ = v.(uint32)
		case fieldDestination:
			m.Destination, _ = v.(string)
		case fieldSender:
			m.Sender, _ = v.(string)
		case fieldSignature:
			s, _ := v.(Signature)
			m.Signature = string(s)
		case fieldUnixFDs:
			if n, _ := v.(uint32); n > 0 {
				return nil, errors.New("dbus: file descriptors are not supported")
			}
		}
	}
	types, err := splitTypes(m.Signature)
	if err != nil {
		return nil, err
	}
	bd := &decoder{buf: buf[padded:]}
	for _, t := range types {
		v, err := bd.decode(t, 0)
		if err != nil {
			return nil, err
		}
		m.Body = append(m.Body, v)
	}
	return m, nil
}
