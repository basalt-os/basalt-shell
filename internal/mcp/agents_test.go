package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/audit"
	"github.com/basalt-os/basalt-shell/internal/compositor/fake"
	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/hw"
	"github.com/basalt-os/basalt-shell/internal/shell"
	"github.com/basalt-os/basalt-shell/internal/theme"
)

// TestMain runs an MCP server on stdio instead of the tests when started
// as a helper process (BASALT_SHELL_MCP_HELPER): the `basalt-shell mcp`
// an agent starts, in a process of its own.
func TestMain(m *testing.M) {
	if sock := os.Getenv("BASALT_SHELL_MCP_HELPER"); sock != "" {
		s := &Server{Socket: sock, WaitSeconds: 1}
		if err := s.Run(context.Background(), os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(isolated(m))
}

// isolated runs the tests away from the machine's session and state: the
// shell core these tests start reads the desktop entries, the displays
// and the home directory, which differ on a developer's desktop.
func isolated(m *testing.M) int {
	root, err := os.MkdirTemp("", "basalt-mcp-test-")
	if err != nil {
		return 1
	}
	defer os.RemoveAll(root)
	sub := func(name string) string {
		p := filepath.Join(root, name)
		_ = os.MkdirAll(p, 0o700)
		return p
	}
	_ = os.Setenv("HOME", sub("home"))
	_ = os.Setenv("XDG_CONFIG_HOME", sub("home/.config"))
	_ = os.Setenv("XDG_RUNTIME_DIR", sub("run"))
	_ = os.Setenv("XDG_DATA_DIRS", sub("share"))
	_ = os.Unsetenv("XDG_DATA_HOME")
	for _, k := range []string{"SWAYSOCK", "NIRI_SOCKET", "WAYLAND_DISPLAY", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS",
		"DBUS_SYSTEM_BUS_ADDRESS", "BASALT_SHELL_SOCKET", "BASALT_GATE_SOCKET"} {
		_ = os.Unsetenv(k)
	}
	apps.FlatpakSystem = sub("flatpak")
	display.DRMDir = sub("drm")
	return m.Run()
}

// mcpProc is one MCP server process driven over its stdio.
type mcpProc struct {
	in  *json.Encoder
	out *bufio.Reader
	id  int
}

func startMCP(t *testing.T, sock string) *mcpProc {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "BASALT_SHELL_MCP_HELPER="+sock)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	return &mcpProc{in: json.NewEncoder(in), out: bufio.NewReader(out)}
}

// tool calls a tool and returns its text.
func (p *mcpProc) tool(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	p.id++
	_ = p.in.Encode(map[string]any{"jsonrpc": "2.0", "id": p.id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	ch := make(chan string, 1)
	go func() {
		line, _ := p.out.ReadString('\n')
		ch <- line
	}()
	var line string
	select {
	case line = <-ch:
	case <-time.After(30 * time.Second):
		t.Fatalf("no answer to %s", name)
	}
	var r struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(line), &r); err != nil || len(r.Result.Content) == 0 {
		t.Fatalf("%s: %v %s", name, err, line)
	}
	return r.Result.Content[0].Text
}

// Two agents, each with its own `basalt-shell mcp` (the same client
// label, "mcp"): each reads what it asked in full and the other's
// request only in its coarse form.
func TestTwoMCPAgentsDoNotReadEachOther(t *testing.T) {
	dir := t.TempDir()
	themes, _ := filepath.Abs("../../themes")
	st := theme.NewStore([]string{themes}, filepath.Join(dir, "cfg"))
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	lg, _ := audit.Open(filepath.Join(dir, "audit.jsonl"))
	core := shell.New(fake.New(), st, lg, hw.Report{}, filepath.Join(dir, "xdg"))
	core.ApplyApps = false
	sock := filepath.Join(dir, "s.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go (&shell.Server{Core: core, Path: sock, UI: shell.UICheck{Mode: shell.UICheckInsecure}}).Listen(ctx)
	time.Sleep(100 * time.Millisecond)

	a, b := startMCP(t, sock), startMCP(t, sock)
	secret := map[*mcpProc]string{a: "MARKER agent A asks this", b: "MARKER agent B asks this"}
	ids := map[*mcpProc]string{}
	for _, p := range []*mcpProc{a, b} {
		out := p.tool(t, "notification_show", map[string]any{"summary": secret[p], "body": secret[p]})
		var r struct {
			Proposal string `json:"proposal"`
		}
		_ = json.Unmarshal([]byte(out), &r)
		if r.Proposal == "" {
			t.Fatalf("no proposal: %s", out)
		}
		ids[p] = r.Proposal
	}
	for _, x := range []struct{ me, other *mcpProc }{{a, b}, {b, a}} {
		act := x.me.tool(t, "activity_recent", map[string]any{"n": 200})
		if !strings.Contains(act, secret[x.me]) {
			t.Errorf("an agent does not read its own request: %s", act)
		}
		if strings.Contains(act, secret[x.other]) {
			t.Errorf("an agent reads the other agent's request through activity_recent: %s", act)
		}
		if st := x.me.tool(t, "proposal_status", map[string]any{"id": ids[x.other]}); strings.Contains(st, secret[x.other]) {
			t.Errorf("an agent reads the other agent's proposal: %s", st)
		}
		if st := x.me.tool(t, "proposal_status", map[string]any{"id": ids[x.me]}); !strings.Contains(st, secret[x.me]) {
			t.Errorf("an agent does not read its own proposal: %s", st)
		}
	}
}
