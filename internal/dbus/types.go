// Package dbus is a small D-Bus client: the wire format (little endian),
// the EXTERNAL authentication on a Unix socket, method calls, signals
// and objects the program exports. It is what the daemon needs to talk
// to NetworkManager on the system bus, to answer NetworkManager as a
// secret agent, and to reach the Secret Service and the file chooser
// portal on the session bus, without a third-party module.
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

// nextType splits the first complete type off a signature.
func nextType(sig string) (string, string, error) {
	if sig == "" {
		return "", "", errors.New("dbus: empty signature")
	}
	switch sig[0] {
	case 'y', 'b', 'n', 'q', 'i', 'u', 'x', 't', 'd', 's', 'o', 'g', 'v', 'h':
		return sig[:1], sig[1:], nil
	case 'a':
		elem, rest, err := nextType(sig[1:])
		if err != nil {
			return "", "", err
		}
		return "a" + elem, rest, nil
	case '(', '{':
		closeCh := byte(')')
		if sig[0] == '{' {
			closeCh = '}'
		}
		depth := 0
		for i := 0; i < len(sig); i++ {
			switch sig[i] {
			case '(', '{':
				depth++
			case ')', '}':
				depth--
				if depth == 0 {
					if sig[i] != closeCh {
						return "", "", fmt.Errorf("dbus: bad signature %q", sig)
					}
					return sig[:i+1], sig[i+1:], nil
				}
			}
		}
	}
	return "", "", fmt.Errorf("dbus: bad signature %q", sig)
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
	if len(sig) > 255 || strings.Count(sig, "(") > 32 || strings.Count(sig, "a") > 32 {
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
