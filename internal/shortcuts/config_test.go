package shortcuts

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor/sway"
)

// These tests read the shipped compositor configs where the dock, the
// window grid, voice and the screenshot shortcuts meet: each feature
// added its bindings to the same two files.

// canon writes a config key the way Parse does when it can, so "Super+a"
// and "Super+A" are the same binding.
func canon(k string) string {
	if c, err := Parse(k); err == nil {
		return c.String()
	}
	return k
}

func readConfig(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// No combination is bound twice in the same sway mode or in niri's binds.
func TestConfigNoDuplicateBindings(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range configKeys(t) {
		id := k.file + "|" + k.mode + "|" + k.flags + "|" + canon(k.keys)
		if seen[id] {
			t.Errorf("%s binds %s twice (mode %q %s)", k.file, k.keys, k.mode, k.flags)
		}
		seen[id] = true
	}
}

// swayBindings maps mode -> key -> command for config/sway/config.
func swayBindings(t *testing.T) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{"": {}}
	mode := ""
	reMode := regexp.MustCompile(`^\s*mode\s+"([^"]+)"\s*\{\s*$`)
	reBind := regexp.MustCompile(`^\s*bindsym\s+(?:--\S+\s+)*(\S+)\s+(.*)$`)
	for _, line := range strings.Split(readConfig(t, "config", "sway", "config"), "\n") {
		if m := reMode.FindStringSubmatch(line); m != nil {
			mode = m[1]
			if out[mode] == nil {
				out[mode] = map[string]string{}
			}
			continue
		}
		if mode != "" && strings.TrimSpace(line) == "}" {
			mode = ""
			continue
		}
		if m := reBind.FindStringSubmatch(line); m != nil {
			out[mode][canon(strings.ReplaceAll(m[1], "$mod", "Super"))] = m[2]
		}
	}
	return out
}

// The grid's mode: every key that enters it is bound inside it too (a
// second digit with Super still held spans), Super pressed again, Escape
// and the keys that end a sequence leave it, and nothing else of the
// desktop is bound there, so the person's own shortcuts (Print and the
// rest, bound in the default mode by the shortcuts include) and voice
// (Super+V) work again as soon as Super is pressed anew.
func TestConfigGridMode(t *testing.T) {
	b := swayBindings(t)
	grid := b["basalt-grid"]
	if len(grid) == 0 {
		t.Fatal("no basalt-grid mode in config/sway/config")
	}
	entering := 0
	for k, cmd := range b[""] {
		if !strings.Contains(cmd, `mode "basalt-grid"`) {
			continue
		}
		entering++
		if !strings.Contains(cmd, "$ui grid ") {
			t.Errorf("%s enters the grid mode without a grid key: %s", k, cmd)
		}
		want := strings.TrimSpace(cmd[strings.Index(cmd, "exec "):])
		if got, ok := grid[k]; !ok || !strings.Contains(got, want) {
			t.Errorf("%s enters the grid mode but is not bound there the same way (%q)", k, got)
		}
	}
	if entering < 20 {
		t.Fatalf("only %d keys enter the grid mode", entering)
	}
	// The Super+Ctrl keys (a managed include, when turned on): each digit
	// enters the mode and is bound inside it the same way, M restores.
	for k, cmd := range gridLetterBindings(t) {
		if strings.HasSuffix(k, "+M") {
			if strings.Contains(cmd, "mode basalt-grid") {
				t.Errorf("%s enters the grid mode: %s", k, cmd)
			}
			continue
		}
		if !strings.Contains(cmd, "mode basalt-grid, exec basalt-shell-ui ipc call shell grid ") {
			t.Errorf("%s does not enter the grid mode: %s", k, cmd)
		}
		want := strings.TrimPrefix(cmd[strings.Index(cmd, "exec "):], "exec basalt-shell-ui ipc call shell ")
		if got, ok := grid[k]; !ok || !strings.Contains(got, "$ui "+want) {
			t.Errorf("%s enters the grid mode but is not bound there the same way (%q)", k, got)
		}
	}
	for _, k := range []string{"Super_L", "Super_R", "Escape", "Super+Escape", "Super+KP_0", "Super+KP_Enter"} {
		if cmd, ok := grid[k]; !ok || !strings.Contains(cmd, "mode default") {
			t.Errorf("the grid mode does not leave on %s (%q)", k, cmd)
		}
	}
	for k, cmd := range grid {
		if !strings.Contains(cmd, "$ui grid ") {
			t.Errorf("the grid mode binds %s to something else than the grid: %s", k, cmd)
		}
		if strings.HasSuffix(k, "Print") || strings.HasSuffix(k, "Sys_Req") || k == "Super+V" {
			t.Errorf("the grid mode takes %s", k)
		}
	}
	// The voice mode does not know the grid: Super+V there is voice's.
	for k := range b["basalt-voice"] {
		if strings.Contains(k, "KP_") {
			t.Errorf("the voice mode binds %s", k)
		}
	}
}

// The includes the features read are in the default mode, in their
// order: the person's keyboard, the displays, the shortcuts (Print), then
// sway.d last, so the person's own files can still change everything.
func TestConfigIncludes(t *testing.T) {
	text := readConfig(t, "config", "sway", "config")
	mode := ""
	var order []string
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "mode ") && strings.HasSuffix(l, "{") {
			mode = l
		} else if mode != "" && l == "}" {
			mode = ""
		}
		if strings.HasPrefix(l, "include ~/.config/basalt-shell/") {
			if mode != "" {
				t.Errorf("%s inside %s", l, mode)
			}
			order = append(order, strings.TrimPrefix(l, "include ~/.config/basalt-shell/"))
		}
	}
	want := []string{"keyboard/*.conf", "displays/*.conf", "grid/*.conf", "shortcuts/*.conf", "sway.d/*"}
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Fatalf("sway includes %v, want %v", order, want)
	}
	niri := readConfig(t, "config", "niri", "config.kdl")
	for _, inc := range []string{`include "basalt-shortcuts.kdl"`, `include "local.kdl"`} {
		if !strings.Contains(niri, inc) {
			t.Errorf("config.kdl lacks %s", inc)
		}
	}
	if strings.Index(niri, `include "basalt-shortcuts.kdl"`) > strings.Index(niri, `include "local.kdl"`) {
		t.Error("local.kdl is not the last include")
	}
}

// gridLetterBindings maps key -> command for the window grid's Super+Ctrl
// keys as sway's managed include has them when turned on.
func gridLetterBindings(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	reBind := regexp.MustCompile(`^bindsym\s+(?:--\S+\s+)*(\S+)\s+(.*)$`)
	for _, line := range strings.Split(sway.GridLettersConf(true), "\n") {
		if m := reBind.FindStringSubmatch(line); m != nil {
			out[canon(strings.ReplaceAll(m[1], "Mod4+", "Super+"))] = m[2]
		}
	}
	if len(out) != 10 {
		t.Fatalf("the Super+Ctrl include binds %d keys", len(out))
	}
	return out
}

// sway and niri give the dock's and the grid's keys the same actions
// (sway's Super+Ctrl keys as when they are turned on).
func TestConfigDockAndGridParity(t *testing.T) {
	reSway := regexp.MustCompile(`(?:\$ui|basalt-shell-ui ipc call shell) (grid \S+|dockItem \d)`)
	sway := map[string]string{}
	for k, cmd := range swayBindings(t)[""] {
		if m := reSway.FindStringSubmatch(cmd); m != nil {
			sway[k] = m[1]
		}
	}
	for k, cmd := range gridLetterBindings(t) {
		if m := reSway.FindStringSubmatch(cmd); m != nil {
			sway[k] = m[1]
		}
	}
	niri := map[string]string{}
	body := readConfig(t, "config", "niri", "config.kdl")
	reN := regexp.MustCompile(`(?m)^\s{4}([A-Za-z0-9+_]+)\s.*"shell" "(grid|dockItem)" "(\w+)"`)
	for _, m := range reN.FindAllStringSubmatch(body, -1) {
		niri[canon(strings.ReplaceAll(m[1], "Mod+", "Super+"))] = m[2] + " " + m[3]
	}
	keys := func(m map[string]string) []string {
		var out []string
		for k, v := range m {
			out = append(out, k+"="+v)
		}
		sort.Strings(out)
		return out
	}
	if a, b := strings.Join(keys(sway), " "), strings.Join(keys(niri), " "); a != b || len(sway) < 40 {
		t.Fatalf("sway and niri differ:\nsway %s\nniri %s", a, b)
	}
}
