package shortcuts

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestParseCanonical(t *testing.T) {
	cases := map[string]string{
		"Print":           "Print",
		"shift+print":     "Shift+Print",
		"ALT + Print":     "Alt+Print",
		"super+shift+s":   "Super+Shift+S",
		"Shift+Super+S":   "Super+Shift+S",
		"control+alt+4":   "Ctrl+Alt+4",
		"Mod4+Mod1+space": "Super+Alt+Space",
		"PrtSc":           "Print",
		"":                "",
	}
	for in, want := range cases {
		c, err := Parse(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if c.String() != want {
			t.Fatalf("%q = %q, want %q", in, c.String(), want)
		}
	}
	for _, bad := range []string{"Hyper+Print", "Shift+Shift+Print", "Ctrl+Fn", "Ctrl+$(reboot)", strings.Repeat("Ctrl+", 20) + "A"} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestCheck(t *testing.T) {
	ok := []string{"Print", "Shift+Print", "Alt+Print", "Ctrl+Print", "Super+Shift+S", "Ctrl+Alt+S", "Pause", "F13", ""}
	for _, s := range ok {
		c, _ := Parse(s)
		if err := Check(c); err != nil {
			t.Fatalf("%q refused: %v", s, err)
		}
	}
	// Typing keys, and keys the desktop already uses.
	refused := []string{"S", "Shift+S", "Space", "F5", "Super+L", "Super+Space", "Alt+Tab", "Ctrl+Alt+Delete", "Super+Shift+E"}
	for _, s := range refused {
		c, err := Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		if Check(c) == nil {
			t.Fatalf("%q accepted", s)
		}
	}
}

// configKey is one key combination a shipped config binds, with the
// sway binding mode it belongs to ("" for the default mode and niri).
type configKey struct {
	keys, mode, file string
	flags            string
}

// swayKeys reads config/sway/config's bindsym lines with their mode.
func swayKeys(t *testing.T) []configKey {
	t.Helper()
	sway, err := os.ReadFile(filepath.Join("..", "..", "config", "sway", "config"))
	if err != nil {
		t.Fatal(err)
	}
	var out []configKey
	mode := ""
	reMode := regexp.MustCompile(`^\s*mode\s+"([^"]+)"\s*\{\s*$`)
	reBind := regexp.MustCompile(`^\s*bindsym\s+((?:--\S+\s+)*)(\S+)`)
	for _, line := range strings.Split(string(sway), "\n") {
		if m := reMode.FindStringSubmatch(line); m != nil {
			mode = m[1]
			continue
		}
		if mode != "" && strings.TrimSpace(line) == "}" {
			mode = ""
			continue
		}
		if m := reBind.FindStringSubmatch(line); m != nil {
			out = append(out, configKey{keys: strings.ReplaceAll(m[2], "$mod", "Super"), mode: mode, file: "sway", flags: strings.TrimSpace(m[1])})
		}
	}
	return out
}

// configKeys reads the key combinations the shipped configs bind.
func configKeys(t *testing.T) []configKey {
	t.Helper()
	out := swayKeys(t)
	niri, err := os.ReadFile(filepath.Join("..", "..", "config", "niri", "config.kdl"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(niri)
	body = body[strings.Index(body, "binds {"):]
	reN := regexp.MustCompile(`(?m)^\s{4}([A-Za-z0-9+_]+)\s`)
	for _, m := range reN.FindAllStringSubmatch(body, -1) {
		out = append(out, configKey{keys: strings.ReplaceAll(m[1], "Mod+", "Super+"), file: "niri"})
	}
	return out
}

// modeExits are keys bound only inside a sway mode to leave it: Escape
// (the voice and grid modes) and Super pressed again (the grid mode).
// A shortcut cannot be a modifier alone, and the person's shortcuts are
// bound in the default mode, so they never meet these.
var modeExits = map[string]bool{"Escape": true, "Super_L": true, "Super_R": true}

func TestReservedCoversShippedConfigs(t *testing.T) {
	for _, k := range configKeys(t) {
		if strings.HasPrefix(k.keys, "button") || strings.HasPrefix(k.keys, "XF86") {
			// Mouse buttons on title bars and media keys (not offered).
			continue
		}
		if k.mode != "" && modeExits[k.keys] {
			continue
		}
		c, err := Parse(k.keys)
		if err != nil {
			t.Fatalf("%s config key %q: %v", k.file, k.keys, err)
		}
		if c.Key == "Print" {
			t.Fatalf("the shipped configs still bind %s: the shortcuts include owns Print", k.keys)
		}
		if !reserved[c.String()] {
			t.Fatalf("%s config key %s (%s) is not reserved", k.file, k.keys, c.String())
		}
		if err := Check(c); err == nil {
			t.Fatalf("%s: a shortcut could take %s", k.file, c.String())
		}
	}
}

// The window grid's keys, both keysyms of every keypad key, parse and are
// refused as shortcuts, while a keypad key the desktop does not use
// stays available with a modifier.
func TestKeypadKeys(t *testing.T) {
	for in, want := range map[string]string{
		"super+kp_7": "Super+KP_7", "Mod4+KP_Home": "Super+KP_Home", "Super+kp_page_up": "Super+KP_Prior",
		"Super+KP_Enter": "Super+KP_Enter", "ctrl+control+kp_add": "", "Ctrl+Alt+KP_5": "Ctrl+Alt+KP_5",
	} {
		c, err := Parse(in)
		if want == "" {
			if err == nil {
				t.Fatalf("%q parsed", in)
			}
			continue
		}
		if err != nil || c.String() != want {
			t.Fatalf("%q = %q, %v; want %q", in, c.String(), err, want)
		}
	}
	for _, k := range []string{"Super+KP_7", "Super+KP_Home", "Super+KP_0", "Super+KP_Insert", "Super+KP_Add",
		"Super+KP_Subtract", "Super+KP_Enter", "Super+Ctrl+7", "Super+Ctrl+U", "Super+Ctrl+M"} {
		c, _ := Parse(k)
		err := Check(c)
		if err == nil || !strings.Contains(err.Error(), "already a key of the desktop") {
			t.Fatalf("%s: %v", k, err)
		}
	}
	// A keypad digit alone types it.
	c, _ := Parse("KP_7")
	if err := Check(c); err == nil || !strings.Contains(err.Error(), "types text") {
		t.Fatalf("KP_7 alone: %v", err)
	}
	for _, k := range []string{"Ctrl+Alt+KP_5", "Super+Alt+KP_7", "Super+Shift+KP_Home"} {
		c, _ := Parse(k)
		if err := Check(c); err != nil {
			t.Fatalf("%s refused: %v", k, err)
		}
	}
	s := Defaults()
	s["screenshot.region"] = "Ctrl+Alt+KP_5"
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if b := s.Bindings(); b[0].Keys != "Ctrl+Alt+KP_5" {
		t.Fatalf("bindings %v", b)
	}
}

func TestDefaultsValid(t *testing.T) {
	if err := Defaults().Validate(); err != nil {
		t.Fatal(err)
	}
	s := Defaults()
	s["screenshot.window"] = "Print"
	if err := s.Validate(); err == nil {
		t.Fatal("the same keys twice accepted")
	}
	s = Defaults()
	s["screenshot.other"] = "Ctrl+Print"
	if err := s.Validate(); err == nil {
		t.Fatal("unknown action accepted")
	}
}

func TestLoadSave(t *testing.T) {
	path := Path(t.TempDir())
	s, problems, err := Load(path)
	if err != nil || len(problems) != 0 || s["screenshot.region"] != "Print" {
		t.Fatalf("missing file: %v %v %v", s, problems, err)
	}
	s["screenshot.region"] = "super+shift+s"
	s["screenshot.window"] = ""
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	got, problems, err := Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("%v %v", problems, err)
	}
	if got["screenshot.region"] != "Super+Shift+S" || got["screenshot.window"] != "" || got["screenshot.display"] != "Shift+Print" {
		t.Fatalf("loaded %v", got)
	}
	// A broken line keeps its default and is reported.
	if err := os.WriteFile(path, []byte("screenshot.region = Super+L\nnonsense\nscreenshot.window = Ctrl+Print\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, problems, _ = Load(path)
	if len(problems) != 2 || got["screenshot.region"] != "Print" || got["screenshot.window"] != "Ctrl+Print" {
		t.Fatalf("loaded %v, problems %v", got, problems)
	}
	bad := Defaults()
	bad["screenshot.region"] = "Shift+A"
	if err := Save(path, bad); err == nil {
		t.Fatal("saved a typing key")
	}
}

func TestBindings(t *testing.T) {
	b := Defaults().Bindings()
	var keys []string
	for _, k := range b {
		keys = append(keys, k.Keys+" "+strings.Join(k.Command[3:], " "))
	}
	want := "Print screenshot take region|Shift+Print screenshot take display|Alt+Print screenshot take window|Alt+Sys_Req screenshot take window"
	if strings.Join(keys, "|") != want {
		t.Fatalf("bindings %q", strings.Join(keys, "|"))
	}
	off := Defaults()
	off["screenshot.display"] = ""
	if len(off.Bindings()) != 3 {
		t.Fatal("a shortcut turned off is still bound")
	}
}
