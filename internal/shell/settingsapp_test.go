package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// settingsServer serves a socket where this test binary may take the
// settings role (and not the ui role).
func settingsServer(t *testing.T, c *Core) string {
	t.Helper()
	exe, _ := os.Executable()
	sock := filepath.Join(t.TempDir(), "s.sock")
	srv := &Server{Core: c, Path: sock,
		UI:       UICheck{Mode: UICheckExe, Executables: []string{"no-such-ui"}},
		Settings: UICheck{Mode: UICheckExe, Executables: []string{filepath.Base(exe)}}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go srv.Listen(ctx)
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return sock
}

// The settings role: the person's settings changes, never a confirmation.
func TestSettingsRoleLimits(t *testing.T) {
	c, _, _ := newCore(t)
	sock := settingsServer(t, c)
	st := dialT(t, sock, "settings")
	if r := st.call("hello", map[string]any{"role": "settings", "client": "test"}); !r.OK {
		t.Fatalf("settings role: %s", r.Error)
	}
	// A settings connection cannot become the shell UI.
	if r := st.call("hello", map[string]any{"role": "ui"}); r.OK {
		t.Fatal("the settings connection took the ui role")
	}
	if !c.SettingsOpen() {
		t.Fatal("Settings not seen as open")
	}
	for _, op := range []string{"decide", "edit", "ask", "chosen", "assistant.apply", "assistant.submit", "assistant.ignore",
		"assistant.dismiss", "network.secrets.answer", "network.secrets.cancel", "voice.press", "voice.release", "voice.cancel", "voice.ask",
		"ui.state", "grid.key", "pointer.refresh", "keyboard.switch", "updates.restart", "grant.revoke", "settings.launch",
		"settings.close", "settings.confirmed", "ui.relay", "dock.activate", "dock.launch", "dock.close", "dock.pin",
		"shot.begin", "shot.finish"} {
		if r := st.call(op, map[string]any{"id": "p-1", "approve": true}); r.OK || !strings.Contains(r.Error, "only the shell UI") {
			t.Errorf("%s from Settings: %+v", op, r)
		}
	}
	// Only its pages' own typed actions run directly.
	for _, a := range []string{"window.close", "app.launch", "session.power", "notification.show", "settings.open"} {
		if r := st.call("execute", map[string]any{"calls": []map[string]any{{"action": a, "args": map[string]any{}}}}); r.OK {
			t.Errorf("execute %s from Settings: %+v", a, r)
		}
	}
	if r := st.call("execute", map[string]any{"calls": []map[string]any{{"action": "theme.set_tokens", "args": map[string]any{"tokens": map[string]any{"radius.md": 12}}}}}); !r.OK {
		t.Errorf("Appearance from Settings: %s", r.Error)
	}
	// The person's settings: not refused for the role.
	for _, op := range []string{"panel.set", "dock.set", "keyboard.set", "displays.revert", "network.state", "voice.settings", "shortcuts.set", "theme.save_as"} {
		if r := st.call(op, map[string]any{}); strings.Contains(r.Error, "only the shell UI") {
			t.Errorf("%s from Settings refused for its role: %s", op, r.Error)
		}
	}
	// What only Settings asks.
	if r := st.call("settings.confirm", map[string]any{"kind": "gate", "id": "g-unknown"}); r.OK || !strings.Contains(r.Error, "not a request of Settings") {
		t.Errorf("a gate request Settings did not make: %+v", r)
	}
	if r := st.call("settings.relay", map[string]any{"kind": "anything"}); r.OK {
		t.Error("an unknown relay was accepted")
	}
}

// Agents get none of it.
func TestSettingsOpsAgentsDenied(t *testing.T) {
	c, _, _ := newCore(t)
	ag := netSession(c, RoleAgent)
	for _, op := range []string{"settings.launch", "settings.close", "settings.focus", "settings.confirm", "settings.confirmed",
		"settings.relay", "ui.relay"} {
		if _, err := netCall(ag, op, map[string]any{"kind": "recorder", "page": "about"}); err == nil {
			t.Errorf("%s from an agent was accepted", op)
		}
	}
	// The settings role needs the Settings program's domain.
	u := UICheck{Mode: UICheckSELinux, Types: DefaultSettingsTypes, Executables: DefaultUIExecutables}
	for _, p := range []Peer{
		{Type: "basalt_agent_mcp_t", Exe: "/usr/bin/quickshell"},
		{Type: "unconfined_t", Exe: "/usr/bin/quickshell"},
		{Type: "basalt_shell_ui_t", Exe: "/usr/bin/quickshell"},
		{Type: "basalt_settings_t", Exe: "/usr/bin/python3"},
	} {
		if u.Allows(p) == nil {
			t.Errorf("settings role given to %+v", p)
		}
	}
	if u.Allows(Peer{Type: "basalt_settings_t", Exe: "/usr/bin/quickshell"}) != nil {
		t.Error("the Settings program refused")
	}
}

// Settings receives what its pages show, not proposals, the activity
// log, notifications or the network's secret requests.
func TestSettingsEventsFiltered(t *testing.T) {
	c, _, _ := newCore(t)
	ch, cancel := c.subscribeSettings()
	defer cancel()
	c.Broadcast("proposal", map[string]any{"id": "p"})
	c.Broadcast("activity", map[string]any{"text": "x"})
	c.Broadcast("notify", map[string]any{"summary": "x"})
	c.Broadcast("network-secrets", map[string]any{"id": "s"})
	c.Broadcast("choose", map[string]any{"id": "c"})
	c.Broadcast("voice-result", map[string]any{"text": "x"})
	c.Broadcast("theme", map[string]any{"tokens": 1})
	c.sendSettings("settings-page", map[string]any{"page": "about"})
	var got []string
	for len(got) < 2 {
		select {
		case ev := <-ch:
			got = append(got, ev.Event)
		case <-time.After(time.Second):
			t.Fatalf("events: %v", got)
		}
	}
	select {
	case ev := <-ch:
		got = append(got, ev.Event)
	case <-time.After(100 * time.Millisecond):
	}
	if strings.Join(got, " ") != "theme settings-page" {
		t.Fatalf("Settings received %v", got)
	}
	// A Settings subscription does not count as the shell UI listening.
	if c.hasSubscribers() {
		t.Fatal("Settings counted as the shell UI")
	}
}

// A confirmation Settings asks for goes to the shell UI's sheet; the
// shell UI's answer (and its result) comes back to Settings.
func TestSettingsConfirmRelay(t *testing.T) {
	c, _, dir := newCore(t)
	ui, cancel := c.Subscribe()
	defer cancel()
	c.setSettingsPID(4321)
	c.noteSettingsGate("g-1", "Download the model base")
	run := func(approve bool) map[string]any {
		done := make(chan map[string]any, 1)
		go func() {
			r, err := c.settingsConfirm(context.Background(), "gate", "g-1", "")
			if err != nil {
				t.Error(err)
			}
			done <- r
		}()
		var req *settingsReq
		for req == nil {
			select {
			case ev := <-ui:
				if ev.Event == "settings-confirm" {
					req = ev.Data.(*settingsReq)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no settings-confirm for the shell UI")
			}
		}
		if req.Summary != "Download the model base" || req.Kind != "gate" || req.Target != "g-1" {
			t.Fatalf("request %+v", req)
		}
		if err := c.settingsConfirmed(req.ID, approve, map[string]any{"ok": true, "output": "done"}); err != nil {
			t.Fatal(err)
		}
		return <-done
	}
	if r := run(true); r["ok"] != true || r["output"] != "done" {
		t.Errorf("confirmed: %v", r)
	}
	if r := run(false); r["ok"] != false || r["declined"] != true {
		t.Errorf("declined: %v", r)
	}
	if err := c.settingsConfirmed("s-99", true, nil); err == nil {
		t.Error("an unknown request was answered")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if !strings.Contains(string(b), "Settings asks to confirm: Download the model base") {
		t.Errorf("not audited: %s", b)
	}
	// The program going away withdraws its gate requests.
	c.setSettingsPID(0)
	if _, err := c.settingsConfirm(context.Background(), "gate", "g-1", ""); err == nil {
		t.Error("a request of a Settings that ended was still accepted")
	}
}

// Without the shell UI nothing can be confirmed.
func TestSettingsConfirmNeedsShell(t *testing.T) {
	c, _, _ := newCore(t)
	c.noteSettingsGate("g-2", "x")
	if _, err := c.settingsConfirm(context.Background(), "gate", "g-2", ""); err == nil {
		t.Fatal("confirmed without a shell UI")
	}
}

// The shell UI learns whether Settings runs (the Super+comma toggle).
func TestSettingsOpenEvent(t *testing.T) {
	c, _, _ := newCore(t)
	ui, cancel := c.Subscribe()
	defer cancel()
	c.setSettingsPID(1234)
	c.setSettingsPID(0)
	var opens []bool
	for len(opens) < 2 {
		select {
		case ev := <-ui:
			if ev.Event == "settings-app" {
				b, _ := json.Marshal(ev.Data)
				opens = append(opens, strings.Contains(string(b), "true"))
			}
		case <-time.After(time.Second):
			t.Fatalf("settings-app events: %v", opens)
		}
	}
	if !opens[0] || opens[1] {
		t.Fatalf("settings-app: %v", opens)
	}
	if err := c.OpenSettings(context.Background(), "nope"); err == nil {
		t.Error("an unknown page was accepted")
	}
}
