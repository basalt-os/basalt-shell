package shell

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/netman"
	"github.com/basalt-os/basalt-shell/internal/skills"
)

// dispatchedOps lists every op the daemon dispatches, read from the
// source: the string cases of the switches on req.Op (and req.Op ==
// comparisons) in session.handle and the functions it hands op families
// to. A new op shows up here without anyone listing it.
func dispatchedOps(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	funcs := map[string]bool{"handle": true, "shotOp": true, "handleNetwork": true}
	seen := map[string]bool{}
	for _, f := range []string{"server.go", "screenshot.go"} {
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || !funcs[fd.Name.Name] {
				continue
			}
			isReqOp := func(e ast.Expr) bool {
				sel, ok := e.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Op" {
					return false
				}
				id, ok := sel.X.(*ast.Ident)
				return ok && id.Name == "req"
			}
			lit := func(e ast.Expr) {
				if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
					if s, err := strconv.Unquote(b.Value); err == nil {
						seen[s] = true
					}
				}
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SwitchStmt:
					if x.Tag == nil || !isReqOp(x.Tag) {
						return true
					}
					for _, st := range x.Body.List {
						for _, e := range st.(*ast.CaseClause).List {
							lit(e)
						}
					}
				case *ast.BinaryExpr:
					if (x.Op == token.EQL || x.Op == token.NEQ) && isReqOp(x.X) {
						lit(x.Y)
					}
				}
				return true
			})
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Markers: the person's names and words, and another agent's, seeded in
// the daemon's state. None may reach an agent through any op.
const (
	mkNet        = "MARKER-NET-Acme-Office-VPN"
	mkFile       = "/home/p/Private/MARKER-FILE-bank.ovpn"
	mkTranscript = "MARKER-TRANSCRIPT the words the person said"
	mkTitle      = "MARKER-TITLE Inbox of the person"
	mkMail       = "MARKER-MAIL lawyer@example.com"
	mkAccount    = "MARKER-ACCOUNT-work"
	mkSerial     = "MARKERSERIAL4242"
	mkPerson     = "MARKER-PERSON the command bar words"
	mkOther      = "MARKER-OTHER-AGENT plan of agent B"
	mkReason     = "MARKER-REASON agent B's reason"
	mkSite       = "marker-site.example.org"
	mkShot       = "/home/p/Pictures/MARKER-SHOT.png"
)

var agentOpMarkers = []string{"MARKER", strings.ToLower("MARKER"), mkSerial, mkSite, mkMail}

// agentOpCalls are the arguments each op is called with as an agent, in
// order (several sets for an op that reads different things by its
// arguments). The keys are the decision: an op that is not here fails
// the test until someone decides what agents read of it.
func agentOpCalls(personID, otherID string) map[string][]any {
	none := []any{nil}
	ids := []any{map[string]any{"id": personID}, map[string]any{"id": otherID}}
	waits := []any{map[string]any{"id": personID, "wait": 1}, map[string]any{"id": otherID, "wait": 1}}
	return map[string][]any{
		"ping": none, "state": none, "desktop": none, "theme": none, "actions": none,
		"apps":     {nil, map[string]any{"query": "a"}},
		"activity": {map[string]any{"n": 500}, nil},
		"pending":  none, "proposal": ids, "wait": waits,
		"propose": {map[string]any{"request": "agent A's own request", "calls": []Call{{Action: "theme.switch", Args: map[string]any{"mode": "light"}}}}},
		"plan":    {map[string]any{"request": "agent A's own plan", "steps": []Call{{Action: "notification.show", Args: map[string]any{"summary": "a"}}, {Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}}}},
		"execute": none, "decide": ids, "edit": ids, "gate": none,
		"assistant.submit": ids, "ask": {map[string]any{"text": "x"}},
		"ask.open":      {map[string]any{"text": "what does this setting do?"}},
		"theme.save_as": none, "reload": none,
		"choose": {map[string]any{"title": "t", "options": []Option{{ID: "a", Label: "A"}}, "wait": 1}},
		"chosen": ids, "assistant.pending": none, "assistant.dismiss": ids, "assistant.show": ids,
		"assistant.apply": ids, "assistant.ignore": ids,
		"snapshots.state": none, "snapshots.changes": {map[string]any{"snapshot": 2}}, "snapshots.propose": {map[string]any{"op": "delete", "snapshots": []int{2}}}, "snapshots.keep": {map[string]any{"snapshot": 2}},
		"drivers.state": none, "drivers.progress": none, "drivers.mok": none,
		"drivers.propose": none, "drivers.rollback": none, "drivers.remove": none,
		"updates.restart": none, "updates.progress": none, "updates.state": none, "channels.state": none,
		"updates.check": none, "updates.propose": none, "updates.rollback": none, "channels.propose": none,
		"network.status": none, "network.state": none,
		// Mouse and touchpad, Bluetooth: agents read the coarse status
		// only (no device names or addresses); the rest is the person's.
		"pointer.status": none, "pointer.state": none, "pointer.set": {map[string]any{"touchpad": map[string]any{"off": true}}},
		"pointer.touchpad": {map[string]any{"op": "off"}},
		"bluetooth.status": none, "bluetooth.state": none, "bluetooth.questions": none,
		"bluetooth.power": {map[string]any{"on": false}}, "bluetooth.discoverable": {map[string]any{"on": true}},
		"bluetooth.scan": {map[string]any{"on": true}}, "bluetooth.pair": {map[string]any{"device": "dev_AA_BB_CC_DD_EE_FF"}},
		"bluetooth.connect": none, "bluetooth.disconnect": none, "bluetooth.forget": none, "bluetooth.trust": none,
		"bluetooth.untrust": none, "bluetooth.cancel": none, "bluetooth.answer": {map[string]any{"id": "bt-1", "accept": true, "value": "0000"}},
		// The system's date and time: the person's alone, read or changed.
		"datetime.state": none, "datetime.zones": none, "datetime.ntp": {map[string]any{"on": false}},
		"datetime.timezone": {map[string]any{"zone": "UTC"}}, "datetime.time": {map[string]any{"date": "2027-01-02", "time": "10:00"}},
		// The screen lock times: anyone reads them; only the person changes them.
		"idle.state": none, "idle.set": {map[string]any{"lock_minutes": 0}},
		"network.connect": none, "network.disconnect": none, "network.forget": none, "network.autoconnect": none,
		"network.wifi.connect": none, "network.wifi.radio": none, "network.wifi.scan": none, "network.airplane": none,
		"network.import": none, "network.settings": none, "network.secrets.answer": none, "network.secrets.cancel": none,
		"fallback.state": none, "fallback.propose": none,
		"keyboard.state": none, "keyboard.layouts": none, "keyboard.indicator": none,
		"keyboard.set": none, "keyboard.switch": none, "keyboard.system": none,
		"displays.state": none, "displays.apply": none, "displays.main": none, "displays.keep": none, "displays.revert": none,
		"panel.state": none, "panel.set": none, "update.state": none,
		"dock.state": none, "dock.set": none, "dock.pin": none, "dock.unpin": none, "dock.move": none,
		"dock.activate": none, "dock.launch": none, "dock.close": none,
		// The person's notifications: agents neither resolve their senders
		// nor click them.
		"notification.app":      {map[string]any{"desktop_entry": "org.example.Chat", "app_name": mkPerson}},
		"notification.activate": {map[string]any{"app": "org.example.Chat", "kind": "default", "action": "default", "name": mkPerson}},
		"grid.key":              {map[string]any{"key": "7"}}, "grid.state": none, "pointer.refresh": none,
		// config.errors: sway's report on its config, the shell UI's only.
		"config.errors": {map[string]any{"text": "Error on line 1 (/x) 'y': z"}}, "ui.state": none,
		"toplevels":   none,
		"capture":     {map[string]any{"wait": 1}},
		"input":       {map[string]any{"kind": "key", "keys": "Return"}},
		"control":     none,
		"voice.press": none, "voice.release": none, "voice.cancel": none, "voice.ask": none,
		"voice.settings": none, "voice.settings.set": none, "voice.status": none,
		"models": none, "models.list": none, "models.download": none, "models.dismiss": none,
		"models.retry": none, "models.cancel": none, "models.remove": none,
		// The person's voices: agents neither list the catalog nor add,
		// import, remove, test or cancel; voice.status says only whether
		// answers are spoken.
		"voices": none, "voices.list": none, "voices.catalog": {map[string]any{"lang": "pt-BR"}},
		"voices.add": {map[string]any{"key": "pt_BR-faber-medium"}}, "voices.import": {map[string]any{"path": mkFile}},
		"voices.remove": {map[string]any{"name": "pt_BR-faber-medium"}}, "voices.test": {map[string]any{"name": "en_US-ljspeech-medium"}},
		"voices.cancel": {map[string]any{"key": "pt_BR-faber-medium"}},
		"grants":        none, "grant.revoke": none, "audit.verify": none,
		"shot.begin": none, "shot.plan": none, "shot.finish": {map[string]any{"id": "x"}}, "shot.cancel": none,
		"shortcuts.state": none, "shortcuts.set": none,
		"settings.launch": {map[string]any{"page": "network"}}, "settings.close": none, "settings.focus": none,
		"settings.confirm": none, "settings.confirmed": none, "settings.relay": none, "ui.relay": {map[string]any{"kind": "recorded", "key": "region"}},
		// Problem reports are the person's: agents neither read nor send them.
		"crash.list": none, "crash.preview": {map[string]any{"id": "0123456789ab"}}, "crash.report": {map[string]any{"id": "0123456789ab"}},
		"crash.save": none, "crash.later": none, "crash.never": none, "crash.link": none, "crash.settings": {map[string]any{"enabled": false}},
		// Last: it ends agent B's control session.
		"control.stop": none,
	}
}

// An agent calls every op the daemon dispatches, with the person's
// networks, files, words, windows, mail, monitors and another agent's
// requests in the state: none of them comes back, in a result or in an
// error.
func TestAgentOpsReadNoMarkers(t *testing.T) {
	c, fk, dir := newCore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := netSession(c, RoleUI)
	a := &session{s: &Server{Core: c}, role: RoleAgent, pid: 100, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}
	b := &session{s: &Server{Core: c}, role: RoleAgent, pid: 200, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}

	// Networks and files in the activity log, and a password request
	// waiting for the person.
	c.netAudit(actNetImport, "network.import", map[string]any{"file": mkFile, "type": "openvpn", "connection": mkNet}, nil)
	c.netAudit(actNetWifiJoin, "wifi.connect", map[string]any{"ssid": mkNet, "new": true}, nil)
	go func() {
		_, _ = c.AskSecrets(ctx, netman.Prompt{ID: "s-9", UUID: "u-9", Connection: mkNet, Kind: "vpn",
			Fields: []netman.Field{{Key: "password", Label: "Password:", Secret: true}}})
	}()
	// What the microphone heard and the window it types into.
	c.setVoice(VoiceState{State: "dictation", Text: mkTranscript, Target: mkTitle, Note: mkTitle, Error: mkTranscript, Mode: "dictation", Proposal: "p-voice"})
	// Mail the assistant sent, a screenshot the person saved.
	_, _ = c.Audit.Append(actSkill, "apply", "assistant", "mail sent to "+mkMail, map[string]any{"to": mkMail})
	_, _ = c.Audit.Append(actScreenshot, "apply", "ui", "saved "+mkShot, map[string]any{"path": mkShot})
	// The assistant's grants: a folder, a mailbox, a site.
	folder := filepath.Join(dir, "MARKER-FOLDER")
	c.Skills = &skills.Engine{Store: skills.NewStore()}
	c.Skills.Store.Add(skills.GrantFolder, folder, "MARKER-FOLDER-LABEL", "ui", time.Hour)
	c.Skills.Store.Add(skills.GrantMailbox, mkAccount, mkAccount+" mail (INBOX)", "ui", time.Hour)
	c.Skills.Store.Add(skills.GrantSite, mkSite, mkSite, "ui", time.Hour)
	// A monitor's serial number, kept as the panel's display.
	fk.Outs = []compositor.Output{
		{Name: "eDP-1", Rect: compositor.Rect{W: 1920, H: 1200}, Scale: 1, Focused: true},
		{Name: "DP-1", Rect: compositor.Rect{X: 1920, W: 2560, H: 1440}, Scale: 1, Make: "Dell Inc.", Model: "DELL U2720Q", Serial: mkSerial},
	}
	fk.Disps = []compositor.Display{{Name: "DP-1", Make: "Dell Inc.", Model: "DELL U2720Q", Serial: mkSerial, Enabled: true, Scale: 1, Transform: "normal"}}
	// The person's touchpad and mouse, by name.
	fk.Pointers = []compositor.InputDevice{{ID: "1:2:MARKER-DEVICE-Touchpad", Name: "MARKER-DEVICE Touchpad", Kind: "touchpad", Vendor: 1, Product: 2, SendEvents: "enabled"},
		{ID: "3:4:MARKER-DEVICE-Mouse", Name: "MARKER-DEVICE Mouse", Kind: "mouse", Vendor: 3, Product: 4}}
	if _, err := netCall(ui, "panel.set", map[string]any{"display": "DP-1"}); err != nil {
		t.Fatal(err)
	}
	// The person's words in the command bar, as a proposal and a record.
	pp, err := c.Propose(ctx, Meta{Origin: "commandbar", Actor: "commandbar", Request: mkPerson}, []Call{{Action: "theme.switch", Args: map[string]any{"mode": "light"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Audit.Append(actCommandBar, "ask", "commandbar", mkPerson, map[string]any{"backend": "rules"})
	// Agent B: the same label as A, another process. Its request and the
	// reason of its control session.
	got, err := netCall(b, "propose", map[string]any{"request": mkOther, "calls": []Call{{Action: "notification.show", Args: map[string]any{"summary": mkOther, "body": mkOther}}}})
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := got.(map[string]any)
	if pb == nil {
		js, _ := json.Marshal(got)
		var m map[string]any
		_ = json.Unmarshal(js, &m)
		pb = m
	}
	otherID, _ := pb["id"].(string)
	if _, err := c.startControl(b.meta("mcp", ""), 5, true, true, mkReason); err != nil {
		t.Fatal(err)
	}

	calls := agentOpCalls(pp.ID, otherID)
	ops := dispatchedOps(t)
	if len(ops) < 100 {
		t.Fatalf("found only %d ops in the dispatch: %v", len(ops), ops)
	}
	known := map[string]bool{}
	for _, op := range ops {
		known[op] = true
		if _, ok := calls[op]; !ok {
			t.Errorf("op %q is dispatched but not decided here: decide what agents read of it (agentview.go) and add it to agentOpCalls", op)
		}
	}
	for op := range calls {
		if !known[op] {
			t.Errorf("op %q is in agentOpCalls but the daemon does not dispatch it", op)
		}
	}
	order := append([]string(nil), ops...)
	sort.SliceStable(order, func(i, j int) bool { return order[j] == "control.stop" })
	for _, op := range order {
		for _, args := range calls[op] {
			res, err := netCall(a, op, args)
			js, _ := json.Marshal(res)
			text := string(js)
			if err != nil {
				text += " error: " + err.Error()
			}
			for _, m := range agentOpMarkers {
				if strings.Contains(text, m) {
					t.Errorf("an agent reads %q through %s %v: %s", m, op, args, text)
					break
				}
			}
			if strings.Contains(text, folder) {
				t.Errorf("an agent reads the granted folder through %s: %s", op, text)
			}
		}
	}

	// The shell UI still reads them (the filters are for agents only).
	for _, want := range []struct{ op, marker string }{
		{"voice.status", mkTranscript}, {"voice.status", mkTitle}, {"grants", mkAccount}, {"grants", folder},
		{"panel.state", mkSerial}, {"pending", mkPerson}, {"pending", mkOther},
	} {
		res, err := netCall(ui, want.op, nil)
		if err != nil {
			t.Fatal(err)
		}
		js, _ := json.Marshal(res)
		if want.op == "panel.state" {
			// The kept monitor's identity: make, model and serial.
			if !strings.Contains(string(js), "monitor") {
				t.Errorf("the shell UI does not read the panel's monitor: %s", js)
			}
			continue
		}
		if !strings.Contains(string(js), want.marker) {
			t.Errorf("the shell UI does not read %q through %s: %s", want.marker, want.op, js)
		}
	}
}

// Agent B, holding the control session, reads its own reason; agent A
// with the same label does not.
func TestControlReasonOwnOnly(t *testing.T) {
	c, _, _ := newCore(t)
	a := &session{s: &Server{Core: c}, role: RoleAgent, pid: 100, client: "mcp"}
	b := &session{s: &Server{Core: c}, role: RoleAgent, pid: 200, client: "mcp"}
	if _, err := c.startControl(b.meta("mcp", ""), 5, true, true, mkReason); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		ss   *session
		want bool
	}{{a, false}, {b, true}} {
		res, _ := netCall(x.ss, "control", nil)
		js, _ := json.Marshal(res)
		if strings.Contains(string(js), mkReason) != x.want {
			t.Errorf("%s reads the reason: %v (%s)", x.ss.actor(), !x.want, js)
		}
	}
}

// When the displays cannot be read, agents get a fixed text, not the
// compositor's message (which can name a monitor).
func TestDisplaysErrorForAgents(t *testing.T) {
	got := displaysForAgents(map[string]any{"error": "output DP-1 (Dell Inc. DELL U2720Q " + mkSerial + ") not responding", "displays": []any{}})
	js, _ := json.Marshal(got)
	if strings.Contains(string(js), mkSerial) || !strings.Contains(string(js), "error") {
		t.Fatalf("agents read %s", js)
	}
}
