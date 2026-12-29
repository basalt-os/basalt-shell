// Package idlelock is the screen lock on idle (Settings, Screen lock):
// how long the session waits before it locks and before it turns the
// screens off, the person's choice kept in ~/.config/basalt/screen-lock.conf
// (written only by the daemon), and an optional machine policy in
// /etc/basalt/screen-lock.conf (root's) that caps the lock time.
//
// Both files use the same small format, one "key = value" per line, "#"
// starting a comment:
//
//	# ~/.config/basalt/screen-lock.conf (the person's)
//	lock_minutes = 15          # 1 to 1440, or never
//	screen_off_minutes = never # 1 to 1440, or never
//
//	# /etc/basalt/screen-lock.conf (the machine's policy, optional)
//	max_lock_minutes = 10      # 1 to 1440: the longest lock time allowed
//	allow_never = no           # yes (default) or no
//
// With max_lock_minutes set, "never" is not allowed either (it is longer
// than any maximum). The lock before sleep is always on and has no key.
//
// The session's idle process (swayidle) runs in the user unit
// basalt-idle.service, whose script (libexec/basalt-idle) reads the same
// two files and applies the same rules (Effective); the daemon restarts
// the unit after a change. Parse reads a running swayidle's command line
// back into the values it uses.
package idlelock

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FileName is the person's file in $XDG_CONFIG_HOME/basalt.
const FileName = "screen-lock.conf"

// PolicyPath is the machine policy (root-owned, optional).
const PolicyPath = "/etc/basalt/screen-lock.conf"

// Never is the value of a timeout that is off.
const Never = 0

// MaxMinutes is the longest timeout accepted (a day).
const MaxMinutes = 1440

// DefaultLock is the lock time when the person never chose one: 15
// minutes, the session's behaviour before this setting existed.
const DefaultLock = 15

// DefaultScreenOff: the screens are not turned off on idle unless the
// person asks for it.
const DefaultScreenOff = Never

// Choices are the times offered in Settings, in minutes.
var Choices = []int{1, 2, 3, 5, 10, 15, 30}

// Path is the person's file under configDir (~/.config).
func Path(configDir string) string { return filepath.Join(configDir, "basalt", FileName) }

// Settings are the person's choices, in minutes; Never (0) is off.
type Settings struct {
	LockMinutes      int `json:"lock_minutes"`
	ScreenOffMinutes int `json:"screen_off_minutes"`
}

// Defaults are the settings of a person who never chose.
func Defaults() Settings {
	return Settings{LockMinutes: DefaultLock, ScreenOffMinutes: DefaultScreenOff}
}

// Policy is the machine's cap. Present is false when there is no file.
type Policy struct {
	Present bool `json:"present"`
	// MaxLockMinutes is the longest lock time allowed; 0: no maximum.
	MaxLockMinutes int `json:"max_lock_minutes"`
	// NeverAllowed: the lock may be turned off ("never").
	NeverAllowed bool `json:"never_allowed"`
	// Problems are lines of the file that were not understood (ignored).
	Problems []string `json:"problems,omitempty"`
}

// NoPolicy is the cap when the machine has no policy file.
func NoPolicy() Policy { return Policy{NeverAllowed: true} }

// minutes parses a timeout: "never" or 1 to MaxMinutes.
func minutes(v string) (int, error) {
	if strings.EqualFold(v, "never") {
		return Never, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > MaxMinutes {
		return 0, fmt.Errorf("%q is not a number of minutes from 1 to %d, or never", v, MaxMinutes)
	}
	return n, nil
}

// FormatMinutes writes a timeout the way the files keep it.
func FormatMinutes(n int) string {
	if n == Never {
		return "never"
	}
	return strconv.Itoa(n)
}

// keyValues reads "key = value" lines; comments and blank lines skipped.
// A key given twice keeps its last value (as the script does).
func keyValues(text string) (map[string]string, []string) {
	kv := map[string]string{}
	var bad []string
	sc := bufio.NewScanner(strings.NewReader(text))
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || v == "" || strings.ContainsAny(v, " \t") {
			bad = append(bad, fmt.Sprintf("line %d: not \"key = value\"", n))
			continue
		}
		kv[strings.ToLower(k)] = v
	}
	return kv, bad
}

// ParseSettings reads the person's file. Values it does not understand
// keep their defaults and are reported.
func ParseSettings(text string) (Settings, []string) {
	s := Defaults()
	kv, problems := keyValues(text)
	for k, v := range kv {
		switch k {
		case "lock_minutes":
			n, err := minutes(v)
			if err != nil {
				problems = append(problems, "lock_minutes: "+err.Error())
				continue
			}
			s.LockMinutes = n
		case "screen_off_minutes":
			n, err := minutes(v)
			if err != nil {
				problems = append(problems, "screen_off_minutes: "+err.Error())
				continue
			}
			s.ScreenOffMinutes = n
		default:
			problems = append(problems, "unknown key "+k)
		}
	}
	sort.Strings(problems)
	return s, problems
}

// ParsePolicy reads the machine policy. A value it does not understand
// is ignored and reported; an unreadable maximum leaves no maximum, but
// allow_never other than yes forbids never.
func ParsePolicy(text string) Policy {
	p := Policy{Present: true, NeverAllowed: true}
	kv, problems := keyValues(text)
	for k, v := range kv {
		switch k {
		case "max_lock_minutes":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > MaxMinutes {
				problems = append(problems, fmt.Sprintf("max_lock_minutes: %q is not a number of minutes from 1 to %d", v, MaxMinutes))
				continue
			}
			p.MaxLockMinutes = n
		case "allow_never":
			switch strings.ToLower(v) {
			case "yes", "true", "1":
			case "no", "false", "0":
				p.NeverAllowed = false
			default:
				// Not understood: the stricter reading.
				p.NeverAllowed = false
				problems = append(problems, fmt.Sprintf("allow_never: %q is not yes or no (read as no)", v))
			}
		default:
			problems = append(problems, "unknown key "+k)
		}
	}
	if p.MaxLockMinutes > 0 {
		p.NeverAllowed = false
	}
	sort.Strings(problems)
	p.Problems = problems
	return p
}

// LoadSettings reads the person's file (defaults when it is missing).
func LoadSettings(path string) (Settings, []string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil, nil
	}
	if err != nil {
		return Defaults(), nil, err
	}
	s, problems := ParseSettings(string(b))
	return s, problems, nil
}

// LoadPolicy reads the machine policy (NoPolicy when it is missing). A
// file that exists but cannot be read is the strictest policy: never is
// not allowed, the default lock time is the maximum.
func LoadPolicy(path string) Policy {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return NoPolicy()
	}
	if err != nil {
		return Policy{Present: true, MaxLockMinutes: DefaultLock, Problems: []string{"not readable: " + err.Error()}}
	}
	return ParsePolicy(string(b))
}

// Format writes the person's file.
func Format(s Settings) string {
	return "# Screen lock (Settings, Screen lock). Written by basalt-shelld.\n" +
		"# Minutes from 1 to 1440, or never. The lock before sleep is always on.\n" +
		"lock_minutes = " + FormatMinutes(s.LockMinutes) + "\n" +
		"screen_off_minutes = " + FormatMinutes(s.ScreenOffMinutes) + "\n"
}

// Validate refuses values outside the accepted range.
func (s Settings) Validate() error {
	for _, n := range []int{s.LockMinutes, s.ScreenOffMinutes} {
		if n < 0 || n > MaxMinutes {
			return fmt.Errorf("a time must be from 1 to %d minutes, or never", MaxMinutes)
		}
	}
	return nil
}

// Save writes the person's file atomically.
func Save(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(Format(s)), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LockAllowed reports whether a lock time is within the policy.
func (p Policy) LockAllowed(m int) bool {
	if m == Never {
		return p.NeverAllowed
	}
	return p.MaxLockMinutes == 0 || m <= p.MaxLockMinutes
}

// Clamp brings the person's settings within the policy: a lock time over
// the maximum becomes the maximum; never, when not allowed, becomes the
// maximum (or the default lock time without one). The screen-off time is
// not capped. changed reports whether anything moved.
func Clamp(s Settings, p Policy) (out Settings, changed bool) {
	out = s
	if !p.LockAllowed(s.LockMinutes) {
		if p.MaxLockMinutes > 0 {
			out.LockMinutes = p.MaxLockMinutes
		} else {
			out.LockMinutes = DefaultLock
		}
	}
	return out, out != s
}

// Choice is one time offered in Settings.
type Choice struct {
	Minutes int  `json:"minutes"` // Never (0): never
	Allowed bool `json:"allowed"`
}

// LockChoices are the lock times offered: Choices, the policy's maximum
// and the current value when they are not among them, then never; each
// with whether the policy allows it.
func LockChoices(p Policy, current int) []Choice {
	set := map[int]bool{}
	for _, m := range Choices {
		set[m] = true
	}
	if p.MaxLockMinutes > 0 {
		set[p.MaxLockMinutes] = true
	}
	if current != Never {
		set[current] = true
	}
	var ms []int
	for m := range set {
		ms = append(ms, m)
	}
	sort.Ints(ms)
	out := make([]Choice, 0, len(ms)+1)
	for _, m := range ms {
		out = append(out, Choice{Minutes: m, Allowed: p.LockAllowed(m)})
	}
	return append(out, Choice{Minutes: Never, Allowed: p.NeverAllowed})
}

// ScreenOffChoices are the screen-off times offered (all allowed).
func ScreenOffChoices(current int) []Choice {
	set := map[int]bool{}
	for _, m := range Choices {
		set[m] = true
	}
	if current != Never {
		set[current] = true
	}
	var ms []int
	for m := range set {
		ms = append(ms, m)
	}
	sort.Ints(ms)
	out := make([]Choice, 0, len(ms)+1)
	for _, m := range ms {
		out = append(out, Choice{Minutes: m, Allowed: true})
	}
	return append(out, Choice{Minutes: Never, Allowed: true})
}

// Running is what a running swayidle does, read from its command line.
type Running struct {
	// LockSeconds: idle time before basalt-lock runs; 0: no idle lock.
	LockSeconds int `json:"lock_seconds"`
	// ScreenOffSeconds: idle time before the screens go off; 0: never.
	ScreenOffSeconds int `json:"screen_off_seconds"`
	// LockBeforeSleep: basalt-lock runs before the computer sleeps.
	LockBeforeSleep bool `json:"lock_before_sleep"`
	// LockOnRequest: logind's Lock signal (loginctl lock-session) locks.
	LockOnRequest bool `json:"lock_on_request"`
	// WaitsForLock: -w, sleep waits for the lock to be in place.
	WaitsForLock bool `json:"waits_for_lock"`
}

// isLock reports whether a swayidle command runs basalt-lock.
func isLock(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) > 0 && filepath.Base(f[0]) == "basalt-lock"
}

// isScreenOff reports whether a swayidle command turns the screens off.
func isScreenOff(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) == 2 && filepath.Base(f[0]) == "basalt-idle" && f[1] == "screen-off"
}

// ParseCommandLine reads swayidle's arguments (argv without the program):
// -w, "timeout SECONDS CMD [resume CMD]", "before-sleep CMD",
// "after-resume CMD", "lock CMD", "unlock CMD", "idlehint SECONDS".
func ParseCommandLine(args []string) (Running, error) {
	var r Running
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "-w":
			r.WaitsForLock = true
		case "-d", "-S":
			if a == "-S" {
				i++
			}
		case "timeout":
			if i+2 >= len(args) {
				return r, errors.New("timeout without seconds and command")
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				return r, fmt.Errorf("timeout %q is not a number of seconds", args[i+1])
			}
			cmd := args[i+2]
			i += 2
			if i+2 < len(args) && args[i+1] == "resume" {
				i += 2
			}
			switch {
			case isLock(cmd):
				if r.LockSeconds == 0 || n < r.LockSeconds {
					r.LockSeconds = n
				}
			case isScreenOff(cmd):
				if r.ScreenOffSeconds == 0 || n < r.ScreenOffSeconds {
					r.ScreenOffSeconds = n
				}
			}
		case "before-sleep", "lock":
			if i+1 >= len(args) {
				return r, fmt.Errorf("%s without a command", a)
			}
			if isLock(args[i+1]) {
				if a == "before-sleep" {
					r.LockBeforeSleep = true
				} else {
					r.LockOnRequest = true
				}
			}
			i++
		case "after-resume", "unlock":
			i++
		case "idlehint":
			i++
		default:
			return r, fmt.Errorf("unknown swayidle argument %q", a)
		}
	}
	return r, nil
}

// Combine is what several idle processes of one session do together:
// each timeout fires on its own, so the screen locks (and goes off) at the
// earliest of their times; before sleep and on request it locks when any
// of them does.
func Combine(rs ...Running) Running {
	var out Running
	first := func(cur, n int) int {
		if n > 0 && (cur == 0 || n < cur) {
			return n
		}
		return cur
	}
	for _, r := range rs {
		out.LockSeconds = first(out.LockSeconds, r.LockSeconds)
		out.ScreenOffSeconds = first(out.ScreenOffSeconds, r.ScreenOffSeconds)
		out.LockBeforeSleep = out.LockBeforeSleep || r.LockBeforeSleep
		out.LockOnRequest = out.LockOnRequest || r.LockOnRequest
		out.WaitsForLock = out.WaitsForLock || r.WaitsForLock
	}
	return out
}
