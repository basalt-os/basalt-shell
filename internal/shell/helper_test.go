package shell

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Helper processes: tests that need the kernel to report different peers
// start the test binary again with BASALT_SHELL_TEST_HELPER set (TestMain
// runs runHelper instead of the tests). Each helper is a process of its
// own, so the daemon sees another PID, start time and identity.

func runHelper(kind string) int {
	sock := os.Getenv("BASALT_SHELL_TEST_SOCK")
	switch kind {
	case "agent":
		return helperAgent(sock, os.Getenv("BASALT_SHELL_TEST_LABEL"), os.Getenv("BASALT_SHELL_TEST_REQUEST"))
	case "flood":
		n, _ := strconv.Atoi(os.Getenv("BASALT_SHELL_TEST_CONNS"))
		size, _ := strconv.Atoi(os.Getenv("BASALT_SHELL_TEST_SIZE"))
		return helperFlood(sock, n, size)
	}
	fmt.Fprintln(os.Stderr, "unknown helper", kind)
	return 2
}

// rawClient is a minimal client of the daemon's socket.
type rawClient struct {
	conn net.Conn
	r    *bufio.Reader
	id   int64
}

func dialRaw(sock, label string) (*rawClient, error) {
	c, err := net.Dial("unix", sock)
	if err != nil {
		return nil, err
	}
	rc := &rawClient{conn: c, r: bufio.NewReader(c)}
	if _, err := rc.call("hello", map[string]any{"role": RoleAgent, "client": label}); err != nil {
		c.Close()
		return nil, err
	}
	return rc, nil
}

func (rc *rawClient) call(op string, args any) (json.RawMessage, error) {
	rc.id++
	raw, _ := json.Marshal(args)
	b, _ := json.Marshal(Request{ID: rc.id, Op: op, Args: raw})
	if _, err := rc.conn.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	for {
		line, err := rc.r.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var rep struct {
			ID     int64           `json:"id"`
			OK     bool            `json:"ok"`
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		}
		if json.Unmarshal(line, &rep) != nil || rep.ID != rc.id {
			continue
		}
		if !rep.OK {
			return nil, errors.New(rep.Error)
		}
		return rep.Result, nil
	}
}

// helperAgent proposes with its request text, says "ready ID", waits for
// a line on stdin, then prints what it reads of the activity log and the
// pending proposals as one JSON line.
func helperAgent(sock, label, request string) int {
	rc, err := dialRaw(sock, label)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	res, err := rc.call("propose", map[string]any{"request": request, "calls": []Call{{Action: "theme.switch", Args: map[string]any{"mode": "light"}}}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(res, &p)
	fmt.Printf("ready %s\n", p.ID)
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		return 1
	}
	act, err1 := rc.call("activity", map[string]any{"n": 500})
	pend, err2 := rc.call("pending", nil)
	if err := errors.Join(err1, err2); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	out, _ := json.Marshal(map[string]json.RawMessage{"activity": act, "pending": pend})
	fmt.Printf("%s\n", out)
	return 0
}

// helperFlood opens n connections, writes size bytes without a newline
// on each, reports how many the daemon kept open ("open K"), and holds
// them until stdin closes.
func helperFlood(sock string, n, size int) int {
	var conns []net.Conn
	for i := 0; i < n; i++ {
		c, err := net.Dial("unix", sock)
		if err != nil {
			continue
		}
		conns = append(conns, c)
	}
	chunk := bytes.Repeat([]byte("x"), 64<<10)
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func(c net.Conn) {
			defer wg.Done()
			_ = c.SetWriteDeadline(time.Now().Add(3 * time.Second))
			for left := size; left > 0; {
				k := min(left, len(chunk))
				if _, err := c.Write(chunk[:k]); err != nil {
					return
				}
				left -= k
			}
		}(c)
	}
	wg.Wait()
	open := 0
	for _, c := range conns {
		_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		var b [1]byte
		_, err := c.Read(b[:])
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			open++
		}
	}
	fmt.Printf("open %d\n", open)
	_, _ = io.Copy(io.Discard, os.Stdin)
	for _, c := range conns {
		c.Close()
	}
	return 0
}

// helper is a running helper process.
type helper struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

func startHelper(t *testing.T, kind, sock string, env ...string) *helper {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), append([]string{"BASALT_SHELL_TEST_HELPER=" + kind, "BASALT_SHELL_TEST_SOCK=" + sock}, env...)...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &helper{cmd: cmd, in: in, out: bufio.NewReader(out)}
	t.Cleanup(func() {
		h.in.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	return h
}

// line reads the helper's next line of output.
func (h *helper) line(t *testing.T) string {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		s, _ := h.out.ReadString('\n')
		ch <- strings.TrimSpace(s)
	}()
	select {
	case s := <-ch:
		return s
	case <-time.After(30 * time.Second):
		t.Fatal("the helper process did not answer")
		return ""
	}
}

// listen serves srv on a socket in dir and waits until it accepts.
func listen(t *testing.T, srv *Server) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	go srv.Listen(ctx)
	for i := 0; i < 100; i++ {
		if conn, err := net.Dial("unix", srv.Path); err == nil {
			conn.Close()
			return cancel
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	t.Fatal("the server does not listen")
	return nil
}
