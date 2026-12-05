package shell

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/netman"
	"github.com/basalt-os/basalt-shell/internal/shot"
)

// shotCore is a core on the owner's two displays: a 2560x1600 panel at
// 150% and a 2560x1080 monitor at 100% to its right, with grim and
// wl-copy replaced.
func shotCore(t *testing.T) (*Core, *[][]byte, string) {
	t.Helper()
	c, fk, dir := newCore(t)
	fk.Outs = []compositor.Output{
		{Name: "eDP-1", Rect: compositor.Rect{W: 1707, H: 1067}, Scale: 1.5, Focused: true},
		{Name: "DP-1", Rect: compositor.Rect{X: 1707, W: 2560, H: 1080}, Scale: 1},
	}
	sizes := map[string][2]int{"eDP-1": {2560, 1600}, "DP-1": {2560, 1080}}
	c.ShotDirOverride = filepath.Join(dir, "run", "shot")
	c.shot.Folder = filepath.Join(dir, "Pictures", "Screenshots")
	c.shot.Now = func() time.Time { return time.Date(2026, 12, 3, 18, 4, 5, 0, time.Local) }
	c.shot.Grab = func(_ context.Context, name, path string) error {
		s := sizes[name]
		var b bytes.Buffer
		fmt.Fprintf(&b, "P6\n%d %d\n255\n", s[0], s[1])
		row := bytes.Repeat([]byte{200, 100, 50}, s[0])
		if name == "DP-1" {
			row = bytes.Repeat([]byte{10, 20, 30}, s[0])
		}
		for y := 0; y < s[1]; y++ {
			b.Write(row)
		}
		return os.WriteFile(path, b.Bytes(), 0o644)
	}
	copied := &[][]byte{}
	c.shot.Copy = func(_ context.Context, data []byte) error { *copied = append(*copied, data); return nil }
	return c, copied, dir
}

func TestShotRoundTrip(t *testing.T) {
	c, copied, _ := shotCore(t)
	ctx := context.Background()
	res, err := c.ShotBegin(ctx, "region")
	if err != nil {
		t.Fatal(err)
	}
	id := res["id"].(string)
	outs := res["outputs"].([]shotOutput)
	if len(outs) != 2 || outs[0].Width != 2560 || outs[0].Height != 1600 || !strings.HasPrefix(outs[0].URL, "file://") {
		t.Fatalf("outputs %+v", outs)
	}
	// Across both displays: the panel's density.
	sel := shot.RectF{X: 1600, Y: 100, W: 300, H: 200}
	p, err := c.ShotPlan(id, sel)
	if err != nil || p.Width != 450 || p.Height != 300 {
		t.Fatalf("plan %+v %v", p, err)
	}
	// A red arrow tip drawn by the UI at pixel 10,10 of the layer.
	layer := image.NewNRGBA(image.Rect(0, 0, p.Width, p.Height))
	layer.SetNRGBA(10, 10, color.NRGBA{255, 0, 0, 255})
	var lb bytes.Buffer
	_ = png.Encode(&lb, layer)
	out, err := c.ShotDone(ctx, ShotFinish{ID: id, Selection: sel, Copy: true, Save: true, Kind: "region",
		Layer: "data:image/png;base64," + base64.StdEncoding.EncodeToString(lb.Bytes()),
		Hides: []shot.Hide{{Kind: "blur", Rect: shot.RectF{X: 1620, Y: 120, W: 40, H: 40}}}})
	if err != nil {
		t.Fatal(err)
	}
	path, _ := out["path"].(string)
	if filepath.Base(path) != "Screenshot from 2026-12-03 18-04-05.png" || out["copied"] != true {
		t.Fatalf("result %v", out)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 450 || b.Dy() != 300 {
		t.Fatalf("saved %v", b)
	}
	if r, _, _, _ := img.At(10, 10).RGBA(); r>>8 != 255 {
		t.Fatal("the drawing is not in the image")
	}
	// The panel's color on the left, the monitor's on the right.
	if r, _, _, _ := img.At(100, 250).RGBA(); r>>8 != 200 {
		t.Fatal("the panel's pixels are not on the left")
	}
	if r, _, _, _ := img.At(400, 250).RGBA(); r>>8 != 10 {
		t.Fatal("the monitor's pixels are not on the right")
	}
	if len(*copied) != 1 || !bytes.Equal((*copied)[0], mustRead(t, path)) {
		t.Fatal("the clipboard does not hold the same PNG")
	}
	// The frame is gone, and finishing again fails.
	if _, err := os.Stat(filepath.Dir(outs[0].Path)); !os.IsNotExist(err) {
		t.Fatal("the frozen frames were left behind")
	}
	if _, err := c.ShotDone(ctx, ShotFinish{ID: id, Selection: sel, Copy: true}); err == nil {
		t.Fatal("a finished screenshot finished twice")
	}
	if !strings.Contains(auditText(c), "screenshot copied and saved") {
		t.Fatal("the activity log does not have the screenshot")
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func auditText(c *Core) string {
	var b strings.Builder
	for _, r := range c.Audit.Tail(200) {
		b.WriteString(r.Type + " " + r.Text + "\n")
	}
	return b.String()
}

func TestShotCancelAndReplace(t *testing.T) {
	c, _, _ := shotCore(t)
	ctx := context.Background()
	a, _ := c.ShotBegin(ctx, "display")
	first := a["outputs"].([]shotOutput)[0].Path
	b, err := c.ShotBegin(ctx, "window")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("a second screenshot left the first one's frames")
	}
	if b["focused_output"] != "eDP-1" || b["focused_window"] == nil {
		t.Fatalf("focus %v %v", b["focused_output"], b["focused_window"])
	}
	c.shotDrop(b["id"].(string))
	if _, err := os.Stat(b["outputs"].([]shotOutput)[0].Path); !os.IsNotExist(err) {
		t.Fatal("cancel left the frames")
	}
	if _, err := c.ShotBegin(ctx, "everything"); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

// The lock screen is never captured by the person's tool, and keys an
// agent's control session presses do not open it.
func TestShotRefusedLockedAndAfterAgentInput(t *testing.T) {
	c, _, _ := shotCore(t)
	ctx := context.Background()
	c.SetUILocked(true)
	if _, err := c.ShotBegin(ctx, "region"); err == nil {
		t.Fatal("screenshot while the screen is locked")
	}
	c.SetUILocked(false)
	c.ScreenLocked = func() bool { return true }
	if _, err := c.ShotBegin(ctx, "region"); err == nil {
		t.Fatal("screenshot while swaylock runs")
	}
	c.ScreenLocked = func() bool { return false }
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	if _, err := c.ShotBegin(ctx, "region"); err == nil {
		t.Fatal("screenshot right after agent input")
	}
	entries, _ := os.ReadDir(c.shotDir())
	if len(entries) != 0 {
		t.Fatalf("frames captured while refused: %v", entries)
	}
}

// The screenshot tool does not open over the network's secret dialog
// (the secret agent from the network branch is waiting for the person)
// nor over another dialog the shell UI reports.
func TestShotRefusedOverDialogs(t *testing.T) {
	c, _, _ := shotCore(t)
	ctx := context.Background()
	n := c.netInit()
	n.mu.Lock()
	n.prompts["p1"] = &netPrompt{p: netman.Prompt{ID: "p1", Connection: "Office VPN"}, ch: make(chan netman.Answer, 1)}
	n.mu.Unlock()
	if _, err := c.ShotBegin(ctx, "region"); err == nil || !strings.Contains(err.Error(), "password dialog") {
		t.Fatalf("screenshot while a network password is asked: %v", err)
	}
	c.CancelSecrets("p1")
	c.SetUIModal(true)
	if _, err := c.ShotBegin(ctx, "region"); err == nil || !strings.Contains(err.Error(), "dialog") {
		t.Fatalf("screenshot over a dialog: %v", err)
	}
	entries, _ := os.ReadDir(c.shotDir())
	if len(entries) != 0 {
		t.Fatalf("frames captured while refused: %v", entries)
	}
	c.SetUIModal(false)
	f, err := c.ShotBegin(ctx, "region")
	if err != nil {
		t.Fatal(err)
	}
	c.shotDrop(f["id"].(string))
}

// Agents (MCP, scripts) cannot start, plan, finish or cancel the
// person's screenshots, nor change the shortcuts; they may read them.
func TestShotIPCAgentsDenied(t *testing.T) {
	c, _, dir := shotCore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sock := filepath.Join(dir, "s.sock")
	srv := &Server{Core: c, Path: sock, UI: UICheck{Mode: UICheckExe, Executables: []string{"no-such-ui"}}}
	go srv.Listen(ctx)
	time.Sleep(100 * time.Millisecond)
	agent := dialT(t, sock, "agent")
	if r := agent.call("hello", map[string]any{"role": "ui", "client": "mcp"}); r.OK {
		t.Fatal("an agent got the ui role")
	}
	for _, op := range []string{"shot.begin", "shot.plan", "shot.finish", "shot.cancel", "shortcuts.set"} {
		r := agent.call(op, map[string]any{"mode": "region", "screenshot.region": "Ctrl+Print"})
		if r.OK || !strings.Contains(r.Error, "only the shell UI") {
			t.Errorf("%s from an agent: ok=%v %q", op, r.OK, r.Error)
		}
	}
	if r := agent.call("shortcuts.state", map[string]any{}); !r.OK {
		t.Fatalf("shortcuts.state: %s", r.Error)
	}
	if entries, _ := os.ReadDir(c.shotDir()); len(entries) != 0 {
		t.Fatal("an agent froze the screen")
	}
	if _, err := os.Stat(filepath.Join(c.ConfigDir, "basalt", "shortcuts.conf")); err == nil {
		t.Fatal("an agent wrote the shortcuts")
	}
	// Nothing for the screenshot tool among the MCP-visible actions.
	for _, a := range Catalog() {
		if strings.HasPrefix(a["name"].(string), "shot") {
			t.Fatalf("action %v", a["name"])
		}
	}
}

// An agent in a control session cannot press Print or the person's
// screenshot shortcuts.
func TestAgentCannotPressScreenshotKeys(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	pressed := []string{}
	c.KeyCombo = func(_ context.Context, k string) error { pressed = append(pressed, k); return nil }
	if err := fk.Focus(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	m := agentMeta(4343)
	pr, err := c.Propose(ctx, m, []Call{{Action: "agent.control", Args: map[string]any{"reason": "fill a form", "minutes": 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Decide(ctx, pr.ID, true, "ui"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetShortcuts(ctx, map[string]string{"screenshot.region": "Super+Shift+S"}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Print", "shift+Print", "alt+Sys_Req", "super+shift+s"} {
		c.mu.Lock()
		c.lastInput = time.Time{}
		c.mu.Unlock()
		if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: k}); err == nil {
			t.Errorf("an agent pressed %s", k)
		}
	}
	if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: "ctrl+s"}); err != nil {
		t.Fatalf("an ordinary key was refused: %v", err)
	}
	if len(pressed) != 1 || pressed[0] != "ctrl+s" {
		t.Fatalf("pressed %v", pressed)
	}
}

func TestShortcutsSetAndApply(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	c.ApplyShortcuts(ctx)
	if !strings.Contains(strings.Join(fk.CallLog(), "|"), "bind Print basalt-shell-ui ipc call screenshot take region") {
		t.Fatalf("defaults not bound: %v", fk.CallLog())
	}
	if err := c.SetShortcuts(ctx, map[string]string{"screenshot.region": "Super+L"}); err == nil {
		t.Fatal("a key of the desktop accepted")
	}
	if err := c.SetShortcuts(ctx, map[string]string{"screenshot.region": "ctrl+print", "screenshot.window": ""}); err != nil {
		t.Fatal(err)
	}
	info := c.ShortcutsInfo()
	rows := fmt.Sprint(info["shortcuts"])
	if !strings.Contains(rows, "Ctrl+Print") || !strings.Contains(rows, "Shift+Print") {
		t.Fatalf("info %v", rows)
	}
	calls := strings.Join(fk.CallLog(), "|")
	if !strings.Contains(calls, "bind Ctrl+Print") || strings.Contains(calls[strings.LastIndex(calls, "shortcuts"):], "take window") {
		t.Fatalf("calls %v", calls)
	}
	b, _ := os.ReadFile(filepath.Join(c.ConfigDir, "basalt", "shortcuts.conf"))
	if !strings.Contains(string(b), "screenshot.region = Ctrl+Print") || !strings.Contains(string(b), "screenshot.window = \n") {
		t.Fatalf("file %q", b)
	}
	if !strings.Contains(auditText(c), "key shortcuts") {
		t.Fatal("not in the activity log")
	}
}
