// Package crashreport notices crashes of Basalt's own desktop parts (the
// compositor, the shell UI and Settings, the shell daemon, the voice
// service, the login screen) from what an administrator can read without
// root: systemd-coredump's journal entries (the stack trace text that
// systemd-coredump already wrote), the kernel's segfault lines, and the
// shell's user units. It never opens a core file.
//
// Crashes with the same signature (component, signal and top frames) are
// one report with a count. The report is plain text that the person reads
// in full before anything leaves the computer: Sanitize removes what
// names the person or the computer, and Text keeps only versions, the
// hardware's driver names, the trace and filtered log lines.
package crashreport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Components: what crashed, as the report names it.
const (
	Compositor = "compositor"
	ShellUI    = "shell-ui"
	Settings   = "settings"
	Daemon     = "daemon"
	Voice      = "voice"
	Greeter    = "greeter"
)

// Repositories issues go to: the shell's own parts, and the components
// Basalt OS packages (the compositor: swayfx and scenefx).
const (
	RepoShell = "basalt-os/basalt-shell"
	RepoOS    = "basalt-os/basalt-os"
)

// Frame is one stack frame: a function (when the trace has symbols) in a
// module at an offset.
type Frame struct {
	Func   string `json:"func,omitempty"`
	Module string `json:"module,omitempty"`
	Offset string `json:"offset,omitempty"`
}

// String is the frame as systemd-coredump prints it, without the address.
func (f Frame) String() string {
	fn := f.Func
	if fn == "" {
		fn = "n/a"
	}
	if f.Module == "" {
		return fn
	}
	return fmt.Sprintf("%s (%s + %s)", fn, f.Module, f.Offset)
}

// key is what the signature takes of a frame: the function, or where it
// is when the trace has no symbol for it (offsets inside one build are
// stable).
func (f Frame) key() string {
	if f.Func != "" && f.Func != "n/a" {
		return f.Func
	}
	return f.Module + "+" + f.Offset
}

// Event is one crash.
type Event struct {
	Time time.Time `json:"time"`
	// Logged: when the journal got the entry (seconds after the crash for
	// a coredump); what "since the last look" compares.
	Logged    time.Time `json:"-"`
	Boot      string    `json:"-"`
	Component string    `json:"component"`
	// Program: the executable's base name (sway, quickshell).
	Program string `json:"program"`
	// Package and Version at the time of the crash (systemd-coredump's
	// package note), when known.
	Package string  `json:"package,omitempty"`
	Version string  `json:"version,omitempty"`
	Signal  string  `json:"signal"`
	Frames  []Frame `json:"frames,omitempty"`
	// Source: coredump, kernel or unit.
	Source string `json:"source"`
	// Unit: the user unit it ran in (only the shell's own units are kept).
	Unit string `json:"-"`
}

// Signature identifies a problem: the same component, signal and top
// frames are the same problem, whenever and however often it happens.
func Signature(e Event) string {
	parts := []string{e.Component, e.Signal}
	for i, f := range e.Frames {
		if i == 5 {
			break
		}
		parts = append(parts, f.key())
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:6])
}

// Group is one report: one signature, every time it happened.
type Group struct {
	Signature string      `json:"signature"`
	Component string      `json:"component"`
	Program   string      `json:"program"`
	Package   string      `json:"package,omitempty"`
	Versions  []string    `json:"versions,omitempty"`
	Signal    string      `json:"signal"`
	Frames    []Frame     `json:"frames,omitempty"`
	Times     []time.Time `json:"times"`
	Source    string      `json:"source"`
	Unit      string      `json:"unit,omitempty"`
	// After: crashes of other parts right after this one (the shell UI
	// that could not start without a display), by component.
	After map[string]int `json:"after,omitempty"`
}

// Count is how many times it happened.
func (g *Group) Count() int { return len(g.Times) }

// Last is when it last happened.
func (g *Group) Last() time.Time {
	if len(g.Times) == 0 {
		return time.Time{}
	}
	return g.Times[len(g.Times)-1]
}

// Repo is the public repository the report belongs to.
func (g *Group) Repo() string {
	if g.Component == Compositor {
		return RepoOS
	}
	return RepoShell
}

// FollowWindow: a crash of another part this soon after a compositor
// crash is its consequence (the shell UI and Settings lose their
// display), not a problem of its own.
const FollowWindow = 60 * time.Second

// GroupEvents puts events into reports: consequences of a compositor
// crash are counted on it, identical signatures are one report. Reports
// come out oldest first.
func GroupEvents(events []Event) []*Group {
	evs := append([]Event(nil), events...)
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Time.Before(evs[j].Time) })
	// A coredump and the kernel's line about the same crash: keep the
	// coredump (it has the trace).
	evs = dedupe(evs)
	bySig := map[string]*Group{}
	var out []*Group
	var lastComp *Group
	var lastCompAt time.Time
	var lastCompBoot string
	for _, e := range evs {
		if e.Component != Compositor && lastComp != nil && e.Boot == lastCompBoot &&
			!e.Time.Before(lastCompAt) && e.Time.Sub(lastCompAt) <= FollowWindow && e.Component != Greeter {
			if lastComp.After == nil {
				lastComp.After = map[string]int{}
			}
			lastComp.After[e.Component]++
			continue
		}
		sig := Signature(e)
		g := bySig[sig]
		if g == nil {
			g = &Group{Signature: sig, Component: e.Component, Program: e.Program, Package: e.Package,
				Signal: e.Signal, Frames: e.Frames, Source: e.Source, Unit: e.Unit}
			bySig[sig] = g
			out = append(out, g)
		}
		g.Times = append(g.Times, e.Time)
		if e.Version != "" && !contains(g.Versions, e.Version) {
			g.Versions = append(g.Versions, e.Version)
		}
		if e.Component == Compositor {
			lastComp, lastCompAt, lastCompBoot = g, e.Time, e.Boot
		}
	}
	return out
}

// dedupe drops a kernel segfault line when a coredump entry of the same
// program within a few seconds exists.
func dedupe(evs []Event) []Event {
	out := evs[:0:0]
	for i, e := range evs {
		if e.Source == "kernel" || e.Source == "unit" {
			dup := false
			for j, o := range evs {
				if j == i || o.Source != "coredump" || o.Program != e.Program {
					continue
				}
				if d := o.Time.Sub(e.Time); d > -10*time.Second && d < 10*time.Second {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// reFrame is one frame line of systemd-coredump's stack trace:
//
//	#0  0x00007fa1ad09e7a4 linked_node_destroy (libscenefx-0.5.so + 0x107a4)
//	#3  0x0000559e2ccfb6cb n/a (sway + 0x1e6cb)
var reFrame = regexp.MustCompile(`^\s*#\d+\s+0x[0-9a-f]+\s+(.*?)\s*\((\S+) \+ (0x[0-9a-f]+)\)\s*$`)

// ParseStack reads the crashing thread's frames from systemd-coredump's
// message: the first "Stack trace of thread" block (systemd-coredump
// lists the thread that received the signal first). The module list and
// the other threads are left out.
func ParseStack(msg string) []Frame {
	var frames []Frame
	in := false
	for _, l := range strings.Split(msg, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "Stack trace of thread") {
			if in {
				break
			}
			in = true
			continue
		}
		if !in {
			continue
		}
		if t == "" {
			if len(frames) > 0 {
				break
			}
			continue
		}
		m := reFrame.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		fn := m[1]
		if fn == "n/a" {
			fn = ""
		}
		frames = append(frames, Frame{Func: fn, Module: m[2], Offset: m[3]})
		if len(frames) == 40 {
			break
		}
	}
	return frames
}

// reSegfault is the kernel's line for a segfault:
//
//	sway[380223]: segfault at 1d0 ip 00007fa1ad09e7a4 sp 00007fff... error 4 in libscenefx-0.5.so[107a4,7fa1ad08e000+19000] likely on CPU 7
var reSegfault = regexp.MustCompile(`^(\S+)\[(\d+)\]: segfault at [0-9a-f]+ ip [0-9a-f]+ sp [0-9a-f]+ error \d+(?: in ([^\[\s]+)\[([0-9a-f]+),)?`)

// ParseSegfault reads a kernel segfault line: the program and the frame
// it names (module and offset); ok is false for any other line.
func ParseSegfault(line string) (program string, frame Frame, ok bool) {
	m := reSegfault.FindStringSubmatch(line)
	if m == nil {
		return "", Frame{}, false
	}
	f := Frame{}
	if m[3] != "" {
		f = Frame{Module: m[3], Offset: "0x" + m[4]}
	}
	return m[1], f, true
}
