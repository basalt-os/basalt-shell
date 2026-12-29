// Package compdiag describes a compositor that stopped answering on its
// IPC socket, for the journal: whether its process still exists, the
// state of each of its threads (from /proc, without any privilege: the
// compositor runs as the same user) and whether they are busy or blocked.
// It only reads; it never signals or traces the process.
package compdiag

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ProcDir is /proc (a variable for tests).
var ProcDir = "/proc"

// Ident names one process: its PID and its start time (field 22 of
// /proc/PID/stat, in clock ticks since boot), so a PID reused by another
// process is not taken for the compositor.
type Ident struct {
	PID       int
	StartTime uint64
	// How the PID was found: "peer" (SO_PEERCRED of the IPC socket) or
	// "socket name" (the PID in sway's or niri's socket file name).
	Source string
}

// Stat is what the record uses of /proc/PID/stat or /proc/PID/task/TID/stat.
type Stat struct {
	Comm      string
	State     string
	StartTime uint64
}

// ParseStat reads a stat line. The command name is between the first "("
// and the last ")" and may hold spaces and parentheses itself.
func ParseStat(b []byte) (Stat, error) {
	s := strings.TrimSpace(string(b))
	open := strings.IndexByte(s, '(')
	end := strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return Stat{}, errors.New("stat: no command name")
	}
	st := Stat{Comm: s[open+1 : end]}
	// Fields after the name: 3 state, 4 ppid, ... 22 starttime.
	f := strings.Fields(s[end+1:])
	if len(f) < 20 {
		return Stat{}, fmt.Errorf("stat: %d fields after the command name", len(f))
	}
	st.State = f[0]
	v, err := strconv.ParseUint(f[19], 10, 64)
	if err != nil {
		return Stat{}, fmt.Errorf("stat: start time: %w", err)
	}
	st.StartTime = v
	return st, nil
}

// Switches are a thread's context switch counts (/proc/.../status).
type Switches struct {
	Voluntary, Involuntary int64
	OK                     bool
}

// ParseStatus reads voluntary_ctxt_switches and nonvoluntary_ctxt_switches.
func ParseStatus(b []byte) Switches {
	var sw Switches
	var v, n bool
	for _, line := range strings.Split(string(b), "\n") {
		k, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		x, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		if err != nil {
			continue
		}
		switch k {
		case "voluntary_ctxt_switches":
			sw.Voluntary, v = x, true
		case "nonvoluntary_ctxt_switches":
			sw.Involuntary, n = x, true
		}
	}
	sw.OK = v && n
	return sw
}

// ReadStat reads /proc/PID/stat.
func ReadStat(pid int) (Stat, error) {
	b, err := os.ReadFile(filepath.Join(ProcDir, strconv.Itoa(pid), "stat"))
	if err != nil {
		return Stat{}, err
	}
	return ParseStat(b)
}

// Thread is one thread of the process at the time of the record.
type Thread struct {
	TID   int
	Comm  string
	State string
	// Wchan is the kernel function the thread sleeps in ("" when not
	// readable, "0" when running).
	Wchan string
	// Before and After are the context switch counts 500 ms apart.
	Before, After Switches
}

// Delta is the change of the context switch counts between the reads.
func (t Thread) Delta() (vol, invol int64, ok bool) {
	if !t.Before.OK || !t.After.OK {
		return 0, 0, false
	}
	return t.After.Voluntary - t.Before.Voluntary, t.After.Involuntary - t.Before.Involuntary, true
}

// Process is the compositor's process at the time of the record.
type Process struct {
	Ident Ident
	// Alive: the PID exists with the same start time.
	Alive  bool
	Reused bool // the PID exists but is another process
	// WchanHidden: the kernel does not show this user the wait channels,
	// because the process is not dumpable (a program with file
	// capabilities, such as SwayFX's cap_sys_nice: its /proc files then
	// belong to root and wchan reads "0" for everybody else).
	WchanHidden bool
	Comm        string
	State       string
	Threads     []Thread
}

// ownerOf is the owner of a file (replaced in tests).
var ownerOf = func(path string) (int, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(sys.Uid), true
}

// pause is the wait between the two reads of the context switch counts
// (replaced in tests).
var pause = func() { time.Sleep(500 * time.Millisecond) }

// Snapshot reads the process and its threads; nothing is written or sent.
func Snapshot(id Ident) Process {
	p := Process{Ident: id}
	st, err := ReadStat(id.PID)
	if err != nil {
		return p
	}
	if id.StartTime != 0 && st.StartTime != id.StartTime {
		p.Reused = true
		return p
	}
	p.Alive, p.Comm, p.State = true, st.Comm, st.State
	taskDir := filepath.Join(ProcDir, strconv.Itoa(id.PID), "task")
	ents, _ := os.ReadDir(taskDir)
	for _, e := range ents {
		tid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		d := filepath.Join(taskDir, e.Name())
		t := Thread{TID: tid}
		if b, err := os.ReadFile(filepath.Join(d, "stat")); err == nil {
			if ts, err := ParseStat(b); err == nil {
				t.Comm, t.State = ts.Comm, ts.State
			}
		}
		wf := filepath.Join(d, "wchan")
		if b, err := os.ReadFile(wf); err == nil {
			t.Wchan = strings.TrimSpace(string(b))
			// "0" from a file this user does not own is the kernel
			// hiding the value, not a running thread.
			if uid, ok := ownerOf(wf); ok && uid != os.Getuid() {
				t.Wchan = ""
				p.WchanHidden = true
			}
		}
		if b, err := os.ReadFile(filepath.Join(d, "status")); err == nil {
			t.Before = ParseStatus(b)
		}
		p.Threads = append(p.Threads, t)
	}
	sort.Slice(p.Threads, func(i, j int) bool { return p.Threads[i].TID < p.Threads[j].TID })
	if len(p.Threads) > 0 {
		pause()
		if st, err := ReadStat(id.PID); err == nil && st.StartTime == p.Ident.StartTime {
			p.State = st.State
		}
	}
	for i := range p.Threads {
		d := filepath.Join(taskDir, strconv.Itoa(p.Threads[i].TID))
		if b, err := os.ReadFile(filepath.Join(d, "status")); err == nil {
			p.Threads[i].After = ParseStatus(b)
		}
		// The state again: a thread that was running at the first read
		// may be blocked now, and the second reading is the latest.
		if b, err := os.ReadFile(filepath.Join(d, "stat")); err == nil {
			if ts, err := ParseStat(b); err == nil {
				p.Threads[i].State = ts.State
			}
		}
	}
	return p
}

// PeerIdent is the process on the other end of a connected unix socket
// (SO_PEERCRED), with its start time.
func PeerIdent(c net.Conn) (Ident, bool) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return Ident{}, false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return Ident{}, false
	}
	var cred *syscall.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || cerr != nil || cred == nil || cred.Pid <= 0 {
		return Ident{}, false
	}
	if int(cred.Uid) != os.Getuid() {
		return Ident{}, false
	}
	st, err := ReadStat(int(cred.Pid))
	if err != nil {
		return Ident{}, false
	}
	return Ident{PID: int(cred.Pid), StartTime: st.StartTime, Source: "peer"}, true
}

// Socket names with the compositor's PID: sway-ipc.UID.PID.sock and
// niri.WAYLAND_DISPLAY.PID.sock.
var (
	swaySock = regexp.MustCompile(`^sway-ipc\.(\d+)\.(\d+)\.sock$`)
	niriSock = regexp.MustCompile(`^niri\..+\.(\d+)\.sock$`)
)

// PIDFromSocket is the compositor's PID in its socket's file name, when
// the name has one (and, for sway, names this user).
func PIDFromSocket(path string, uid int) (int, bool) {
	base := filepath.Base(path)
	if m := swaySock.FindStringSubmatch(base); m != nil {
		u, _ := strconv.Atoi(m[1])
		pid, err := strconv.Atoi(m[2])
		if err != nil || u != uid || pid <= 0 {
			return 0, false
		}
		return pid, true
	}
	if m := niriSock.FindStringSubmatch(base); m != nil {
		pid, err := strconv.Atoi(m[1])
		if err != nil || pid <= 0 {
			return 0, false
		}
		return pid, true
	}
	return 0, false
}

// OwnedBy reports whether /proc/PID belongs to uid.
func OwnedBy(pid, uid int) bool {
	fi, err := os.Stat(filepath.Join(ProcDir, strconv.Itoa(pid)))
	if err != nil {
		return false
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == uid
}

// SocketIdent is the fallback when no connection ever told the peer: the
// PID in the socket's name, if that process is this user's.
func SocketIdent(path string) (Ident, bool) {
	uid := os.Getuid()
	pid, ok := PIDFromSocket(path, uid)
	if !ok || !OwnedBy(pid, uid) {
		return Ident{}, false
	}
	st, err := ReadStat(pid)
	if err != nil {
		return Ident{}, false
	}
	return Ident{PID: pid, StartTime: st.StartTime, Source: "socket name"}, true
}

// Record is everything one diagnostic line says.
type Record struct {
	Socket       string
	SocketExists bool
	DialErr      error
	// Known: a PID was found at all (Process is then meaningful).
	Known   bool
	Process Process
	// Idle is the idle script's last event, "" when unknown.
	Idle string
	// SinceUnlock and SinceFirstFail: zero when unknown.
	SinceUnlock    time.Duration
	SinceFirstFail time.Duration
}

// Verdict is the record's first words.
func (r Record) Verdict() string {
	switch {
	case !r.Known:
		return "compositor process unknown"
	case r.Process.Alive:
		return "compositor process is alive but does not answer"
	default:
		return "compositor process is gone"
	}
}

// String is the record as one journal line.
func (r Record) String() string {
	var b strings.Builder
	b.WriteString("hang record: ")
	b.WriteString(r.Verdict())
	p := r.Process
	if r.Known {
		fmt.Fprintf(&b, "; pid %d (from %s)", p.Ident.PID, p.Ident.Source)
		if p.Reused {
			b.WriteString(", now another process")
		}
	}
	fmt.Fprintf(&b, "; socket %s ", r.Socket)
	if r.SocketExists {
		b.WriteString("exists")
	} else {
		b.WriteString("is missing")
	}
	if r.DialErr != nil {
		// The socket's path is already said: only the cause.
		var op *net.OpError
		if errors.As(r.DialErr, &op) && op.Err != nil {
			fmt.Fprintf(&b, ", dial: %v", op.Err)
		} else {
			fmt.Fprintf(&b, ", dial: %v", r.DialErr)
		}
	}
	if p.Alive {
		fmt.Fprintf(&b, "; process %s state %s; threads:", p.Comm, p.State)
		for i, t := range p.Threads {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, " %d %s %s", t.TID, t.Comm, t.State)
			if t.Wchan != "" {
				fmt.Fprintf(&b, " wchan=%s", t.Wchan)
			}
			if v, n, ok := t.Delta(); ok {
				fmt.Fprintf(&b, " ctxsw=%d/%d +%d/+%d", t.After.Voluntary, t.After.Involuntary, v, n)
			}
		}
		if p.WchanHidden {
			b.WriteString("; wait channels not readable (the process is not dumpable)")
		}
	}
	if r.Idle != "" {
		fmt.Fprintf(&b, "; idle: %s", r.Idle)
	} else {
		b.WriteString("; idle: no screen-off or screen-on recorded")
	}
	if r.SinceUnlock > 0 {
		fmt.Fprintf(&b, "; last unlock %.1f s ago", r.SinceUnlock.Seconds())
	} else {
		b.WriteString("; no unlock recorded")
	}
	if r.SinceFirstFail > 0 {
		fmt.Fprintf(&b, "; first failed dial %.1f s ago", r.SinceFirstFail.Seconds())
	}
	return b.String()
}

// IdleStatePath is the file where basalt-idle keeps its last screen-off
// or screen-on (in the session's runtime directory).
func IdleStatePath() string {
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		return ""
	}
	return filepath.Join(rt, "basalt-session", "idle-power")
}

// ReadIdle summarises basalt-idle's last event file: "KEY=VALUE" lines
// with time (Unix seconds, may have a fraction), event and outputs.
// "" when there is none.
func ReadIdle(path string, now time.Time) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 4096 {
		return ""
	}
	kv := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[strings.TrimSpace(k)] = printable(v)
		}
	}
	ev := kv["event"]
	if ev == "" {
		return ""
	}
	s := ev
	if t, err := strconv.ParseFloat(kv["time"], 64); err == nil && t > 0 {
		at := time.Unix(0, int64(t*1e9))
		s += fmt.Sprintf(" %.1f s ago", now.Sub(at).Seconds())
	}
	if r := kv["result"]; r != "" {
		s += ", " + r
	}
	if o := kv["outputs"]; o != "" {
		s += ", outputs " + o
	}
	return s
}

// printable keeps a value on one line of plain characters.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
