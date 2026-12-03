package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

func laptopAndLG() []compositor.Output {
	return []compositor.Output{
		{Name: "eDP-1", Rect: compositor.Rect{W: 1707, H: 1067}, Scale: 1.5, Focused: true, Make: "BOE", Model: "0x0B87"},
		{Name: "HDMI-A-1", Rect: compositor.Rect{X: 1707, W: 2560, H: 1080}, Scale: 1, Make: "LG Electronics", Model: "LG ULTRAWIDE", Serial: "0x01010101"},
	}
}

func TestPanelDisplayChoice(t *testing.T) {
	c, fk, dir := newCore(t)
	ctx := context.Background()
	fk.Outs = laptopAndLG()
	ev, cancel := c.Subscribe()
	defer cancel()
	call := func(op string, ui bool, args string) (map[string]any, error) {
		res, err := c.panelOp(ctx, op, ui, "agent:test", json.RawMessage(args))
		if err != nil {
			return nil, err
		}
		return res.(map[string]any), nil
	}
	st, err := call("panel.state", false, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st["outputs"], []string{"eDP-1", "HDMI-A-1"}) || st["display"] != "" {
		t.Fatalf("default state %+v", st)
	}
	// The choices carry the same names as Settings, Displays.
	choices := st["choices"].([]map[string]any)
	if choices[0]["label"] != "Built-in display" || choices[1]["label"] != "LG ULTRAWIDE" {
		t.Fatalf("choices %+v", choices)
	}
	// Agents read, never choose.
	if _, err := call("panel.set", false, `{"display":"HDMI-A-1"}`); err == nil {
		t.Fatal("an agent moved the panel")
	}
	st, err = call("panel.set", true, `{"display":"HDMI-A-1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st["outputs"], []string{"HDMI-A-1"}) || st["chosen"] != "HDMI-A-1" {
		t.Fatalf("chosen state %+v", st)
	}
	b, err := os.ReadFile(filepath.Join(dir, "xdg", "basalt", "panel.json"))
	if err != nil || !strings.Contains(string(b), `"monitor": "LG Electronics LG ULTRAWIDE 0x01010101"`) {
		t.Fatalf("panel.json: %s %v", b, err)
	}
	// The UI hears of it.
	if !sawEvent(ev, "panel") {
		t.Fatal("no panel event")
	}
	// The ultrawide is unplugged: the panel stays on the laptop, the choice
	// is kept, and the UI hears of it with the desktop state.
	fk.Outs = laptopAndLG()[:1]
	c.Refresh(ctx)
	st, _ = call("panel.state", false, `{}`)
	if !reflect.DeepEqual(st["outputs"], []string{"eDP-1"}) || st["fallback"] != true || st["display"] != "HDMI-A-1" {
		t.Fatalf("unplugged state %+v", st)
	}
	if !sawEvent(ev, "panel") {
		t.Fatal("no panel event after the display was removed")
	}
	// A display that is not connected cannot be chosen.
	if _, err := call("panel.set", true, `{"display":"DP-7"}`); err == nil {
		t.Fatal("a display that is not connected was chosen")
	}
	// A new core (a daemon restart) reads the choice back.
	c2, fk2, _ := newCore(t)
	c2.ConfigDir = c.ConfigDir
	fk2.Outs = laptopAndLG()
	if st := c2.PanelState(ctx); !reflect.DeepEqual(st["outputs"], []string{"HDMI-A-1"}) {
		t.Fatalf("after restart %+v", st)
	}
}

func TestOutputLabelsInDesktopState(t *testing.T) {
	c, fk, _ := newCore(t)
	fk.Outs = laptopAndLG()
	d := c.Refresh(context.Background())
	b, _ := json.Marshal(d.Outputs)
	s := string(b)
	for _, want := range []string{`"label":"Built-in display"`, `"label":"LG ULTRAWIDE"`, `"internal":true`} {
		if !strings.Contains(s, want) {
			t.Errorf("outputs %s lack %s", s, want)
		}
	}
	// The raw EDID strings stay in the daemon.
	if strings.Contains(s, "0x01010101") {
		t.Errorf("outputs carry the serial: %s", s)
	}
}

func sawEvent(ch chan Event, name string) bool {
	for {
		select {
		case e := <-ch:
			if e.Event == name {
				return true
			}
		default:
			return false
		}
	}
}

func TestUpdateCheck(t *testing.T) {
	cases := []struct {
		daemon, ui, installed string
		replaced              bool
		pending               bool
		reason                string
	}{
		{"0.10.6", "0.10.6", "0.10.6", false, false, ""},
		// dnf installed 0.10.7 under the running 0.10.6.
		{"0.10.6", "0.10.6", "0.10.7", false, true, UpdateInstalled},
		{"0.10.6", "0.10.6", "", true, true, UpdateDaemonReplaced},
		// A new UI next to an old daemon, or the other way round.
		{"0.10.6", "0.10.7", "", false, true, UpdateUIVersion},
		{"0.10.7", "0.10.6", "0.10.7", false, true, UpdateUIVersion},
		// A UI that does not say its version (older than this check).
		{"0.10.7", "", "0.10.7", false, false, ""},
		// Development builds never ask.
		{"dev", "0.10.7", "0.10.7", true, false, ""},
		{"0.10.7", "dev", "0.10.7", false, false, ""},
		{"0.2.0-dev", "0.10.6", "0.10.6", false, false, ""},
		{"0.10.6", "0.10.6", "dev", false, false, ""},
	}
	for _, k := range cases {
		p, r := UpdateCheck(k.daemon, k.ui, k.installed, k.replaced)
		if p != k.pending || r != k.reason {
			t.Errorf("UpdateCheck(%q, %q, %q, %v) = %v %q, want %v %q", k.daemon, k.ui, k.installed, k.replaced, p, r, k.pending, k.reason)
		}
	}
}

func TestUpdateStateFromInstalledFiles(t *testing.T) {
	c, _, dir := newCore(t)
	data := filepath.Join(dir, "share")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASALT_SHELL_DATA", data)
	old, oldExe := Version, selfExe
	defer func() { Version, selfExe = old, oldExe }()
	Version = "0.10.6"
	exe := filepath.Join(dir, "bin", "basalt-shelld")
	selfExe = func() (string, error) { return exe, nil }
	if err := os.WriteFile(filepath.Join(data, "version"), []byte("0.10.6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, cancel := c.Subscribe()
	defer cancel()
	c.SetUIVersion("0.10.6")
	if st := c.UpdateState(); st["pending"] != false {
		t.Fatalf("same versions: %+v", st)
	}
	// dnf replaces the files under the running session.
	if err := os.WriteFile(filepath.Join(data, "version"), []byte("0.10.7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	selfExe = func() (string, error) { return exe + " (deleted)", nil }
	c.updatePublish()
	st := c.UpdateState()
	if st["pending"] != true || st["reason"] != UpdateInstalled || st["installed"] != "0.10.7" {
		t.Fatalf("after the upgrade: %+v", st)
	}
	if !sawEvent(ev, "update") {
		t.Fatal("no update event")
	}
	for sawEvent(ev, "update") {
	}
	// The same state again sends nothing new.
	c.updatePublish()
	if sawEvent(ev, "update") {
		t.Fatal("an update event without a change")
	}
}
