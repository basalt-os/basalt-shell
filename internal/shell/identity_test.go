package shell

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/audit"
)

// Two agent processes that both call themselves "mcp" (the label the
// shipped MCP server sends) are two agents: each reads its own request in
// full and the other's only in its coarse form, through the activity log
// and the pending proposals.
func TestAgentsSameLabelAreTold(t *testing.T) {
	c, _, dir := newCore(t)
	srv := &Server{Core: c, Path: filepath.Join(dir, "s.sock"), UI: UICheck{Mode: UICheckInsecure}}
	defer listen(t, srv)()
	reqs := []string{"secret plan of agent A", "secret plan of agent B"}
	var hs []*helper
	for _, r := range reqs {
		h := startHelper(t, "agent", srv.Path, "BASALT_SHELL_TEST_LABEL=mcp", "BASALT_SHELL_TEST_REQUEST="+r)
		if l := h.line(t); !strings.HasPrefix(l, "ready ") {
			t.Fatalf("helper: %q", l)
		}
		hs = append(hs, h)
	}
	for i, h := range hs {
		if _, err := h.in.Write([]byte("go\n")); err != nil {
			t.Fatal(err)
		}
		out := h.line(t)
		var got struct {
			Activity []AgentRecord    `json:"activity"`
			Pending  []map[string]any `json:"pending"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("helper %d: %v: %s", i, err, out)
		}
		own, other := reqs[i], reqs[1-i]
		if !strings.Contains(out, own) {
			t.Errorf("agent %d does not read its own request: %s", i, out)
		}
		if strings.Contains(out, other) {
			t.Errorf("agent %d reads the other agent's request (same label, another process): %s", i, out)
		}
		// The actors carry the label and an identity from the kernel.
		for _, r := range got.Activity {
			if strings.HasPrefix(r.Actor, "agent:") && !strings.HasPrefix(r.Actor, "agent:mcp#") {
				t.Errorf("actor %q", r.Actor)
			}
		}
	}
}

// The identity is the process: its id and its start time (a later
// process with the same id is another agent), read from /proc/PID/stat
// whatever its command name holds.
func TestProcessIdentity(t *testing.T) {
	dir := t.TempDir()
	old := peerProc
	peerProc = dir
	defer func() { peerProc = old }()
	_ = os.MkdirAll(filepath.Join(dir, "4242"), 0o755)
	// A command name with spaces and parentheses, as a process may choose.
	stat := "4242 (evil) 1 2 (x) S 1 4242 4242 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 987654 1000000 100\n"
	_ = os.WriteFile(filepath.Join(dir, "4242", "stat"), []byte(stat), 0o644)
	st, err := processStart(4242)
	if err != nil || st != 987654 {
		t.Fatalf("start %d %v", st, err)
	}
	if identityOf(4242, 987654) == identityOf(4242, 987655) {
		t.Fatal("a reused process id gives the same identity")
	}
	if identityOf(4242, 987654) != identityOf(4242, 987654) || len(identityOf(1, 1)) != 12 {
		t.Fatal("identity not stable")
	}
	if _, err := processStart(4243); err == nil {
		t.Fatal("a missing process has a start time")
	}
}

// On a real socket the daemon reads this process's own start time.
func TestPeerInfoIdentity(t *testing.T) {
	dir := t.TempDir()
	l, err := net.Listen("unix", filepath.Join(dir, "p.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := net.Dial("unix", filepath.Join(dir, "p.sock"))
		if err == nil {
			defer c.Close()
			var b [1]byte
			_, _ = c.Read(b[:])
		}
	}()
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	p, err := peerInfo(conn.(*net.UnixConn))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := processStart(os.Getpid())
	if p.PID != os.Getpid() || p.Start != want || p.Ident != identityOf(os.Getpid(), want) {
		t.Fatalf("peer %+v, start want %d", p, want)
	}
}

// Records written before identities (actor "agent:mcp (basalt_agent_mcp_t)")
// still verify, and no agent reads them in full: no actor of an agent
// connection has that form any more.
func TestOldAgentRecordsStayCoarse(t *testing.T) {
	c, _, dir := newCore(t)
	old := "agent:mcp (basalt_agent_mcp_t)"
	_, _ = c.Audit.Append(actProposal, "propose", old, "old secret request", map[string]any{"proposal": "p-old", "actor": old})
	_, _ = c.Audit.Append(actProposal, "decline", "ui", "declined", map[string]any{"proposal": "p-old", "actor": old})
	ss := &session{s: &Server{Core: c}, role: RoleAgent, pid: 77, client: "mcp", ident: identityOf(77, 1), peer: Peer{Type: "basalt_agent_mcp_t"}}
	if a := ss.actor(); a == old || !strings.HasPrefix(a, "agent:mcp#") {
		t.Fatalf("actor %q", a)
	}
	got, err := netCall(ss, "activity", map[string]any{"n": 50})
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(got)
	if strings.Contains(string(js), "old secret request") {
		t.Errorf("a new agent reads an old agent's record: %s", js)
	}
	if n, err := audit.Verify(filepath.Join(dir, "audit.jsonl")); err != nil || n < 2 {
		t.Fatalf("chain: %d %v", n, err)
	}
	// A label cannot make one actor look like another's.
	for _, label := range []string{"mcp#" + ss.ident, "mcp (basalt_agent_mcp_t)", "x y", "a(b)"} {
		if s := sanitizeClient(label); strings.ContainsAny(s, "# ()") {
			t.Errorf("label %q kept as %q", label, s)
		}
	}
	// The approval gate still names the agent by its label.
	if n := agentName(ss.actor()); n != "mcp" {
		t.Errorf("gate name %q", n)
	}
}

// A control session belongs to the process that asked for it: a later
// process that gets the same process id (another start time, so another
// identity) cannot use it.
func TestControlSessionBoundToIdentity(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	c.KeyCombo = func(context.Context, string) error { return nil }
	if err := fk.Focus(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	first := &session{s: &Server{Core: c}, role: RoleAgent, pid: 6161, client: "mcp", ident: identityOf(6161, 1000), peer: Peer{Type: "basalt_agent_mcp_t"}}
	reused := &session{s: &Server{Core: c}, role: RoleAgent, pid: 6161, client: "mcp", ident: identityOf(6161, 2000), peer: Peer{Type: "basalt_agent_mcp_t"}}
	if _, err := c.startControl(first.meta("mcp", ""), 2, true, true, "a form"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Input(ctx, reused.meta("mcp", ""), InputRequest{Kind: "key", Keys: "ctrl+s"}); err == nil {
		t.Fatal("a process with a reused id used the control session")
	}
	if _, err := c.Input(ctx, first.meta("mcp", ""), InputRequest{Kind: "key", Keys: "ctrl+s"}); err != nil {
		t.Fatalf("the session's own process: %v", err)
	}
}
