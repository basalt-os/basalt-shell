// Package shortcuts is the person's own key shortcuts for shell actions
// (Settings, Keyboard, Shortcuts): today the screenshot tool's three
// ways in. Each shortcut is checked here (known modifiers and keys, not
// one of the keys the shell's compositor configs already bind, not plain
// typing), kept in ~/.config/basalt/shortcuts.conf and turned into the
// compositor's own binding syntax: a sway include and a niri include,
// which the shipped configs read (internal/compositor/sway, niri).
package shortcuts

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// FileName is the settings file in $XDG_CONFIG_HOME/basalt.
const FileName = "shortcuts.conf"

// Path is the settings file under configDir (~/.config).
func Path(configDir string) string { return filepath.Join(configDir, "basalt", FileName) }

// Action is a shell action a shortcut can start.
type Action struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"` // English; the UI translates it
	Default string   `json:"default"`
	Command []string `json:"-"` // the program and arguments the binding runs
}

// Actions are the actions a shortcut can start, in the order the
// Settings page lists them.
var Actions = []Action{
	{ID: "screenshot.region", Title: "Screenshot of an area, with drawing tools", Default: "Print",
		Command: []string{"basalt-shell-ui", "ipc", "call", "screenshot", "take", "region"}},
	{ID: "screenshot.display", Title: "Screenshot of the whole display", Default: "Shift+Print",
		Command: []string{"basalt-shell-ui", "ipc", "call", "screenshot", "take", "display"}},
	{ID: "screenshot.window", Title: "Screenshot of the focused window", Default: "Alt+Print",
		Command: []string{"basalt-shell-ui", "ipc", "call", "screenshot", "take", "window"}},
	// No default key: laptops have the touchpad key (XF86TouchpadToggle),
	// bound in the shipped configs.
	{ID: TouchpadToggle, Title: "Turn the touchpad on or off", Default: "",
		Command: []string{"basalt-shell-ui", "ipc", "call", "shell", "touchpad", "toggle"}},
}

// TouchpadToggle is the id of the touchpad's shortcut.
const TouchpadToggle = "touchpad.toggle"

// ActionByID finds an action.
func ActionByID(id string) (Action, bool) {
	for _, a := range Actions {
		if a.ID == id {
			return a, true
		}
	}
	return Action{}, false
}

// Settings maps an action to its keys ("Shift+Print"); "" turns it off.
// Actions missing from the map use their default.
type Settings map[string]string

// Defaults are the shipped shortcuts.
func Defaults() Settings {
	s := Settings{}
	for _, a := range Actions {
		s[a.ID] = a.Default
	}
	return s
}

// Normalize fills missing actions with their default and writes every
// combination the canonical way.
func (s Settings) Normalize() Settings {
	out := Defaults()
	for id, keys := range s {
		if _, ok := ActionByID(id); !ok {
			continue
		}
		if c, err := Parse(keys); err == nil {
			out[id] = c.String()
		} else {
			out[id] = keys
		}
	}
	return out
}

// Modifiers, in the order they are written.
var modOrder = []string{"Super", "Ctrl", "Alt", "Shift"}

var modAliases = map[string]string{
	"super": "Super", "mod4": "Super", "logo": "Super", "win": "Super", "meta": "Super", "mod": "Super",
	"ctrl": "Ctrl", "control": "Ctrl",
	"alt": "Alt", "mod1": "Alt",
	"shift": "Shift",
}

// Keys a shortcut may use, by their canonical XKB name; letters and
// digits are added below.
var namedKeys = []string{
	"Print", "Pause", "Scroll_Lock", "Insert", "Delete", "Home", "End", "Page_Up", "Page_Down",
	"Space", "Return", "Tab", "BackSpace", "Escape", "Up", "Down", "Left", "Right",
	"comma", "period", "slash", "minus", "equal", "semicolon", "apostrophe", "grave", "bracketleft", "bracketright", "backslash",
	// The keypad: both keysyms of each key (Num Lock on gives the digit,
	// off the movement key), which is how XKB and the compositors name
	// them and how the window grid binds them.
	"KP_0", "KP_1", "KP_2", "KP_3", "KP_4", "KP_5", "KP_6", "KP_7", "KP_8", "KP_9",
	"KP_Insert", "KP_End", "KP_Down", "KP_Next", "KP_Left", "KP_Begin", "KP_Right", "KP_Home", "KP_Up", "KP_Prior",
	"KP_Delete", "KP_Decimal", "KP_Separator", "KP_Enter", "KP_Add", "KP_Subtract", "KP_Multiply", "KP_Divide",
}

// Keys that start an action on their own, without a modifier: they type
// nothing (Print, Pause, Scroll Lock, Insert and the extra function keys
// F13 to F24 many keyboards and mice can send).
var bareKeys = map[string]bool{"Print": true, "Pause": true, "Scroll_Lock": true, "Insert": true}

var keyCanon = func() map[string]string {
	m := map[string]string{}
	for _, k := range namedKeys {
		m[strings.ToLower(k)] = k
	}
	for c := 'a'; c <= 'z'; c++ {
		m[string(c)] = strings.ToUpper(string(c))
	}
	for c := '0'; c <= '9'; c++ {
		m[string(c)] = string(c)
	}
	for i := 1; i <= 24; i++ {
		f := fmt.Sprintf("F%d", i)
		m[strings.ToLower(f)] = f
		if i >= 13 {
			bareKeys[f] = true
		}
	}
	// Other names people and XKB use for the same keys.
	m["prtsc"], m["printscreen"], m["sys_req"], m["sysrq"] = "Print", "Print", "Print", "Print"
	m["space"], m["enter"], m["esc"], m["del"], m["ins"] = "Space", "Return", "Escape", "Delete", "Insert"
	m["pageup"], m["pagedown"], m["prior"], m["next"] = "Page_Up", "Page_Down", "Page_Up", "Page_Down"
	m["scrolllock"] = "Scroll_Lock"
	m["kp_page_up"], m["kp_page_down"] = "KP_Prior", "KP_Next"
	return m
}()

// Combo is one key combination.
type Combo struct {
	Mods []string // canonical, in modOrder
	Key  string   // canonical XKB name; letters in capitals
}

// String is the combination as people read it and the file keeps it:
// "Super+Shift+S", "Alt+Print".
func (c Combo) String() string {
	if c.Key == "" {
		return ""
	}
	return strings.Join(append(append([]string(nil), c.Mods...), c.Key), "+")
}

func (c Combo) has(mod string) bool {
	for _, m := range c.Mods {
		if m == mod {
			return true
		}
	}
	return false
}

// Parse reads "Shift+Print", "super+shift+s", "Ctrl+Alt+4".
func Parse(s string) (Combo, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Combo{}, nil
	}
	if len(s) > 64 {
		return Combo{}, errors.New(i18n.G("A shortcut is a few keys, like Shift+Print."))
	}
	parts := strings.Split(s, "+")
	key, ok := keyCanon[strings.ToLower(strings.TrimSpace(parts[len(parts)-1]))]
	if !ok {
		return Combo{}, errors.New(i18n.G("%s is not a key a shortcut can use.", strings.TrimSpace(parts[len(parts)-1])))
	}
	seen := map[string]bool{}
	for _, p := range parts[:len(parts)-1] {
		m, ok := modAliases[strings.ToLower(strings.TrimSpace(p))]
		if !ok {
			return Combo{}, errors.New(i18n.G("%s is not a modifier (Super, Ctrl, Alt, Shift).", strings.TrimSpace(p)))
		}
		if seen[m] {
			return Combo{}, errors.New(i18n.G("%s is there twice.", m))
		}
		seen[m] = true
	}
	var c Combo
	for _, m := range modOrder {
		if seen[m] {
			c.Mods = append(c.Mods, m)
		}
	}
	c.Key = key
	return c, nil
}

// reserved are the combinations the shipped sway and niri configs bind
// (config/sway/config, config/niri/config.kdl; the test keeps this list
// and the files in step): a shortcut may not take them over.
var reserved = map[string]bool{}

func init() {
	for _, k := range []string{
		"Super+1", "Super+2", "Super+3", "Super+4", "Super+5",
		"Super+Shift+1", "Super+Shift+2", "Super+Shift+3", "Super+Shift+4", "Super+Shift+5",
		"Super+A", "Super+B", "Super+D", "Super+E", "Super+F", "Super+H", "Super+L", "Super+N", "Super+O",
		"Super+Q", "Super+S", "Super+T", "Super+V", "Super+comma", "Super+Space", "Super+Return", "Super+Escape",
		"Super+Up", "Super+Down", "Super+Left", "Super+Right",
		"Super+Alt+Up", "Super+Alt+Down", "Super+Alt+Left", "Super+Alt+Right", "Super+Alt+Space",
		"Super+Shift+Up", "Super+Shift+Down", "Super+Shift+Left", "Super+Shift+Right",
		"Super+Shift+E", "Super+Shift+Escape", "Super+Shift+Space", "Super+Shift+Return", "Super+Shift+BackSpace", "Super+Shift+A",
		"Alt+Tab", "Ctrl+Alt+Tab",
		// The dock's first nine icons.
		"Super+Alt+1", "Super+Alt+2", "Super+Alt+3", "Super+Alt+4", "Super+Alt+5",
		"Super+Alt+6", "Super+Alt+7", "Super+Alt+8", "Super+Alt+9",
		// The window grid (Super and the keypad, both keysyms of each key,
		// and Super+Ctrl and the letters around 7 8 9 without a keypad).
		"Super+KP_1", "Super+KP_2", "Super+KP_3", "Super+KP_4", "Super+KP_5",
		"Super+KP_6", "Super+KP_7", "Super+KP_8", "Super+KP_9", "Super+KP_0",
		"Super+KP_End", "Super+KP_Down", "Super+KP_Next", "Super+KP_Left", "Super+KP_Begin",
		"Super+KP_Right", "Super+KP_Home", "Super+KP_Up", "Super+KP_Prior", "Super+KP_Insert",
		"Super+KP_Enter", "Super+KP_Add", "Super+KP_Subtract",
		"Super+Ctrl+7", "Super+Ctrl+8", "Super+Ctrl+9", "Super+Ctrl+U", "Super+Ctrl+I", "Super+Ctrl+O",
		"Super+Ctrl+J", "Super+Ctrl+K", "Super+Ctrl+L", "Super+Ctrl+M",
		// The kernel and X's own combinations.
		"Ctrl+Alt+Delete", "Ctrl+Alt+BackSpace",
	} {
		reserved[k] = true
	}
}

// Reserved lists the combinations a shortcut may not use (tests, docs).
func Reserved() []string {
	out := make([]string, 0, len(reserved))
	for k := range reserved {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Check refuses a combination that types (a letter, digit or symbol with
// no modifier or Shift alone), or that the shell already uses.
func Check(c Combo) error {
	if c.Key == "" {
		return nil
	}
	if reserved[c.String()] {
		return errors.New(i18n.G("%s is already a key of the desktop.", c.String()))
	}
	strong := c.has("Super") || c.has("Ctrl") || c.has("Alt")
	if !strong && !bareKeys[c.Key] {
		return errors.New(i18n.G("%s types text: add Super, Ctrl or Alt.", c.String()))
	}
	return nil
}

// Validate checks every shortcut and that no two share keys.
func (s Settings) Validate() error {
	used := map[string]string{}
	ids := make([]string, 0, len(s))
	for id := range s {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, ok := ActionByID(id); !ok {
			return fmt.Errorf("unknown shortcut %q", id)
		}
		c, err := Parse(s[id])
		if err != nil {
			return err
		}
		if err := Check(c); err != nil {
			return err
		}
		if c.Key == "" {
			continue
		}
		if other, ok := used[c.String()]; ok {
			_ = other
			return errors.New(i18n.G("%s is used by two shortcuts.", c.String()))
		}
		used[c.String()] = id
	}
	return nil
}

// Load reads the settings (defaults when the file does not exist). Lines
// that cannot be used are reported and left out (their default applies).
func Load(path string) (Settings, []string, error) {
	s := Settings{}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s.Normalize(), nil, nil
	}
	if err != nil {
		return s.Normalize(), nil, err
	}
	defer f.Close()
	var problems []string
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, keys, ok := strings.Cut(line, "=")
		id, keys = strings.TrimSpace(id), strings.TrimSpace(keys)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s:%d: not id = keys", path, n))
			continue
		}
		if _, ok := ActionByID(id); !ok {
			problems = append(problems, fmt.Sprintf("%s:%d: unknown shortcut %q", path, n, id))
			continue
		}
		c, err := Parse(keys)
		if err == nil {
			err = Check(c)
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s:%d: %v", path, n, err))
			continue
		}
		s[id] = c.String()
	}
	if err := sc.Err(); err != nil {
		return s.Normalize(), problems, err
	}
	s = s.Normalize()
	if err := s.Validate(); err != nil {
		problems = append(problems, err.Error())
		return Defaults(), problems, nil
	}
	return s, problems, nil
}

// Save writes the settings (only the daemon writes this file).
func Save(path string, s Settings) error {
	s = s.Normalize()
	if err := s.Validate(); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Your key shortcuts (Settings, Keyboard, Shortcuts). Written by basalt-shell.\n")
	b.WriteString("# action = keys, such as Shift+Print; nothing after = turns a shortcut off.\n")
	for _, a := range Actions {
		fmt.Fprintf(&b, "%s = %s\n", a.ID, s[a.ID])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Bindings are the compositor bindings for the settings. Alt+Print also
// binds Alt+Sys_Req: with Alt held, XKB's usual keymaps turn the Print
// key into Sys_Req, and some compositors match that symbol only.
func (s Settings) Bindings() []compositor.KeyBinding {
	s = s.Normalize()
	var out []compositor.KeyBinding
	for _, a := range Actions {
		c, err := Parse(s[a.ID])
		if err != nil || c.Key == "" || Check(c) != nil {
			continue
		}
		out = append(out, compositor.KeyBinding{Keys: c.String(), Command: a.Command})
		if c.Key == "Print" && c.has("Alt") {
			out = append(out, compositor.KeyBinding{Keys: strings.TrimSuffix(c.String(), "Print") + "Sys_Req", Command: a.Command})
		}
	}
	return out
}
