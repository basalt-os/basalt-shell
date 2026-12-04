package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"unicode/utf8"
)

// Limits of what is decoded. maxArrayBytes is the specification's;
// maxDepth bounds the nesting of values (arrays, structures and variants
// together; the specification allows 64 for arrays and structures, and
// variants may add to it); maxValues bounds how many values one message
// decodes into, so that a message within the size limit cannot make the
// daemon allocate many times its size. A message beyond these is skipped
// (readMessage), never a reason to drop the connection.
const (
	maxArrayBytes = 64 << 20
	maxDepth      = 64
	maxValues     = 1 << 20
)

var le = binary.LittleEndian

// encoder writes values in little endian; offsets count from the start
// of the message, which is how D-Bus aligns.
type encoder struct {
	buf  []byte
	base int // offset of buf[0] in the message
}

func (e *encoder) pad(n int) {
	for (e.base+len(e.buf))%n != 0 {
		e.buf = append(e.buf, 0)
	}
}

func (e *encoder) u32(v uint32) {
	e.pad(4)
	e.buf = le.AppendUint32(e.buf, v)
}

func (e *encoder) str(s string) {
	e.u32(uint32(len(s)))
	e.buf = append(e.buf, s...)
	e.buf = append(e.buf, 0)
}

func intValue(v any) (int64, uint64, bool) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), uint64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return int64(rv.Uint()), rv.Uint(), true
	}
	return 0, 0, false
}

// encode appends one value of the complete type sig.
func (e *encoder) encode(sig string, v any, depth int) error {
	if depth > maxDepth {
		return errors.New("dbus: value nested too deeply")
	}
	switch sig[0] {
	case 'y':
		_, u, ok := intValue(v)
		if !ok {
			return fmt.Errorf("dbus: %T is not a byte", v)
		}
		e.buf = append(e.buf, byte(u))
	case 'b':
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("dbus: %T is not a boolean", v)
		}
		var x uint32
		if b {
			x = 1
		}
		e.u32(x)
	case 'n', 'q':
		_, u, ok := intValue(v)
		if !ok {
			return fmt.Errorf("dbus: %T is not an integer", v)
		}
		e.pad(2)
		e.buf = le.AppendUint16(e.buf, uint16(u))
	case 'i', 'u', 'h':
		_, u, ok := intValue(v)
		if !ok {
			return fmt.Errorf("dbus: %T is not an integer", v)
		}
		e.u32(uint32(u))
	case 'x', 't':
		_, u, ok := intValue(v)
		if !ok {
			return fmt.Errorf("dbus: %T is not an integer", v)
		}
		e.pad(8)
		e.buf = le.AppendUint64(e.buf, u)
	case 'd':
		f, ok := v.(float64)
		if !ok {
			return fmt.Errorf("dbus: %T is not a double", v)
		}
		e.pad(8)
		e.buf = le.AppendUint64(e.buf, math.Float64bits(f))
	case 's', 'o':
		s, ok := stringOf(v)
		if !ok {
			return fmt.Errorf("dbus: %T is not a string", v)
		}
		if !utf8.ValidString(s) {
			return errors.New("dbus: a string that is not UTF-8")
		}
		if sig[0] == 'o' && !validPath(s) {
			return fmt.Errorf("dbus: %q is not an object path", s)
		}
		e.str(s)
	case 'g':
		s, ok := stringOf(v)
		if !ok || !validSig(s) {
			return fmt.Errorf("dbus: %v is not a signature", v)
		}
		e.buf = append(e.buf, byte(len(s)))
		e.buf = append(e.buf, s...)
		e.buf = append(e.buf, 0)
	case 'v':
		vv, ok := v.(Variant)
		if !ok {
			// A plain value: its signature from its Go type.
			s, ok := guessSig(v)
			if !ok {
				return fmt.Errorf("dbus: no signature for %T in a variant", v)
			}
			vv = Variant{Sig: Signature(s), Value: v}
		}
		s := string(vv.Sig)
		t, rest, err := nextType(s)
		if err != nil || rest != "" || t == "" {
			return fmt.Errorf("dbus: bad variant signature %q", s)
		}
		e.buf = append(e.buf, byte(len(s)))
		e.buf = append(e.buf, s...)
		e.buf = append(e.buf, 0)
		return e.encode(s, vv.Value, depth+1)
	case 'a':
		return e.encodeArray(sig[1:], v, depth)
	case '(':
		fields, ok := v.([]any)
		if !ok {
			return fmt.Errorf("dbus: %T is not a structure ([]any)", v)
		}
		types, err := splitTypes(sig[1 : len(sig)-1])
		if err != nil {
			return err
		}
		if len(types) != len(fields) {
			return fmt.Errorf("dbus: structure %s wants %d fields, got %d", sig, len(types), len(fields))
		}
		e.pad(8)
		for i, t := range types {
			if err := e.encode(t, fields[i], depth+1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("dbus: cannot encode type %q", sig)
	}
	return nil
}

func stringOf(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case ObjectPath:
		return string(x), true
	case Signature:
		return string(x), true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.String {
		return rv.String(), true
	}
	return "", false
}

func (e *encoder) encodeArray(elem string, v any, depth int) error {
	e.u32(0)
	lenAt := len(e.buf) - 4
	e.pad(align(elem[0]))
	start := len(e.buf)
	switch {
	case elem == "y":
		b, ok := v.([]byte)
		if !ok {
			rv := reflect.ValueOf(v)
			if rv.Kind() != reflect.Slice {
				return fmt.Errorf("dbus: %T is not a byte array", v)
			}
			for i := 0; i < rv.Len(); i++ {
				_, u, ok := intValue(rv.Index(i).Interface())
				if !ok {
					return errors.New("dbus: not a byte array")
				}
				e.buf = append(e.buf, byte(u))
			}
		} else {
			e.buf = append(e.buf, b...)
		}
	case elem[0] == '{':
		kt, rest, err := nextType(elem[1 : len(elem)-1])
		if err != nil {
			return err
		}
		vt, rest2, err := nextType(rest)
		if err != nil || rest2 != "" {
			return fmt.Errorf("dbus: bad dictionary %q", elem)
		}
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Map {
			return fmt.Errorf("dbus: %T is not a map", v)
		}
		keys := rv.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i].Interface()) < fmt.Sprint(keys[j].Interface()) })
		for _, k := range keys {
			e.pad(8)
			if err := e.encode(kt, k.Interface(), depth+1); err != nil {
				return err
			}
			if err := e.encode(vt, rv.MapIndex(k).Interface(), depth+1); err != nil {
				return err
			}
		}
	default:
		rv := reflect.ValueOf(v)
		if v != nil && rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			return fmt.Errorf("dbus: %T is not an array", v)
		}
		if v != nil {
			for i := 0; i < rv.Len(); i++ {
				if err := e.encode(elem, rv.Index(i).Interface(), depth+1); err != nil {
					return err
				}
			}
		}
	}
	n := len(e.buf) - start
	if n > maxArrayBytes {
		return errors.New("dbus: array too large")
	}
	le.PutUint32(e.buf[lenAt:], uint32(n))
	return nil
}

// validPath checks an object path.
func validPath(p string) bool {
	if p == "/" {
		return true
	}
	if len(p) < 2 || p[0] != '/' || p[len(p)-1] == '/' {
		return false
	}
	prev := byte('/')
	for i := 1; i < len(p); i++ {
		c := p[i]
		if c == '/' {
			if prev == '/' {
				return false
			}
		} else if !(c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
		prev = c
	}
	return true
}

// decoder reads values; offsets count from the start of the message.
type decoder struct {
	buf  []byte
	pos  int
	base int
	// bo is the message's byte order (little endian when nil).
	bo binary.ByteOrder
	// values counts the values decoded, against maxValues.
	values int
}

func (d *decoder) order() binary.ByteOrder {
	if d.bo == nil {
		return le
	}
	return d.bo
}

var errShort = errors.New("dbus: message too short")

func (d *decoder) align(n int) error {
	for (d.base+d.pos)%n != 0 {
		if d.pos >= len(d.buf) {
			return errShort
		}
		d.pos++
	}
	return nil
}

func (d *decoder) take(n int) ([]byte, error) {
	if n < 0 || d.pos+n > len(d.buf) {
		return nil, errShort
	}
	b := d.buf[d.pos : d.pos+n]
	d.pos += n
	return b, nil
}

func (d *decoder) u32() (uint32, error) {
	if err := d.align(4); err != nil {
		return 0, err
	}
	b, err := d.take(4)
	if err != nil {
		return 0, err
	}
	return d.order().Uint32(b), nil
}

func (d *decoder) str() (string, error) {
	n, err := d.u32()
	if err != nil {
		return "", err
	}
	if n > maxArrayBytes {
		return "", errors.New("dbus: string too long")
	}
	b, err := d.take(int(n) + 1)
	if err != nil {
		return "", err
	}
	if b[n] != 0 {
		return "", errors.New("dbus: string not terminated")
	}
	return string(b[:n]), nil
}

// decode reads one value of the complete type sig.
func (d *decoder) decode(sig string, depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("dbus: value nested too deeply")
	}
	if d.values++; d.values > maxValues {
		return nil, errors.New("dbus: too many values in one message")
	}
	switch sig[0] {
	case 'y':
		b, err := d.take(1)
		if err != nil {
			return nil, err
		}
		return b[0], nil
	case 'b':
		v, err := d.u32()
		if err != nil {
			return nil, err
		}
		return v != 0, nil
	case 'n', 'q':
		if err := d.align(2); err != nil {
			return nil, err
		}
		b, err := d.take(2)
		if err != nil {
			return nil, err
		}
		if sig[0] == 'n' {
			return int16(d.order().Uint16(b)), nil
		}
		return d.order().Uint16(b), nil
	case 'i':
		v, err := d.u32()
		return int32(v), err
	case 'u', 'h':
		return d.u32()
	case 'x', 't', 'd':
		if err := d.align(8); err != nil {
			return nil, err
		}
		b, err := d.take(8)
		if err != nil {
			return nil, err
		}
		u := d.order().Uint64(b)
		switch sig[0] {
		case 'x':
			return int64(u), nil
		case 't':
			return u, nil
		}
		return math.Float64frombits(u), nil
	case 's':
		return d.str()
	case 'o':
		s, err := d.str()
		return ObjectPath(s), err
	case 'g':
		s, err := d.sig()
		return Signature(s), err
	case 'v':
		s, err := d.sig()
		if err != nil {
			return nil, err
		}
		t, rest, err := nextType(s)
		if err != nil || rest != "" {
			return nil, fmt.Errorf("dbus: bad variant signature %q", s)
		}
		v, err := d.decode(t, depth+1)
		if err != nil {
			return nil, err
		}
		return Variant{Sig: Signature(s), Value: v}, nil
	case 'a':
		return d.decodeArray(sig[1:], depth)
	case '(':
		types, err := splitTypes(sig[1 : len(sig)-1])
		if err != nil {
			return nil, err
		}
		if err := d.align(8); err != nil {
			return nil, err
		}
		out := make([]any, 0, len(types))
		for _, t := range types {
			v, err := d.decode(t, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("dbus: cannot decode type %q", sig)
}

func (d *decoder) sig() (string, error) {
	b, err := d.take(1)
	if err != nil {
		return "", err
	}
	n := int(b[0])
	s, err := d.take(n + 1)
	if err != nil {
		return "", err
	}
	if s[n] != 0 {
		return "", errors.New("dbus: signature not terminated")
	}
	str := string(s[:n])
	if str != "" && !validSig(str) {
		return "", fmt.Errorf("dbus: bad signature %q", str)
	}
	return str, nil
}

func (d *decoder) decodeArray(elem string, depth int) (any, error) {
	n, err := d.u32()
	if err != nil {
		return nil, err
	}
	if n > maxArrayBytes {
		return nil, errors.New("dbus: array too large")
	}
	if err := d.align(align(elem[0])); err != nil {
		return nil, err
	}
	end := d.pos + int(n)
	if end > len(d.buf) {
		return nil, errShort
	}
	switch {
	case elem == "y":
		b, _ := d.take(int(n))
		return append([]byte(nil), b...), nil
	case elem[0] == '{':
		kt, rest, err := nextType(elem[1 : len(elem)-1])
		if err != nil {
			return nil, err
		}
		vt, _, err := nextType(rest)
		if err != nil {
			return nil, err
		}
		stringKeys := kt == "s" || kt == "o"
		sm := map[string]any{}
		am := map[any]any{}
		for d.pos < end {
			if err := d.align(8); err != nil {
				return nil, err
			}
			if !isBasic(kt[0]) {
				// nextType refuses such signatures; never hash a value
				// that may be a slice or a map.
				return nil, fmt.Errorf("dbus: dictionary key type %q", kt)
			}
			k, err := d.decode(kt, depth+1)
			if err != nil {
				return nil, err
			}
			v, err := d.decode(vt, depth+1)
			if err != nil {
				return nil, err
			}
			if stringKeys {
				s, _ := stringOf(k)
				sm[s] = v
			} else {
				am[k] = v
			}
		}
		if d.pos != end {
			return nil, errors.New("dbus: dictionary overruns its length")
		}
		if stringKeys {
			return sm, nil
		}
		return am, nil
	default:
		out := []any{}
		for d.pos < end {
			before := d.pos
			v, err := d.decode(elem, depth+1)
			if err != nil {
				return nil, err
			}
			if d.pos == before {
				// An element that takes no bytes would repeat forever.
				return nil, errors.New("dbus: array element of no size")
			}
			out = append(out, v)
		}
		if d.pos != end {
			return nil, errors.New("dbus: array overruns its length")
		}
		return out, nil
	}
}
