// Package dbus is a small D-Bus client: the wire format (written little
// endian, read in either byte order), the EXTERNAL authentication on a
// Unix socket, method calls, signals and objects the program exports. It is what the daemon needs to talk
// to NetworkManager on the system bus, to answer NetworkManager as a
// secret agent, and to reach the Secret Service and the file chooser
// portal on the session bus, without a third-party module.
//
// Robustness. On the system bus any local user may send a signal to the
// daemon's connection, so a message is never a reason to drop it: a
// message the client refuses (too large, nested too deeply, a signature
// outside the specification, malformed) is read whole and skipped; a call
// waiting for it gets an error, a method call gets an error reply. Only a
// stream that is no longer D-Bus (a bad header, a length beyond the
// specification, a read error) closes the connection.
//
// Values. Decoding gives plain Go values: byte (y), bool (b), int16 (n),
// uint16 (q), int32 (i), uint32 (u, h), int64 (x), uint64 (t), float64
// (d), string (s), ObjectPath (o), Signature (g), Variant (v), []byte
// (ay), map[string]any for a dictionary whose keys are strings or object
// paths, map[any]any for other dictionaries, []any for other arrays and
// for structures. Encoding is driven by the signature and accepts those
// values and the usual Go equivalents (any integer kind, typed slices and
// maps).
package dbus

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ObjectPath is a D-Bus object path (o).
type ObjectPath string

// Signature is a D-Bus type signature (g).
type Signature string

// Variant is a value with its own signature (v).
type Variant struct {
	Sig   Signature
	Value any
}

// MakeVariant wraps a value, guessing its signature from its Go type
// (basic types, []byte, []string, []ObjectPath, map[string]string,
// map[string]Variant, map[string]map[string]Variant). It panics on a type
// it cannot name: callers pass literal shapes.
func MakeVariant(v any) Variant {
	sig, ok := guessSig(v)
	if !ok {
		panic(fmt.Sprintf("dbus: no signature for %T", v))
	}
	return Variant{Sig: Signature(sig), Value: v}
}

func guessSig(v any) (string, bool) {
	switch x := v.(type) {
	case byte:
		return "y", true
	case bool:
		return "b", true
	case int16:
		return "n", true
	case uint16:
		return "q", true
	case int32:
		return "i", true
	case int:
		return "i", true
	case uint32:
		return "u", true
	case int64:
		return "x", true
	case uint64:
		return "t", true
	case float64:
		return "d", true
	case string:
		return "s", true
	case ObjectPath:
		return "o", true
	case Signature:
		return "g", true
	case Variant:
		return "v", true
	case []byte:
		return "ay", true
	case []string:
		return "as", true
	case []ObjectPath:
		return "ao", true
	case map[string]string:
		return "a{ss}", true
	case map[string]Variant:
		return "a{sv}", true
	case map[string]map[string]Variant:
		return "a{sa{sv}}", true
	case []map[string]Variant:
		return "aa{sv}", true
	case []uint32:
		return "au", true
	case [][]byte:
		return "aay", true
	case []any:
		// A structure of guessable members.
		var b strings.Builder
		b.WriteByte('(')
		for _, e := range x {
			s, ok := guessSig(e)
			if !ok {
				return "", false
			}
			b.WriteString(s)
		}
		b.WriteByte(')')
		return b.String(), len(x) > 0
	}
	return "", false
}

// Error is an error reply (or one to send).
type Error struct {
	Name    string
	Message string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

// ErrorName returns the D-Bus error name of err ("" when it is not a
// D-Bus error).
func ErrorName(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Name
	}
	return ""
}

// Signature limits of the specification: at most 255 bytes, and at most
// 32 nested arrays and 32 nested structures (dictionary entries count as
// structures).
const (
	maxSigLen       = 255
	maxArrayNest    = 32
	maxStructNest   = 32
	errSigEmptyText = "dbus: empty signature"
)

// isBasic reports whether t is a basic type code (a dictionary key).
func isBasic(t byte) bool {
	switch t {
	case 'y', 'b', 'n', 'q', 'i', 'u', 'x', 't', 'd', 's', 'o', 'g', 'h':
		return true
	}
	return false
}

// nextType splits the first complete type off a signature. It accepts
// only what the specification allows: dictionary entries as array
// elements only, with a basic key and exactly one value; no empty
// structures; the nesting limits.
func nextType(sig string) (string, string, error) {
	n, err := typeLen(sig, false, 0, 0)
	if err != nil {
		return "", "", err
	}
	return sig[:n], sig[n:], nil
}

// typeLen is the length of the complete type at the start of sig.
func typeLen(sig string, arrayElem bool, arrays, structs int) (int, error) {
	if sig == "" {
		return 0, errors.New(errSigEmptyText)
	}
	bad := func() (int, error) { return 0, fmt.Errorf("dbus: bad signature %q", sig) }
	switch c := sig[0]; {
	case isBasic(c) || c == 'v':
		return 1, nil
	case c == 'a':
		if arrays >= maxArrayNest {
			return bad()
		}
		n, err := typeLen(sig[1:], true, arrays+1, structs)
		if err != nil {
			return 0, err
		}
		return n + 1, nil
	case c == '(':
		if structs >= maxStructNest {
			return bad()
		}
		i := 1
		for {
			if i >= len(sig) {
				return bad()
			}
			if sig[i] == ')' {
				break
			}
			n, err := typeLen(sig[i:], false, arrays, structs+1)
			if err != nil {
				return 0, err
			}
			i += n
		}
		if i == 1 {
			// "()": a structure must have a member.
			return bad()
		}
		return i + 1, nil
	case c == '{':
		if !arrayElem || structs >= maxStructNest || len(sig) < 4 || !isBasic(sig[1]) {
			return bad()
		}
		n, err := typeLen(sig[2:], false, arrays, structs+1)
		if err != nil {
			return 0, err
		}
		if 2+n >= len(sig) || sig[2+n] != '}' {
			return bad()
		}
		return 2 + n + 1, nil
	}
	return bad()
}

// splitTypes splits a signature into its complete types.
func splitTypes(sig string) ([]string, error) {
	var out []string
	for sig != "" {
		t, rest, err := nextType(sig)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
		sig = rest
	}
	return out, nil
}

// validSig checks a signature (complete types, depth and length limits).
func validSig(sig string) bool {
	if len(sig) > maxSigLen {
		return false
	}
	_, err := splitTypes(sig)
	return err == nil
}

func align(t byte) int {
	switch t {
	case 'y', 'g', 'v':
		return 1
	case 'n', 'q':
		return 2
	case 'b', 'i', 'u', 's', 'o', 'a', 'h':
		return 4
	case 'x', 't', 'd', '(', '{':
		return 8
	}
	return 1
}

// sortedKeys returns a map's string keys in order (deterministic output).
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
