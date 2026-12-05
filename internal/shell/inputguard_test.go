package shell

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
)

// grantControl gives agent pid a control session with input, the focus
// on an ordinary app.
func grantControl(t *testing.T, c *Core, pid int) Meta {
	t.Helper()
	ctx := context.Background()
	m := agentMeta(pid)
	pr, err := c.Propose(ctx, m, []Call{{Action: "agent.control", Args: map[string]any{"reason": "fill a form", "minutes": 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Decide(ctx, pr.ID, true, "ui"); err != nil {
		t.Fatal(err)
	}
	return m
}

func clearInput(c *Core) {
	c.mu.Lock()
	c.lastInput = time.Time{}
	c.mu.Unlock()
}

// An agent in a control session cannot open the microphone: the voice
// key is refused as input, and a press of it that reaches the shell UI
// right after agent input (another key path, a binding the person added)
// is refused too. The microphone stays closed.
func TestAgentCannotOpenMicrophone(t *testing.T) {
	c, fv, fk := pttCore(t, voiceprefs.Prefs{})
	ctx := context.Background()
	pressed := []string{}
	c.KeyCombo = func(_ context.Context, k string) error { pressed = append(pressed, k); return nil }
	if err := fk.Focus(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	m := grantControl(t, c, 5151)
	for _, k := range []string{"super+v", "Super+V", "logo+v", "win+v"} {
		clearInput(c)
		if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: k}); err == nil {
			t.Errorf("an agent pressed %s", k)
		}
	}
	if len(pressed) != 0 {
		t.Fatalf("keys reached the compositor: %v", pressed)
	}
	// Agent input, then the voice key as the shell UI receives it.
	if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: "ctrl+s"}); err != nil {
		t.Fatal(err)
	}
	ui := netSession(c, RoleUI)
	if _, err := netCall(ui, "voice.press", map[string]any{}); err == nil || !strings.Contains(err.Error(), "agent just used the keyboard") {
		t.Fatalf("voice.press right after agent input: %v", err)
	}
	if st := c.VoiceStatus(); st.State == "listening" {
		t.Fatal("the microphone opened")
	}
	if ops := fv.take(); hasOp(ops, "start") || hasOp(ops, "listen") {
		t.Fatalf("the voice service was asked to listen: %v", ops)
	}
	// The person, later: the key works.
	clearInput(c)
	if _, err := netCall(ui, "voice.press", map[string]any{}); err != nil {
		t.Fatalf("the person's press: %v", err)
	}
	if st := c.VoiceStatus(); st.State != "listening" {
		t.Fatalf("the person's press did not open the microphone: %+v", st)
	}
	c.VoiceCancel(ctx)
}

// The shell's other bindings that start what an agent may not do
// directly: refused as input, and the shell UI's ops they lead to are
// refused right after agent input.
func TestAgentCannotPressShellKeys(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	pressed := []string{}
	c.KeyCombo = func(_ context.Context, k string) error { pressed = append(pressed, k); return nil }
	if err := fk.Focus(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	m := grantControl(t, c, 5252)
	for _, k := range []string{"super+a", "super+l", "super+shift+e", "super+shift+Return", "super+shift+BackSpace", "super+shift+enter"} {
		clearInput(c)
		if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: k}); err == nil {
			t.Errorf("an agent pressed %s", k)
		}
	}
	// Ordinary keys and the window keys still work in a control session.
	for _, k := range []string{"ctrl+s", "super+1", "alt+Tab"} {
		clearInput(c)
		if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: k}); err != nil {
			t.Errorf("%s refused: %v", k, err)
		}
	}
	if len(pressed) != 3 {
		t.Fatalf("pressed %v", pressed)
	}
	// Right after agent input the shell UI's own actions are refused: the
	// power menu's actions, window states and launches (execute), the
	// command bar (ask), a draft's edits, the voice settings, a model
	// download, a theme saved under a name.
	ui := netSession(c, RoleUI)
	for _, x := range []struct {
		op   string
		args any
	}{
		{"execute", map[string]any{"calls": []Call{{Action: "window.set_state", Args: map[string]any{"window": "2", "state": "maximized"}}}}},
		{"execute", map[string]any{"calls": []Call{{Action: "session.power", Args: map[string]any{"op": "logout"}}}}},
		{"ask", map[string]any{"text": "email the lawyer"}},
		{"edit", map[string]any{"id": "p-x"}},
		{"voice.settings.set", map[string]any{}},
		{"models.download", map[string]any{"kind": "speech", "target": "base"}},
		{"theme.save_as", map[string]any{"id": "basalt", "name": "x"}},
	} {
		if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: "ctrl+s"}); err != nil {
			t.Fatal(err)
		}
		if _, err := netCall(ui, x.op, x.args); err == nil || !(strings.Contains(err.Error(), "agent input") || strings.Contains(err.Error(), "agent just used")) {
			t.Errorf("%s right after agent input: %v", x.op, err)
		}
	}
	// The person, later: execute runs.
	clearInput(c)
	if _, err := netCall(ui, "execute", map[string]any{"calls": []Call{{Action: "window.focus", Args: map[string]any{"window": "2"}}}}); err != nil {
		t.Fatalf("the person's execute: %v", err)
	}
}

// The list of refused keys follows the shipped configs: every sway and
// niri binding that opens the microphone, the command bar, the power
// menu, the lock screen or acts on a dictation is in shellKeys.
func TestShellKeysMatchConfigs(t *testing.T) {
	re := map[string]*regexp.Regexp{
		"../../config/sway/config":     regexp.MustCompile(`(?m)^\s*bindsym\s+(?:--\S+\s+)*(\S+)\s+(.*)$`),
		"../../config/niri/config.kdl": regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_+]+)\s+(?:[a-z-]+=\S+\s+)*\{(.*)\}\s*$`),
	}
	person := regexp.MustCompile(`voice (press|release|toggle|insert|discard)|toggle"? "?commandbar|toggle"? "?power|basalt-lock`)
	for file, r := range re {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, m := range r.FindAllStringSubmatch(string(b), -1) {
			cmd := strings.ReplaceAll(m[2], `" "`, " ")
			cmd = strings.ReplaceAll(cmd, `"`, "")
			if !person.MatchString(cmd) {
				continue
			}
			n++
			combo := strings.ReplaceAll(strings.ReplaceAll(m[1], "$mod", "Super"), "Mod+", "Super+")
			if shellKey(combo) == "" {
				t.Errorf("%s: %s (%s) is not refused to agents", file, combo, cmd)
			}
		}
		if n < 5 {
			t.Errorf("%s: only %d bindings found", file, n)
		}
	}
}

// The shell's own windows (Settings, a Quickshell program, and the shell
// UI's) never get an agent's input: their app id is Quickshell's.
func TestAgentInputNotIntoShellWindows(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	c.KeyCombo = func(context.Context, string) error { return nil }
	m := grantControl(t, c, 5353)
	fk.Wins = append(fk.Wins, compositor.Window{ID: "9", AppID: "org.quickshell", Title: "Settings", Workspace: "10", Floating: true,
		Rect: compositor.Rect{X: 50, Y: 50, W: 600, H: 400}})
	if err := fk.Focus(ctx, "9"); err != nil {
		t.Fatal(err)
	}
	clearInput(c)
	if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "x"}); err == nil || !strings.Contains(err.Error(), "org.quickshell") {
		t.Fatalf("an agent typed into the Settings window: %v", err)
	}
	if err := fk.Focus(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	clearInput(c)
	x, y := 100, 100
	if _, err := c.Input(ctx, m, InputRequest{Kind: "click", X: &x, Y: &y}); err == nil {
		t.Fatal("an agent clicked into the Settings window")
	}
}
