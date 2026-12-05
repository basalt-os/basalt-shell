package shell

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/audit"
	"github.com/basalt-os/basalt-shell/internal/netman"
	"github.com/basalt-os/basalt-shell/internal/shot"
)

// The person's network, files and words do not reach agents through the
// activity log: an agent reading `activity` (the MCP tool
// activity_recent) or `state` after a VPN password prompt, a Wi-Fi join,
// a VPN import, a forgotten connection, a saved screenshot and a command
// bar request sees none of the names; the shell UI sees them all.
func TestActivityAgentsReadNoNames(t *testing.T) {
	c, _, _ := shotCore(t)
	ctx := context.Background()
	ui := netSession(c, RoleUI)
	agent := netSession(c, RoleAgent)

	// A VPN password prompt, answered by the person in the shell UI.
	events, unsub := c.Subscribe()
	defer unsub()
	p := netman.Prompt{ID: "s-0001", UUID: "u-acme", Connection: "ACME Corp VPN (Sao Paulo)", Kind: "vpn",
		Fields: []netman.Field{{Key: "password", Label: "Password:", Secret: true}, {Key: "challenge-response", Label: "Code:", Secret: true}}}
	done := make(chan error, 1)
	go func() { _, err := c.AskSecrets(ctx, p); done <- err }()
	waitEvent(t, events, "network-secrets")
	if _, err := netCall(ui, "network.secrets.answer", map[string]any{"id": p.ID, "values": map[string]string{"password": "pw", "challenge-response": "424242"}}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The records WifiConnect, NetworkForget and ImportVPN write (their
	// NetworkManager part needs a system bus).
	c.netAudit(actNetWifiJoin, "wifi.connect", map[string]any{"ssid": "HomeNet-5G-Apto42", "new": true}, nil)
	c.netAudit(actNetConnection, "network.forget", map[string]any{"connection": "Hotel Lobby Guest", "kind": "wifi"}, nil)
	c.netAudit(actNetImport, "network.import", map[string]any{"file": "client-bigbank.ovpn", "type": "openvpn", "connection": "BigBank Prod"}, nil)
	// A screenshot the person saves.
	res, err := c.ShotBegin(ctx, "region")
	if err != nil {
		t.Fatal(err)
	}
	id := res["id"].(string)
	sel := shot.RectF{X: 10, Y: 10, W: 100, H: 100}
	if _, err := c.ShotPlan(id, sel); err != nil {
		t.Fatal(err)
	}
	out, err := c.ShotDone(ctx, ShotFinish{ID: id, Selection: sel, Save: true, Kind: "region"})
	if err != nil {
		t.Fatal(err)
	}
	shotPath, _ := out["path"].(string)
	if shotPath == "" {
		t.Fatal("no screenshot saved")
	}
	// The person's words in the command bar.
	_, _ = c.Audit.Append(actCommandBar, "ask", "commandbar", "email the lawyer about the divorce", map[string]any{"backend": "rules"})

	names := []string{"ACME Corp VPN", "challenge-response", "HomeNet-5G-Apto42", "Hotel Lobby Guest", "client-bigbank.ovpn",
		"BigBank Prod", shotPath, filepath.Base(shotPath), "Screenshots", "lawyer", `"hash"`, `"prev"`}

	for _, read := range []struct {
		op   string
		args any
	}{{"activity", map[string]any{"n": 500}}, {"activity", nil}, {"state", nil}} {
		got, err := netCall(agent, read.op, read.args)
		if err != nil {
			t.Fatal(err)
		}
		js, _ := json.Marshal(got)
		for _, n := range names {
			if strings.Contains(string(js), n) {
				t.Errorf("an agent reads %q from %s: %s", n, read.op, js)
			}
		}
		if read.op == "activity" && read.args != nil {
			// The coarse forms are there: what happened, without names.
			for _, want := range []string{"a Wi-Fi network joined", "a VPN configuration imported",
				"a network connection changed", "a screenshot the person took", "a request typed in the command bar"} {
				if !strings.Contains(string(js), want) {
					t.Errorf("the agent's view lacks %q: %s", want, js)
				}
			}
			// The person's answer to the password request is not there at
			// all (its time says when a password was typed), and no
			// sequence number shows where it was.
			if strings.Contains(string(js), "network.secrets") || strings.Contains(string(js), "a network password request") {
				t.Errorf("an agent reads the password request's records: %s", js)
			}
			if strings.Contains(string(js), `"seq"`) {
				t.Errorf("an agent reads the log's sequence numbers: %s", js)
			}
		}
	}
	// The shell UI reads every record as written.
	got, err := netCall(ui, "activity", map[string]any{"n": 500})
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(got)
	for _, n := range []string{"ACME Corp VPN (Sao Paulo)", "HomeNet-5G-Apto42", "Hotel Lobby Guest", "client-bigbank.ovpn", "BigBank Prod", filepath.Base(shotPath), "lawyer", `"hash"`} {
		if !strings.Contains(string(js), n) {
			t.Errorf("the shell UI does not read %q: %s", n, js)
		}
	}
}

func waitEvent(t *testing.T, ch chan Event, name string) Event {
	t.Helper()
	for {
		select {
		case ev := <-ch:
			if ev.Event == name {
				return ev
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %s event", name)
		}
	}
}

// An agent reads its own requests and what became of them in full; the
// requests of another agent and the person's proposals (the command
// bar's words) only in their coarse forms.
func TestActivityAgentsOwnRecords(t *testing.T) {
	c, _, _ := newCore(t)
	ctx := context.Background()
	// The same label, as the shipped MCP server sends for every agent:
	// two processes are two agents all the same.
	a := &session{s: &Server{Core: c}, role: RoleAgent, pid: 100, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}
	b := &session{s: &Server{Core: c}, role: RoleAgent, pid: 200, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}
	propose := func(ss *session, request string) Proposal {
		t.Helper()
		got, err := netCall(ss, "propose", map[string]any{"request": request, "calls": []Call{{Action: "theme.switch", Args: map[string]any{"mode": "light"}}}})
		if err != nil {
			t.Fatal(err)
		}
		var p Proposal
		js, _ := json.Marshal(got)
		_ = json.Unmarshal(js, &p)
		return p
	}
	pa := propose(a, "secret plan of agent A")
	pb := propose(b, "secret plan of agent B")
	if _, err := c.DecideEdited(ctx, pa.ID, false, "ui", nil); err != nil {
		t.Fatal(err)
	}
	// The person's own proposal from the command bar.
	pp, err := c.Propose(ctx, Meta{Origin: "commandbar", Actor: "commandbar", Request: "the person's own words"}, []Call{{Action: "theme.switch", Args: map[string]any{"mode": "light"}}})
	if err != nil {
		t.Fatal(err)
	}

	read := func(ss *session, op string, args any) string {
		t.Helper()
		got, err := netCall(ss, op, args)
		if err != nil {
			t.Fatal(err)
		}
		js, _ := json.Marshal(got)
		return string(js)
	}
	actA := read(a, "activity", map[string]any{"n": 100})
	if !strings.Contains(actA, "secret plan of agent A") {
		t.Errorf("agent A does not read its own request: %s", actA)
	}
	if strings.Contains(actA, "secret plan of agent B") || strings.Contains(actA, "the person's own words") {
		t.Errorf("agent A reads another's request: %s", actA)
	}
	// The person's decline of A's proposal names A: A reads it in full.
	var recs []AgentRecord
	_ = json.Unmarshal([]byte(actA), &recs)
	declined := false
	for _, r := range recs {
		if r.Type == "decline" && r.Data["proposal"] == pa.ID && !r.Coarse {
			declined = true
		}
	}
	if !declined {
		t.Errorf("agent A does not read the decision on its proposal: %s", actA)
	}
	actB := read(b, "activity", map[string]any{"n": 100})
	if !strings.Contains(actB, "secret plan of agent B") || strings.Contains(actB, "secret plan of agent A") {
		t.Errorf("agent B's view: %s", actB)
	}
	// Proposals: in full to the agent that asked, coarse to anyone else.
	for _, op := range []string{"pending", "state"} {
		js := read(a, op, nil)
		if strings.Contains(js, "secret plan of agent B") || strings.Contains(js, "the person's own words") {
			t.Errorf("agent A reads another's proposal through %s: %s", op, js)
		}
		if !strings.Contains(js, pb.ID) || !strings.Contains(js, pp.ID) {
			t.Errorf("agent A does not see that the proposals exist (%s): %s", op, js)
		}
	}
	if js := read(a, "proposal", map[string]any{"id": pp.ID}); strings.Contains(js, "the person's own words") || !strings.Contains(js, `"coarse":true`) {
		t.Errorf("agent A reads the person's proposal: %s", js)
	}
	if js := read(a, "wait", map[string]any{"id": pb.ID, "wait": 1}); strings.Contains(js, "secret plan of agent B") {
		t.Errorf("agent A reads agent B's proposal through wait: %s", js)
	}
	if js := read(b, "proposal", map[string]any{"id": pb.ID}); !strings.Contains(js, "secret plan of agent B") {
		t.Errorf("agent B does not read its own proposal: %s", js)
	}
	ui := netSession(c, RoleUI)
	if js := read(ui, "pending", nil); !strings.Contains(js, "the person's own words") || !strings.Contains(js, "secret plan of agent B") {
		t.Errorf("the shell UI does not read every proposal: %s", js)
	}
}

// Records of an unknown kind (written by an older version) reach agents
// with no text and no data.
func TestActivityUnknownKind(t *testing.T) {
	r := audit.Record{Seq: 7, Type: "ui", Actor: "ui", Text: "wifi.connect", Data: map[string]any{"ssid": "Old Home", "ok": true}, Hash: "h", Prev: "p"}
	v, _ := agentView("agent:x", r)
	js, _ := json.Marshal(v)
	if strings.Contains(string(js), "Old Home") || strings.Contains(string(js), "wifi.connect") || v.Data != nil || !v.Coarse || v.Text != unknownKindText {
		t.Fatalf("an old record reaches agents: %s", js)
	}
}

// Every record the daemon writes names a kind whose agent view was
// decided: a call to Append (or to netAudit) with a literal, a variable or
// a kind that has no rule fails here. Add the kind to activity.go with
// its rule (shown in full to the agent it names? which text and data keys
// in the coarse form?) instead of loosening this test.
func TestActivityKindsDecided(t *testing.T) {
	fset := token.NewFileSet()
	kindsFile, err := parser.ParseFile(fset, "activity.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	consts := map[string]audit.Kind{}
	for _, d := range kindsFile.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			vs := sp.(*ast.ValueSpec)
			sel, ok := vs.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Kind" {
				continue
			}
			for i, n := range vs.Names {
				lit := vs.Values[i].(*ast.BasicLit)
				v, _ := strconv.Unquote(lit.Value)
				consts[n.Name] = audit.Kind(v)
			}
		}
	}
	seen := map[audit.Kind]string{}
	for name, k := range consts {
		if other, dup := seen[k]; dup {
			t.Errorf("kinds %s and %s share the value %q", name, other, k)
		}
		seen[k] = name
		if _, ok := activityRules[k]; !ok {
			t.Errorf("kind %s (%q) has no agent view in activityRules", name, k)
		}
	}
	// Keys whose values name networks, files, people, devices or words.
	named := []string{"ssid", "connection", "file", "path", "fields", "request", "text", "title", "to", "subject",
		"names", "display", "monitor", "displays", "hardware", "exe", "context", "reason", "error", "calls", "previews", "diff", "result", "grant"}
	for k, r := range activityRules {
		if _, ok := seen[k]; !ok {
			t.Errorf("rule for %q has no kind constant", k)
		}
		if strings.TrimSpace(r.Coarse) == "" || strings.ContainsAny(r.Coarse, "%{}") {
			t.Errorf("kind %q: coarse text %q", k, r.Coarse)
		}
		for _, key := range r.Keep {
			for _, n := range named {
				if key == n {
					t.Errorf("kind %q keeps %q in its coarse form, a key that carries names", k, key)
				}
			}
		}
	}

	// Every call site in the module.
	root := filepath.Join("..", "..")
	calls := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Contains(src, []byte("Append(")) && !bytes.Contains(src, []byte("netAudit(")) {
			return nil
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}
		if f.Name.Name == "audit" {
			return nil
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				isAudit := false
				switch sel.Sel.Name {
				case "Append":
					// c.Audit.Append, s.Core.Audit.Append, p.c.Audit.Append
					if x, ok := sel.X.(*ast.SelectorExpr); ok && x.Sel.Name == "Audit" {
						isAudit = true
					}
				case "netAudit":
					isAudit = true
				}
				if !isAudit {
					return true
				}
				calls++
				pos := fset.Position(call.Pos())
				if len(call.Args) == 0 {
					t.Errorf("%s: no kind", pos)
					return true
				}
				id, ok := call.Args[0].(*ast.Ident)
				if !ok {
					t.Errorf("%s: the kind is not a constant of activity.go", pos)
					return true
				}
				if _, ok := consts[id.Name]; ok {
					return true
				}
				// netAudit forwards its own kind parameter.
				if fn.Name.Name == "netAudit" && id.Name == "kind" {
					return true
				}
				t.Errorf("%s: kind %s is not a constant of activity.go", pos, id.Name)
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls < 100 {
		t.Fatalf("only %d audit calls found: the scan no longer sees them", calls)
	}
}
