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

// configKeys reads the key combinations the shipped configs bind.
func configKeys(t *testing.T) []string {
	t.Helper()
	var out []string
	sway, err := os.ReadFile(filepath.Join("..", "..", "config", "sway", "config"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^\s*bindsym\s+(?:--\S+\s+)*(\S+)`)
	for _, m := range re.FindAllStringSubmatch(string(sway), -1) {
		out = append(out, strings.ReplaceAll(m[1], "$mod", "Super"))
	}
	niri, err := os.ReadFile(filepath.Join("..", "..", "config", "niri", "config.kdl"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(niri)
	body = body[strings.Index(body, "binds {"):]
	reN := regexp.MustCompile(`(?m)^\s{4}([A-Za-z0-9+_]+)\s`)
	for _, m := range reN.FindAllStringSubmatch(body, -1) {
		out = append(out, strings.ReplaceAll(m[1], "Mod+", "Super+"))
	}
	return out
}

func TestReservedCoversShippedConfigs(t *testing.T) {
	for _, k := range configKeys(t) {
		if strings.HasPrefix(k, "button") || strings.HasPrefix(k, "XF86") || k == "Escape" {
			// Mouse buttons on title bars, media keys (not offered), and
			// Escape inside the voice mode only.
			continue
		}
		c, err := Parse(k)
		if err != nil {
			t.Fatalf("config key %q: %v", k, err)
		}
		if c.Key == "Print" {
			t.Fatalf("the shipped configs still bind %s: the shortcuts include owns Print", k)
		}
		if !reserved[c.String()] {
			t.Fatalf("config key %s (%s) is not reserved", k, c.String())
		}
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
