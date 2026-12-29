package compdiag

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseStat(t *testing.T) {
	b, err := os.ReadFile("testdata/proc/2659/task/2671/stat")
	if err != nil {
		t.Fatal(err)
	}
	st, err := ParseStat(b)
	if err != nil {
		t.Fatal(err)
	}
	// The name holds a space and parentheses: cut at the last ")".
	if st.Comm != "sway:disk$0 (x)" || st.State != "D" || st.StartTime != 4815170 {
		t.Fatalf("got %+v", st)
	}
	if _, err := ParseStat([]byte("12 (short) S 1 2")); err == nil {
		t.Fatal("a short line must fail")
	}
	if _, err := ParseStat([]byte("garbage")); err == nil {
		t.Fatal("a line without a name must fail")
	}
}

func TestParseStatus(t *testing.T) {
	b, _ := os.ReadFile("testdata/proc/2659/task/2659/status")
	sw := ParseStatus(b)
	if !sw.OK || sw.Voluntary != 1520 || sw.Involuntary != 33 {
		t.Fatalf("got %+v", sw)
	}
	if ParseStatus([]byte("Name:\tx\n")).OK {
		t.Fatal("missing counts must not be OK")
	}
}

// copyTree copies the fixture so a test can change it between the reads.
func copyTree(t *testing.T, src string) string {
	dst := t.TempDir()
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func withProc(t *testing.T, dir string, between func()) {
	oldDir, oldPause := ProcDir, pause
	ProcDir = dir
	pause = func() {
		if between != nil {
			between()
		}
	}
	t.Cleanup(func() { ProcDir, pause = oldDir, oldPause })
}

func TestSnapshotAliveBusyAndBlocked(t *testing.T) {
	dir := copyTree(t, "testdata/proc")
	withProc(t, dir, func() {
		// The main thread keeps switching (a busy loop shows here as
		// involuntary switches), the other one does not move.
		st := "Name:\tsway\nState:\tR (running)\nvoluntary_ctxt_switches:\t1520\nnonvoluntary_ctxt_switches:\t95\n"
		_ = os.WriteFile(filepath.Join(dir, "2659/task/2659/status"), []byte(st), 0o644)
		b, _ := os.ReadFile(filepath.Join(dir, "2659/task/2659/stat"))
		_ = os.WriteFile(filepath.Join(dir, "2659/task/2659/stat"), []byte(strings.Replace(string(b), ") S ", ") R ", 1)), 0o644)
	})
	p := Snapshot(Ident{PID: 2659, StartTime: 4815162, Source: "peer"})
	if !p.Alive || p.Reused || p.Comm != "sway" || p.State != "S" || len(p.Threads) != 2 {
		t.Fatalf("got %+v", p)
	}
	main, other := p.Threads[0], p.Threads[1]
	if main.TID != 2659 || main.Wchan != "ep_poll" || main.State != "R" {
		t.Fatalf("main thread %+v", main)
	}
	if v, n, ok := main.Delta(); !ok || v != 0 || n != 62 {
		t.Fatalf("main delta %d %d %v", v, n, ok)
	}
	if other.Comm != "sway:disk$0 (x)" || other.State != "D" || other.Wchan != "" {
		t.Fatalf("other thread %+v", other)
	}
	if v, n, ok := other.Delta(); !ok || v != 0 || n != 0 {
		t.Fatalf("other delta %d %d %v", v, n, ok)
	}
	r := Record{Socket: "/run/user/1000/sway-ipc.1000.2659.sock", SocketExists: true,
		DialErr: errors.New("connect: resource temporarily unavailable"), Known: true, Process: p,
		Idle: "screen-on at 13:24:50, outputs eDP-1 power=on", SinceUnlock: 30 * time.Second}
	s := r.String()
	for _, want := range []string{
		"hang record: compositor process is alive but does not answer",
		"pid 2659 (from peer)",
		"socket /run/user/1000/sway-ipc.1000.2659.sock exists, dial: connect: resource temporarily unavailable",
		"process sway state S",
		"2659 sway R wchan=ep_poll ctxsw=1520/95 +0/+62",
		"2671 sway:disk$0 (x) D ctxsw=7/1 +0/+0",
		"idle: screen-on at 13:24:50",
		"last unlock 30.0 s ago",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("record lacks %q:\n%s", want, s)
		}
	}
	r.DialErr = &net.OpError{Op: "dial", Net: "unix", Err: errors.New("connect: resource temporarily unavailable")}
	if s2 := r.String(); !strings.Contains(s2, "exists, dial: connect: resource temporarily unavailable;") {
		t.Errorf("dial error: %s", s2)
	}
	if strings.Contains(s, "\n") {
		t.Error("the record must be one line")
	}
}

func TestSnapshotGoneAndReused(t *testing.T) {
	withProc(t, "testdata/proc", nil)
	gone := Snapshot(Ident{PID: 4242, StartTime: 1, Source: "peer"})
	if gone.Alive {
		t.Fatal("a missing PID is not alive")
	}
	r := Record{Socket: "/run/user/1000/sway-ipc.1000.4242.sock", DialErr: errors.New("no such file or directory"), Known: true, Process: gone}
	if s := r.String(); !strings.Contains(s, "hang record: compositor process is gone") || !strings.Contains(s, "is missing") || strings.Contains(s, "threads:") {
		t.Fatalf("gone record: %s", s)
	}
	reused := Snapshot(Ident{PID: 2659, StartTime: 99, Source: "peer"})
	if reused.Alive || !reused.Reused {
		t.Fatalf("another start time is another process: %+v", reused)
	}
	if s := (Record{Known: true, Process: reused}).String(); !strings.Contains(s, "is gone") || !strings.Contains(s, "now another process") {
		t.Fatalf("reused record: %s", s)
	}
	if s := (Record{}).String(); !strings.Contains(s, "compositor process unknown") {
		t.Fatalf("unknown record: %s", s)
	}
}

func TestPIDFromSocket(t *testing.T) {
	cases := []struct {
		path string
		pid  int
		ok   bool
	}{
		{"/run/user/1000/sway-ipc.1000.2659.sock", 2659, true},
		{"/run/user/1000/sway-ipc.1001.2659.sock", 0, false}, // another user's
		{"/run/user/1000/niri.wayland-1.3120.sock", 3120, true},
		{"/run/user/1000/sway-ipc.sock", 0, false},
		{"/tmp/sway-ipc.1000.x.sock", 0, false},
	}
	for _, c := range cases {
		pid, ok := PIDFromSocket(c.path, 1000)
		if pid != c.pid || ok != c.ok {
			t.Errorf("%s: got %d %v", c.path, pid, ok)
		}
	}
}

func TestOwnedByAndSocketIdent(t *testing.T) {
	dir := copyTree(t, "testdata/proc")
	withProc(t, dir, nil)
	uid := os.Getuid()
	if !OwnedBy(2659, uid) || OwnedBy(2659, uid+1) || OwnedBy(1, uid) {
		t.Fatal("OwnedBy")
	}
	id, ok := SocketIdent(filepath.Join("/run/user", "x", "sway-ipc."+strconv.Itoa(uid)+".2659.sock"))
	if !ok || id.PID != 2659 || id.StartTime != 4815162 || id.Source != "socket name" {
		t.Fatalf("got %+v %v", id, ok)
	}
}

func TestReadIdle(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "idle-power")
	now := time.Unix(1798550728, 0)
	if ReadIdle(p, now) != "" || ReadIdle("", now) != "" {
		t.Fatal("no file: empty")
	}
	_ = os.WriteFile(p, []byte("time=1798550698.250\nevent=screen-on\nresult=2 retries, 640 ms\noutputs=eDP-1 power=on, HDMI-A-1 power=on\x07\n"), 0o644)
	got := ReadIdle(p, now)
	want := "screen-on 29.8 s ago, 2 retries, 640 ms, outputs eDP-1 power=on, HDMI-A-1 power=on"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSnapshotWchanHidden(t *testing.T) {
	withProc(t, "testdata/proc", nil)
	old := ownerOf
	ownerOf = func(string) (int, bool) { return 0, true }
	t.Cleanup(func() { ownerOf = old })
	if os.Getuid() == 0 {
		t.Skip("root owns the files anyway")
	}
	p := Snapshot(Ident{PID: 2659, StartTime: 4815162, Source: "peer"})
	if !p.WchanHidden || p.Threads[0].Wchan != "" {
		t.Fatalf("a root-owned wchan is hidden: %+v", p)
	}
	s := (Record{Known: true, Process: p}).String()
	if strings.Contains(s, "wchan=") || !strings.Contains(s, "wait channels not readable (the process is not dumpable)") {
		t.Fatalf("record: %s", s)
	}
}
