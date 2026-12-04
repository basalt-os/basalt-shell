package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/pointer"
)

func fptr(v float64) *float64 { return &v }

var (
	testPad   = compositor.InputDevice{ID: "1:2:Example_Touchpad", Name: "Example Touchpad", Kind: "touchpad", Vendor: 1, Product: 2, SendEvents: "enabled", Speed: fptr(0)}
	testMouse = compositor.InputDevice{ID: "3:4:Example_Mouse", Name: "Example Mouse", Kind: "mouse", Vendor: 3, Product: 4, Speed: fptr(0)}
)

// notices collects the "notify" events the shell UI would show.
func notices(ch chan Event) []string {
	var out []string
	for {
		select {
		case ev := <-ch:
			if ev.Event == "notify" {
				d, _ := ev.Data.(map[string]any)
				out = append(out, d["summary"].(string))
			}
		case <-time.After(400 * time.Millisecond):
			return out
		}
	}
}

// A session that starts with the touchpad turned off and no mouse keeps it
// on and says so; with a mouse it is off.
func TestPointerStartKeepsTouchpad(t *testing.T) {
	c, fk, _ := newCore(t)
	fk.Pointers = []compositor.InputDevice{testPad}
	if err := pointer.Save(c.ptrPath(), pointer.Settings{Touchpad: pointer.Touchpad{Off: true}}); err != nil {
		t.Fatal(err)
	}
	ch, cancel := c.Subscribe()
	defer cancel()
	c.ApplyPointer(context.Background())
	if fk.PointerCfg.Touchpad.Events != "enabled" {
		t.Fatalf("started with the touchpad %q and no mouse", fk.PointerCfg.Touchpad.Events)
	}
	if n := notices(ch); len(n) != 1 || n[0] != "The touchpad is on" {
		t.Fatalf("notices %v", n)
	}
	if st := c.PointerState(context.Background()); st["kept_on"] != true || st["touchpad_on"] != true {
		t.Fatalf("state %v", st)
	}
	// The saved choice is untouched.
	if s, _, _ := pointer.Load(c.ptrPath()); !s.Touchpad.Off {
		t.Fatal("the start changed the saved choice")
	}

	c2, fk2, _ := newCore(t)
	fk2.Pointers = []compositor.InputDevice{testPad, testMouse}
	_ = pointer.Save(c2.ptrPath(), pointer.Settings{Touchpad: pointer.Touchpad{Off: true}})
	c2.ApplyPointer(context.Background())
	if fk2.PointerCfg.Touchpad.Events != "disabled" {
		t.Fatalf("with a mouse: %q", fk2.PointerCfg.Touchpad.Events)
	}
}

// The tile and the keys: the person's only, not right after agent input,
// audited, and turning the touchpad off with no mouse tells how to come
// back; so does unplugging the last mouse.
func TestTouchpadToggleAndWayBack(t *testing.T) {
	c, fk, dir := newCore(t)
	fk.Pointers = []compositor.InputDevice{testPad, testMouse}
	ctx, cancelCtx := context.WithCancel(context.Background())
	defer cancelCtx()
	go c.Watch(ctx)
	agent := netSession(c, RoleAgent)
	for _, op := range []string{"pointer.state", "pointer.set", "pointer.touchpad"} {
		if _, err := netCall(agent, op, map[string]any{"op": "off", "touchpad": map[string]any{"off": true}}); err == nil {
			t.Errorf("%s from an agent was accepted", op)
		}
	}
	res, err := netCall(agent, "pointer.status", nil)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(res)
	if string(js) != `{"touchpad":true,"touchpad_on":true}` {
		t.Fatalf("agents read %s", js)
	}
	ui := netSession(c, RoleUI)
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	if _, err := netCall(ui, "pointer.touchpad", map[string]any{"op": "toggle"}); err == nil || !strings.Contains(err.Error(), "agent input") {
		t.Fatalf("right after agent input: %v", err)
	}
	c.mu.Lock()
	c.lastInput = time.Time{}
	c.mu.Unlock()

	ch, cancel := c.Subscribe()
	defer cancel()
	// Off with a mouse: no notice.
	if _, err := netCall(ui, "pointer.touchpad", map[string]any{"op": "toggle"}); err != nil {
		t.Fatal(err)
	}
	if fk.PointerCfg.Touchpad.Events != "disabled" {
		t.Fatalf("toggle: %q", fk.PointerCfg.Touchpad.Events)
	}
	if n := notices(ch); len(n) != 0 {
		t.Fatalf("notice with a mouse: %v", n)
	}
	// The mouse goes away: the way back is told once.
	fk.SetPointers([]compositor.InputDevice{{ID: testPad.ID, Name: testPad.Name, Kind: "touchpad", Vendor: 1, Product: 2, SendEvents: "disabled", Speed: fptr(0)}})
	if n := notices(ch); len(n) != 1 || n[0] != "The touchpad is off" {
		t.Fatalf("unplugged: %v", n)
	}
	// Back on with the key, then off again with no mouse: told again.
	if _, err := netCall(ui, "pointer.touchpad", map[string]any{"op": "on"}); err != nil {
		t.Fatal(err)
	}
	if _, err := netCall(ui, "pointer.touchpad", map[string]any{"op": "off"}); err != nil {
		t.Fatal(err)
	}
	if n := notices(ch); len(n) != 1 || n[0] != "The touchpad is off" {
		t.Fatalf("off alone: %v", n)
	}
	// On again, a mouse plugged in, off with it, the mouse unplugged:
	// told again (the earlier notice does not count).
	if _, err := netCall(ui, "pointer.touchpad", map[string]any{"op": "on"}); err != nil {
		t.Fatal(err)
	}
	fk.SetPointers([]compositor.InputDevice{{ID: testPad.ID, Name: testPad.Name, Kind: "touchpad", Vendor: 1, Product: 2, SendEvents: "enabled", Speed: fptr(0)}, testMouse})
	if n := notices(ch); len(n) != 0 {
		t.Fatalf("mouse plugged in: %v", n)
	}
	if _, err := netCall(ui, "pointer.touchpad", map[string]any{"op": "off"}); err != nil {
		t.Fatal(err)
	}
	fk.SetPointers([]compositor.InputDevice{{ID: testPad.ID, Name: testPad.Name, Kind: "touchpad", Vendor: 1, Product: 2, SendEvents: "disabled", Speed: fptr(0)}})
	if n := notices(ch); len(n) != 1 || n[0] != "The touchpad is off" {
		t.Fatalf("unplugged after an earlier notice: %v", n)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if strings.Count(string(b), `"kind":"pointer.touchpad"`) != 5 {
		t.Fatalf("touchpad changes audited:\n%s", b)
	}
	// Settings: a change merges, a bad one is refused and changes nothing.
	settings := netSession(c, RoleSettings)
	if _, err := netCall(settings, "pointer.set", map[string]any{"touchpad": map[string]any{"tap": false}, "mouse": map[string]any{"accel_profile": "flat"}}); err != nil {
		t.Fatal(err)
	}
	if fk.PointerCfg.Mouse.AccelProfile != "flat" || fk.PointerCfg.Touchpad.Tap == nil || *fk.PointerCfg.Touchpad.Tap || fk.PointerCfg.Touchpad.Events != "disabled" {
		t.Fatalf("merged %+v", fk.PointerCfg)
	}
	if _, err := netCall(settings, "pointer.set", map[string]any{"touchpad": map[string]any{"speed": 3}}); err == nil {
		t.Fatal("speed 3 accepted")
	}
	// Agents read the records coarse: no device names.
	for _, r := range c.Audit.Tail(50) {
		v, _ := agentView("agent:other", r)
		vb, _ := json.Marshal(v)
		if strings.Contains(string(vb), "Example") {
			t.Fatalf("an agent reads a device name: %s", vb)
		}
	}
}

// The recorded shortcut reaches the notice text.
func TestTouchpadShortcutInNotice(t *testing.T) {
	c, fk, _ := newCore(t)
	fk.Pointers = []compositor.InputDevice{testPad}
	s, _ := c.shortcutSettings()
	s = s.Normalize()
	s["touchpad.toggle"] = "Super+F9"
	if err := c.SetShortcuts(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if got := c.touchpadShortcut(); got != "Super+F9" {
		t.Fatalf("shortcut %q", got)
	}
	ch, cancel := c.Subscribe()
	defer cancel()
	if _, err := c.Touchpad(context.Background(), "off"); err != nil {
		t.Fatal(err)
	}
	found := false
	for {
		select {
		case ev := <-ch:
			if d, ok := ev.Data.(map[string]any); ok && ev.Event == "notify" && strings.Contains(d["body"].(string), "Super+F9") {
				found = true
			}
			continue
		case <-time.After(300 * time.Millisecond):
		}
		break
	}
	if !found {
		t.Fatal("the notice does not name the person's shortcut")
	}
}
