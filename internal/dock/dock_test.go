package dock

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// installed is a desktop as Fedora's packages and Flathub describe it
// (trimmed), in apps.List order (by name).
var installed = []apps.App{
	{ID: "Alacritty", Name: "Alacritty", Icon: "Alacritty", Exec: "alacritty", WMClass: "Alacritty", Categories: []string{"System", "TerminalEmulator"}},
	{ID: "code", Name: "Visual Studio Code", Icon: "vscode", Exec: "/usr/share/code/code --unity-launch %F", WMClass: "Code", Categories: []string{"Development"}},
	{ID: "org.mozilla.firefox", Name: "Firefox", Icon: "org.mozilla.firefox", Exec: "/usr/bin/flatpak run --branch=stable --arch=x86_64 --command=firefox --file-forwarding org.mozilla.firefox @@u %u @@", Flatpak: true, Categories: []string{"Network", "WebBrowser"},
		Actions: []apps.Action{{ID: "new-window", Name: "New Window", Exec: "firefox --new-window"}}},
	{ID: "featherpad", Name: "FeatherPad", Icon: "featherpad", Exec: "featherpad %U", Categories: []string{"Utility", "TextEditor"}},
	{ID: "org.gnome.Nautilus", Name: "Files", Icon: "org.gnome.Nautilus", Exec: "nautilus --new-window %U", Categories: []string{"GNOME", "Utility", "Core", "FileManager"}},
	{ID: "foot", Name: "Foot", Icon: "foot", Exec: "foot", Categories: []string{"System", "TerminalEmulator"}},
	{ID: "htop", Name: "Htop", Icon: "htop", Exec: "htop", Terminal: true, Categories: []string{"System", "Monitor"}},
	{ID: "org.keepassxc.KeePassXC", Name: "KeePassXC", Icon: "keepassxc", Exec: "keepassxc %f", Categories: []string{"Utility", "Security"}},
	{ID: "org.xfce.mousepad", Name: "Mousepad", Icon: "org.xfce.mousepad", Exec: "mousepad %U", Categories: []string{"Utility", "TextEditor"}},
	{ID: "org.gnome.Ptyxis", Name: "Ptyxis", Icon: "org.gnome.Ptyxis", Exec: "ptyxis --new-window", Categories: []string{"System", "TerminalEmulator"}},
	{ID: "org.basalt.Settings", Name: "Settings", Icon: "preferences-system", Exec: "basalt-shell-ui ipc call shell settingsPage appearance", WMClass: "org.quickshell", Categories: []string{"Settings"}},
	{ID: "steam", Name: "Steam", Icon: "steam", Exec: "/usr/bin/steam %U", WMClass: "steam", Categories: []string{"Game"}},
}

func TestDefaultsAndNormalize(t *testing.T) {
	d := Defaults()
	if d.Position != Bottom || d.Visibility != Always || d.IconSize != 48 || d.Display != "" || d.Pins != nil {
		t.Fatalf("defaults %+v", d)
	}
	n := Settings{Position: "top", Visibility: "sometimes", IconSize: 500, Pins: []string{"a", " ", "b", "a"},
		Usage: map[string]int{"x": 3, "y": 0, "": 2}}.Normalize()
	if n.Position != Bottom || n.Visibility != Always || n.IconSize != MaxIcon || !reflect.DeepEqual(n.Pins, []string{"a", "b"}) ||
		!reflect.DeepEqual(n.Usage, map[string]int{"x": 3}) {
		t.Fatalf("normalize %+v", n)
	}
	if n := (Settings{IconSize: 8}).Normalize(); n.IconSize != MinIcon {
		t.Fatalf("small icon %d", n.IconSize)
	}
	// An explicit empty pin list stays empty (not the defaults).
	if n := (Settings{Pins: []string{}}).Normalize(); n.Pins == nil {
		t.Fatal("an empty pin list became the defaults")
	}
	// At most maxUsage counts, the most used kept.
	u := map[string]int{}
	for i := 0; i < maxUsage+50; i++ {
		u[strings.Repeat("a", i%7)+string(rune('A'+i%26))+string(rune('a'+i/26))] = i + 1
	}
	n = Settings{Usage: u}.Normalize()
	if len(n.Usage) != maxUsage {
		t.Fatalf("usage kept %d", len(n.Usage))
	}
	for id, c := range n.Usage {
		if c <= 50 {
			t.Fatalf("a rarely used app was kept: %s %d", id, c)
		}
	}
}

func TestLoadSave(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir)
	if !strings.HasSuffix(path, filepath.Join("basalt", "dock.json")) {
		t.Fatalf("path %s", path)
	}
	s, problems, err := Load(path)
	if err != nil || len(problems) != 0 || !reflect.DeepEqual(s, Defaults()) {
		t.Fatalf("missing file: %+v %v %v", s, problems, err)
	}
	s.Position, s.IconSize, s.Display, s.Visibility = Left, 40, "DP-2", AutoHide
	s.Pins = []string{"foot", "org.mozilla.firefox"}
	s.Usage = map[string]int{"foot": 4}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	got, problems, err := Load(path)
	if err != nil || len(problems) != 0 || !reflect.DeepEqual(got, s.Normalize()) {
		t.Fatalf("round trip: %+v %v %v", got, problems, err)
	}
	// Defaults saved keep "pins": null, so new default apps still show.
	if err := Save(path, Defaults()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"pins": null`) {
		t.Fatalf("saved defaults: %s", b)
	}
	// A hand edit with a mistake: reported, the rest kept.
	_ = os.WriteFile(path, []byte(`{"position":"top","icon_size":56,"pins":["foot"]}`), 0o644)
	got, problems, _ = Load(path)
	if len(problems) != 1 || got.Position != Bottom || got.IconSize != 56 || !reflect.DeepEqual(got.Pins, []string{"foot"}) {
		t.Fatalf("hand edit: %+v %v", got, problems)
	}
	_ = os.WriteFile(path, []byte(`{not json`), 0o644)
	got, problems, _ = Load(path)
	if len(problems) != 1 || !reflect.DeepEqual(got, Defaults()) {
		t.Fatalf("broken file: %+v %v", got, problems)
	}
}

func TestApply(t *testing.T) {
	s := Defaults()
	str := func(v string) *string { return &v }
	num := func(v int) *int { return &v }
	got, err := s.Apply(Change{Position: str(Right), IconSize: num(64), Visibility: str(AutoHide), Display: str(" eDP-1 ")})
	if err != nil || got.Position != Right || got.IconSize != 64 || got.Visibility != AutoHide || got.Display != "eDP-1" {
		t.Fatalf("apply %+v %v", got, err)
	}
	for _, c := range []Change{{Position: str("top")}, {Visibility: str("never")}, {IconSize: num(16)}, {IconSize: num(200)}, {Display: str("a\nb")}} {
		if _, err := s.Apply(c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	// Every display again.
	got, _ = got.Apply(Change{Display: str("")})
	if got.Display != "" {
		t.Fatal("display not cleared")
	}
}

func TestDefaultPins(t *testing.T) {
	// The preferred ids, in the order browser, files, terminal, Settings.
	want := []string{"org.mozilla.firefox", "org.gnome.Nautilus", "foot", "org.basalt.Settings"}
	if got := DefaultPins(installed); !reflect.DeepEqual(got, want) {
		t.Fatalf("default pins %v", got)
	}
	// Without the preferred ones, the first app of the category; nothing
	// for a kind that is not installed.
	var few []apps.App
	for _, a := range installed {
		if a.ID != "foot" && a.ID != "org.gnome.Ptyxis" && a.ID != "org.gnome.Nautilus" && a.ID != "org.basalt.Settings" {
			few = append(few, a)
		}
	}
	if got := DefaultPins(few); !reflect.DeepEqual(got, []string{"org.mozilla.firefox", "Alacritty"}) {
		t.Fatalf("fallback pins %v", got)
	}
	if got := (Settings{}).EffectivePins(installed); !reflect.DeepEqual(got, want) {
		t.Fatalf("effective defaults %v", got)
	}
	if got := (Settings{Pins: []string{}}).EffectivePins(installed); len(got) != 0 {
		t.Fatalf("effective empty %v", got)
	}
}

func TestPinUnpinMove(t *testing.T) {
	p := []string{"a", "b", "c"}
	if got := Pin(p, "d", -1); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("append %v", got)
	}
	if got := Pin(p, "d", 0); !reflect.DeepEqual(got, []string{"d", "a", "b", "c"}) {
		t.Fatalf("first %v", got)
	}
	if got := Pin(p, "c", 0); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("pin again moves %v", got)
	}
	if got := Unpin(p, "b"); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("unpin %v", got)
	}
	if !reflect.DeepEqual(p, []string{"a", "b", "c"}) {
		t.Fatalf("input changed %v", p)
	}
	for _, c := range []struct {
		id   string
		to   int
		want []string
	}{
		{"a", 2, []string{"b", "c", "a"}},
		{"a", 99, []string{"b", "c", "a"}},
		{"c", 0, []string{"c", "a", "b"}},
		{"c", -3, []string{"c", "a", "b"}},
		{"b", 1, []string{"a", "b", "c"}},
	} {
		got, ok := Move(p, c.id, c.to)
		if !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("move %s to %d: %v", c.id, c.to, got)
		}
	}
	if _, ok := Move(p, "z", 0); ok {
		t.Fatal("moved an id that is not pinned")
	}
}

func TestFrequent(t *testing.T) {
	u := map[string]int{"a": 2, "b": 9, "c": 2, "d": 0}
	if got := Frequent(u, 2); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Fatalf("frequent %v", got)
	}
	if got := Frequent(u, -1); !reflect.DeepEqual(got, []string{"b", "a", "c"}) {
		t.Fatalf("all %v", got)
	}
}

func TestMatch(t *testing.T) {
	x := NewIndex(installed)
	for _, c := range []struct {
		w    compositor.Window
		unit string
		want string
	}{
		// The desktop id, exactly or in another case.
		{compositor.Window{AppID: "foot"}, "", "foot"},
		{compositor.Window{AppID: "org.gnome.Nautilus"}, "", "org.gnome.Nautilus"},
		{compositor.Window{AppID: "org.gnome.nautilus"}, "", "org.gnome.Nautilus"},
		// Flatpak: the app id is the Flatpak id is the desktop id.
		{compositor.Window{AppID: "org.mozilla.firefox"}, "", "org.mozilla.firefox"},
		// The Flatpak Firefox on Wayland may say "firefox": the last part
		// of the entry's reverse-DNS id.
		{compositor.Window{AppID: "firefox"}, "", "org.mozilla.firefox"},
		// StartupWMClass: Electron's X11 class, Alacritty's.
		{compositor.Window{AppID: "Code", XWayland: true, Instance: "code"}, "", "code"},
		{compositor.Window{AppID: "Alacritty"}, "", "Alacritty"},
		// An X11 window: the class names it, or the instance.
		{compositor.Window{AppID: "Steam", XWayland: true, Instance: "steamwebhelper"}, "", "steam"},
		{compositor.Window{AppID: "FeatherPad", XWayland: true}, "", "featherpad"},
		{compositor.Window{AppID: "Mousepad", XWayland: true, Instance: "mousepad"}, "", "org.xfce.mousepad"},
		// The last part of a reverse-DNS id ("ptyxis" for org.gnome.Ptyxis).
		{compositor.Window{AppID: "ptyxis"}, "", "org.gnome.Ptyxis"},
		// The program the entry runs, and its icon name.
		{compositor.Window{AppID: "keepassxc"}, "", "org.keepassxc.KeePassXC"},
		{compositor.Window{AppID: "vscode"}, "", "code"},
		// The shell's own Settings window (Quickshell's app id).
		{compositor.Window{AppID: "org.quickshell"}, "", "org.basalt.Settings"},
		// A ".desktop" some apps add.
		{compositor.Window{AppID: "foot.desktop"}, "", "foot"},
		// Nothing by name: the systemd unit (a terminal app the shell
		// started: htop runs in foot's window).
		{compositor.Window{AppID: "unknown-thing"}, "htop", "htop"},
		// A terminal's unit never claims windows started from it.
		{compositor.Window{AppID: "xeyes"}, "foot", ""},
		{compositor.Window{AppID: "steam_app_570"}, "", ""},
		{compositor.Window{}, "", ""},
	} {
		if got := x.Match(c.w, c.unit); got != c.want {
			t.Errorf("match %+v (unit %q) = %q, want %q", c.w, c.unit, got, c.want)
		}
	}
	if a, ok := x.App("foot"); !ok || a.Name != "Foot" {
		t.Fatal("App(foot)")
	}
}

func TestUnitApp(t *testing.T) {
	for in, want := range map[string]string{
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-org.gnome.Nautilus-1a2b3c4d.service": "org.gnome.Nautilus",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-gnome-calculator-0f0f0f0f.service":   "gnome-calculator",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-flatpak-org.mozilla.firefox-123456.scope":   "org.mozilla.firefox",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-gnome\\x2dcalculator-4242.scope":      "gnome-calculator",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-kde-org.kde.dolphin@a1b2.service":           "org.kde.dolphin",
		"0::/user.slice/user-1000.slice/session-2.scope":                                                            "",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/basalt-shelld.service":                          "",
		"": "",
	} {
		if got := UnitApp(in); got != want {
			t.Errorf("UnitApp(%q) = %q, want %q", in, got, want)
		}
	}
}

func matcher(x *Index) Matcher { return func(w compositor.Window) string { return x.Match(w, "") } }

func TestItems(t *testing.T) {
	x := NewIndex(installed)
	wins := []compositor.Window{
		{ID: "12", AppID: "org.xfce.mousepad", Title: "notes.txt", Workspace: "1"},
		{ID: "9", AppID: "foot", Title: "~", Workspace: "1", Focused: true},
		{ID: "15", AppID: "foot", Title: "make", Workspace: "2", State: "minimized"},
		{ID: "20", AppID: "steam_app_570", Title: "Dota 2", Workspace: "1"},
		{ID: "30", AppID: "", Title: "untitled", Workspace: "1"},
		{ID: "8", AppID: "org.mozilla.firefox", Title: "Start Page", Workspace: "1"},
	}
	pins := []string{"org.mozilla.firefox", "gone.App", "org.gnome.Nautilus", "foot"}
	items := Items(pins, installed, wins, matcher(x))
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	// Pins first (an uninstalled pin left out), then running apps by their
	// oldest window.
	want := []string{"org.mozilla.firefox", "org.gnome.Nautilus", "foot", "org.xfce.mousepad", "window:steam_app_570", "window:#30"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("order %v", ids)
	}
	ff, files, ft, mp, game, anon := items[0], items[1], items[2], items[3], items[4], items[5]
	if !ff.Pinned || !ff.Running || ff.Focused || len(ff.Windows) != 1 || !ff.Entry || len(ff.Actions) != 1 || ff.Actions[0].Name != "New Window" {
		t.Fatalf("firefox %+v", ff)
	}
	if !files.Pinned || files.Running || len(files.Windows) != 0 || files.Name != "Files" {
		t.Fatalf("files %+v", files)
	}
	if !ft.Focused || len(ft.Windows) != 2 || ft.Windows[0].ID != "9" || !ft.Windows[1].Minimized {
		t.Fatalf("foot %+v", ft)
	}
	if mp.Pinned || !mp.Running || !mp.Entry {
		t.Fatalf("mousepad %+v", mp)
	}
	if game.Entry || game.Name != "Steam app 570" || game.Icon != "steam_app_570" {
		t.Fatalf("game %+v", game)
	}
	if anon.Entry || anon.Name != "untitled" {
		t.Fatalf("anonymous window %+v", anon)
	}
	// No windows: the pins alone.
	if items := Items(pins, installed, nil, matcher(x)); len(items) != 3 || items[2].Running {
		t.Fatalf("pins only %+v", items)
	}
	if it, ok := Find(items, "2"); !ok || it.ID != "org.gnome.Nautilus" {
		t.Fatal("Find by position")
	}
	if it, ok := Find(items, "foot"); !ok || it.ID != "foot" {
		t.Fatal("Find by id")
	}
	if _, ok := Find(items, "7"); ok {
		t.Fatal("Find out of range")
	}
}

func TestPlan(t *testing.T) {
	w := func(id string, focused, min bool) Win { return Win{ID: id, Focused: focused, Minimized: min} }
	for _, c := range []struct {
		name   string
		it     Item
		recent map[string]int64
		canMin bool
		want   Step
	}{
		{"not running: launch", Item{Entry: true}, nil, true, Step{Op: "launch"}},
		{"no entry, no window: nothing", Item{}, nil, true, Step{Op: "none"}},
		{"one window, not focused: focus", Item{Windows: []Win{w("1", false, false)}}, nil, true, Step{Op: "focus", Window: "1"}},
		{"one window, minimized: restore", Item{Windows: []Win{w("1", false, true)}}, nil, true, Step{Op: "restore", Window: "1"}},
		{"one window, focused: minimize", Item{Windows: []Win{w("1", true, false)}}, nil, true, Step{Op: "minimize", Window: "1"}},
		{"one window, focused, no minimize: nothing", Item{Windows: []Win{w("1", true, false)}}, nil, false, Step{Op: "none", Window: "1"}},
		{"several, focused: the next", Item{Windows: []Win{w("1", true, false), w("2", false, false)}}, nil, true, Step{Op: "focus", Window: "2"}},
		{"several, the last focused: wraps", Item{Windows: []Win{w("1", false, false), w("2", true, false)}}, nil, true, Step{Op: "focus", Window: "1"}},
		{"several, next minimized: restore", Item{Windows: []Win{w("1", true, false), w("2", false, true)}}, nil, true, Step{Op: "restore", Window: "2"}},
		{"several, none focused: the last used", Item{Windows: []Win{w("1", false, false), w("2", false, false), w("3", false, false)}},
			map[string]int64{"1": 4, "2": 9, "3": 2}, true, Step{Op: "focus", Window: "2"}},
		{"never focused: a shown one before a minimized one", Item{Windows: []Win{w("1", false, true), w("2", false, false)}},
			nil, true, Step{Op: "focus", Window: "2"}},
	} {
		if got := Plan(c.it, c.recent, c.canMin); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A click on a notification brings its app forward: never a minimize, a
// move to the next window or a launch.
func TestBring(t *testing.T) {
	w := func(id string, focused, min bool) Win { return Win{ID: id, Focused: focused, Minimized: min} }
	for _, c := range []struct {
		name   string
		it     Item
		recent map[string]int64
		want   Step
	}{
		{"not running: nothing (no launch)", Item{Entry: true}, nil, Step{Op: "none"}},
		{"one window, focused: stays focused (no minimize)", Item{Windows: []Win{w("1", true, false)}}, nil, Step{Op: "focus", Window: "1"}},
		{"several, one focused: that one (no cycling)", Item{Windows: []Win{w("1", false, false), w("2", true, false)}}, map[string]int64{"1": 9}, Step{Op: "focus", Window: "2"}},
		{"one window, minimized: restore", Item{Windows: []Win{w("1", false, true)}}, nil, Step{Op: "restore", Window: "1"}},
		{"several, none focused: the last used", Item{Windows: []Win{w("1", false, false), w("2", false, true), w("3", false, false)}},
			map[string]int64{"1": 4, "2": 9, "3": 2}, Step{Op: "restore", Window: "2"}},
	} {
		if got := Bring(c.it, c.recent); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestSmallIconsAndEdgeGap(t *testing.T) {
	num := func(v int) *int { return &v }
	s := Defaults()
	if s.Gap() != DefaultEdgeGap {
		t.Fatalf("default gap %d", s.Gap())
	}
	// A file from before the setting keeps today's look.
	old := Settings{Position: Bottom, IconSize: 48}.Normalize()
	if old.EdgeGap == nil || *old.EdgeGap != DefaultEdgeGap {
		t.Fatalf("old file gap %v", old.EdgeGap)
	}
	for _, size := range []int{20, 24} {
		got, err := s.Apply(Change{IconSize: num(size)})
		if err != nil || got.IconSize != size {
			t.Fatalf("icon %d: %+v %v", size, got, err)
		}
	}
	got, err := s.Apply(Change{EdgeGap: num(0)})
	if err != nil || got.Gap() != 0 || *got.EdgeGap != 0 {
		t.Fatalf("flush: %+v %v", got, err)
	}
	// Flush survives a save and a load (0 is not "unset").
	path := filepath.Join(t.TempDir(), "dock.json")
	if err := Save(path, got); err != nil {
		t.Fatal(err)
	}
	back, _, err := Load(path)
	if err != nil || back.Gap() != 0 {
		t.Fatalf("reload flush: %d %v", back.Gap(), err)
	}
	for _, c := range []Change{{EdgeGap: num(-1)}, {EdgeGap: num(MaxEdgeGap + 1)}, {IconSize: num(19)}} {
		if _, err := s.Apply(c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	if n := (Settings{EdgeGap: num(500)}).Normalize(); n.Gap() != MaxEdgeGap {
		t.Fatalf("gap clamp %d", n.Gap())
	}
}
