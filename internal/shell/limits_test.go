package shell

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func heapInUse() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse
}

// Five agent processes open 100 connections each and send just under
// 1 MiB without a newline on every one: the daemon keeps at most 8 per
// agent and 32 in all, its heap stays small, and the shell UI (its own
// reserve) is served at once all the while.
func TestAgentConnectionBounds(t *testing.T) {
	c, _, dir := newCore(t)
	self := os.Getpid()
	srv := &Server{Core: c, Path: filepath.Join(dir, "s.sock"), uiPeer: func(p Peer) bool { return p.PID == self }}
	defer listen(t, srv)()
	before := heapInUse()
	const procs, conns, size = 5, 100, maxRequest - 64
	var hs []*helper
	for i := 0; i < procs; i++ {
		hs = append(hs, startHelper(t, "flood", srv.Path, "BASALT_SHELL_TEST_CONNS="+strconv.Itoa(conns), "BASALT_SHELL_TEST_SIZE="+strconv.Itoa(size)))
	}
	total := 0
	for i, h := range hs {
		l := h.line(t)
		n, err := strconv.Atoi(strings.TrimPrefix(l, "open "))
		if err != nil {
			t.Fatalf("helper %d: %q", i, l)
		}
		if n > agentConnsPerIdent {
			t.Errorf("agent %d keeps %d connections open (bound %d)", i, n, agentConnsPerIdent)
		}
		total += n
	}
	if total > agentConns {
		t.Errorf("agents keep %d connections open (bound %d)", total, agentConns)
	}
	grew := int64(heapInUse()) - int64(before)
	t.Logf("%d connections kept of %d, heap +%d KiB", total, procs*conns, grew>>10)
	if grew > 48<<20 {
		t.Errorf("the heap grew by %d MiB with the agents' connections held", grew>>20)
	}
	// The shell UI: served while the agents hold everything they may.
	ui, err := dialRaw(srv.Path, "ui")
	if err != nil {
		t.Fatalf("the shell UI cannot connect: %v", err)
	}
	defer ui.conn.Close()
	start := time.Now()
	if _, err := ui.call("ping", nil); err != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("the shell UI was not served: %v after %s", err, time.Since(start))
	}
}

// A request line must arrive whole within lineTimeout of its first byte;
// an idle connection (no byte of a next request yet) stays open.
func TestPartialLineDeadline(t *testing.T) {
	c, _, dir := newCore(t)
	srv := &Server{Core: c, Path: filepath.Join(dir, "s.sock"), uiPeer: func(Peer) bool { return false }, LineTimeout: 300 * time.Millisecond}
	defer listen(t, srv)()
	idle, err := dialRaw(srv.Path, "idle")
	if err != nil {
		t.Fatal(err)
	}
	defer idle.conn.Close()
	half, err := net.Dial("unix", srv.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer half.Close()
	if _, err := half.Write([]byte(`{"id":1,"op":"pi`)); err != nil {
		t.Fatal(err)
	}
	_ = half.SetReadDeadline(time.Now().Add(3 * time.Second))
	var b [64]byte
	start := time.Now()
	if _, err := half.Read(b[:]); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("a half-sent request was held: %v after %s", err, time.Since(start))
	}
	time.Sleep(2 * srv.LineTimeout)
	if _, err := idle.call("ping", nil); err != nil {
		t.Fatalf("an idle connection was closed: %v", err)
	}
}

// One agent connection runs at most agentInflightPerConn requests at
// once: past it the daemon reads its next request only when one ends.
func TestAgentInflightPerConnection(t *testing.T) {
	c, _, dir := newCore(t)
	srv := &Server{Core: c, Path: filepath.Join(dir, "s.sock"), uiPeer: func(Peer) bool { return false }}
	defer listen(t, srv)()
	rc, err := dialRaw(srv.Path, "busy")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.conn.Close()
	// Requests that wait 2 seconds each (a choice nobody answers), then a
	// ping: it is read only after one of them ends.
	for i := 0; i < agentInflightPerConn+2; i++ {
		args, _ := json.Marshal(map[string]any{"title": "t", "options": []Option{{ID: "a", Label: "A"}}, "wait": 2})
		b, _ := json.Marshal(Request{ID: int64(100 + i), Op: "choose", Args: args})
		if _, err := rc.conn.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	if _, err := rc.call("ping", nil); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 1500*time.Millisecond {
		t.Errorf("the ping was served after %s with %d requests running: no bound", d, agentInflightPerConn+2)
	}
	// Let the last waiting requests (read after the first ones ended) end
	// before the test's directory goes.
	_ = rc.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	last := fmt.Sprintf(`"id":%d`, 100+agentInflightPerConn+1)
	for {
		line, err := rc.r.ReadBytes('\n')
		if err != nil || strings.Contains(string(line), last) {
			break
		}
	}
}
