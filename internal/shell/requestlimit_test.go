package shell

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// endless is a reader of bytes without a newline that counts what it gave.
type endless struct{ n int }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	e.n += len(p)
	return len(p), nil
}

// readRequest stops at the bound: a peer that never sends a newline costs
// the bound (and one buffer), never more.
func TestReadRequestBound(t *testing.T) {
	src := &endless{}
	r := bufio.NewReaderSize(src, 1<<16)
	if _, err := readRequest(r, maxRequest); !errors.Is(err, errRequestTooLong) {
		t.Fatalf("err %v", err)
	}
	if src.n > maxRequest+2*(1<<16) {
		t.Fatalf("read %d bytes for a bound of %d", src.n, maxRequest)
	}
	// A line at the bound is read; one byte more is refused.
	exact := append(bytes.Repeat([]byte("a"), maxRequest-1), '\n')
	got, err := readRequest(bufio.NewReaderSize(bytes.NewReader(exact), 1<<16), maxRequest)
	if err != nil || len(got) != maxRequest {
		t.Fatalf("a line at the bound: %d %v", len(got), err)
	}
	over := append(bytes.Repeat([]byte("a"), maxRequest), '\n')
	if _, err := readRequest(bufio.NewReaderSize(bytes.NewReader(over), 1<<16), maxRequest); !errors.Is(err, errRequestTooLong) {
		t.Fatalf("a line over the bound: %v", err)
	}
	// Two lines in a row come back one by one.
	two := bufio.NewReaderSize(strings.NewReader("{\"op\":\"a\"}\n{\"op\":\"b\"}\n"), 16)
	for _, want := range []string{"{\"op\":\"a\"}\n", "{\"op\":\"b\"}\n"} {
		if got, err := readRequest(two, maxRequest); err != nil || string(got) != want {
			t.Fatalf("got %q %v", got, err)
		}
	}
	if _, err := readRequest(two, maxRequest); err != io.EOF {
		t.Fatalf("end: %v", err)
	}
}

// On the socket: an agent that streams bytes without a newline is cut off
// after 1 MiB; the shell UI keeps its larger limit, and is cut off past it.
func TestRequestLimitPerRole(t *testing.T) {
	c, _, dir := newCore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sock := filepath.Join(dir, "s.sock")
	srv := &Server{Core: c, Path: sock, UI: UICheck{Mode: UICheckInsecure}}
	go srv.Listen(ctx)
	for i := 0; i < 50; i++ {
		if conn, err := net.Dial("unix", sock); err == nil {
			conn.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// closedAfter streams up to total bytes without a newline and reports
	// how many were written before the daemon closed the connection.
	closedAfter := func(conn net.Conn, total int) (int, bool) {
		chunk := bytes.Repeat([]byte("x"), 64<<10)
		written := 0
		_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
		for written < total {
			n, err := conn.Write(chunk)
			written += n
			if err != nil {
				return written, true
			}
		}
		// Everything was taken: the daemon still has to close it.
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err := conn.Read(make([]byte, 1))
		return written, err == io.EOF
	}

	agent, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	written, closed := closedAfter(agent, 64<<20)
	if !closed || written >= 64<<20 {
		t.Fatalf("an agent wrote %d bytes without a newline, closed %v", written, closed)
	}
	// The socket's buffers take a few MiB at most beyond the bound.
	if written > maxRequest+8<<20 {
		t.Fatalf("an agent wrote %d bytes before the daemon closed", written)
	}

	// The shell UI: a 4 MiB request is read and answered.
	ui := dialT(t, sock, "ui")
	if r := ui.call("hello", map[string]any{"role": RoleUI}); !r.OK {
		t.Fatalf("hello: %v", r.Error)
	}
	big := map[string]any{"n": 1, "pad": strings.Repeat("y", 4<<20)}
	if r := ui.call("activity", big); !r.OK {
		t.Fatalf("a 4 MiB request from the shell UI: %v", r.Error)
	}
	// Past its own bound it is cut off too.
	written, closed = closedAfter(ui.c, 80<<20)
	if !closed || written > maxUIRequest+8<<20 {
		t.Fatalf("the shell UI wrote %d bytes without a newline, closed %v", written, closed)
	}

	// An agent's request just under 1 MiB still works.
	ag := dialT(t, sock, "")
	pad := strings.Repeat("z", maxRequest-200)
	raw, _ := json.Marshal(map[string]any{"n": 1, "pad": pad})
	b, _ := json.Marshal(Request{ID: 9, Op: "activity", Args: raw})
	if len(b)+1 > maxRequest {
		t.Fatalf("test request of %d bytes", len(b))
	}
	ag.c.Write(append(b, '\n'))
	line, err := ag.r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var rep Reply
	if json.Unmarshal(line, &rep) != nil || !rep.OK || rep.ID != 9 {
		t.Fatalf("reply %s", line)
	}
}
