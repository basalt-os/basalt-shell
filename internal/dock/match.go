package dock

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Index finds the application a window belongs to. A Wayland window
// names itself with its app id, an X11 one (XWayland) with its WM_CLASS
// class and instance; neither always equals the desktop entry's id. The
// tiers, most certain first:
//
//  1. the desktop id, as written, then in any case ("firefox",
//     "org.gnome.Nautilus", Flatpak ids such as "org.mozilla.firefox");
//  2. the entry's StartupWMClass ("Alacritty", Electron apps' "Code");
//  3. the last part of a reverse-DNS id on either side ("org.gnome.Ptyxis"
//     for a window "ptyxis", "org.mozilla.firefox" for an entry "firefox");
//  4. the program the entry runs ("featherpad" for FeatherPad);
//  5. the entry's icon name, then its name ("Mousepad" as an X11 class);
//  6. the systemd unit the window's process runs in (Unit): the shell
//     starts each app in app-basalt-<id>-<random>.service, Flatpak in
//     app-flatpak-<id>-<n>.scope, other launchers in app-<launcher>-<id>.
//     Last, and never for a terminal: a program started from a terminal
//     runs in the terminal's unit.
//
// Within a tier, entries sorted by name win (apps.List order), so the
// answer is stable.
//
// Tiers 2 to 5 are names only: an entry's StartupWMClass, icon or name
// may be what another program's window goes by too. Every Quickshell
// program's window is "org.quickshell", which Settings claims as its
// StartupWMClass, so the installer's window (Quickshell too) would show
// as Settings. Two rules let the process speak instead (MatchProc):
//
//   - a StartupWMClass that several entries give names none of them:
//     the unit picks the one it names, else the first by name;
//   - a match by name gives way to the unit when the unit belongs to
//     another entry and that entry runs the window's own program
//     ("quickshell -p /usr/share/basalt-installer/gui" for the
//     installer's window, whose program is quickshell). A program a
//     shell-started app opens in its own unit (an editor opened from the
//     file manager) is not the program the unit's entry runs, so it keeps
//     its own match.
//
// A match by desktop id (tier 1) is never overruled.
type Index struct {
	list  []apps.App
	tiers []map[string]int
	units map[string]int
	// claims: the entries that give each StartupWMClass (lowercased), in
	// list order.
	claims map[string][]int
}

const (
	tierID = iota
	tierIDFold
	tierClass
	tierSegment
	tierExec
	tierIcon
	tierName
	tierCount
)

// NewIndex indexes the installed applications.
func NewIndex(list []apps.App) *Index {
	x := &Index{list: list, units: map[string]int{}, claims: map[string][]int{}}
	x.tiers = make([]map[string]int, tierCount)
	for i := range x.tiers {
		x.tiers[i] = map[string]int{}
	}
	put := func(tier int, key string, i int) {
		if key == "" {
			return
		}
		if _, ok := x.tiers[tier][key]; !ok {
			x.tiers[tier][key] = i
		}
	}
	for i, a := range list {
		put(tierID, a.ID, i)
		put(tierIDFold, strings.ToLower(a.ID), i)
		put(tierClass, strings.ToLower(a.WMClass), i)
		if c := strings.ToLower(a.WMClass); c != "" {
			x.claims[c] = append(x.claims[c], i)
		}
		if seg := lastSeg(a.ID); seg != strings.ToLower(a.ID) {
			put(tierSegment, seg, i)
		}
		put(tierExec, execName(a.Exec), i)
		put(tierIcon, strings.ToLower(iconName(a.Icon)), i)
		put(tierName, strings.ToLower(a.Name), i)
		if !hasCategory(a, "TerminalEmulator") {
			if _, ok := x.units[unitKey(a.ID)]; !ok {
				x.units[unitKey(a.ID)] = i
			}
		}
	}
	return x
}

// lastSeg is the part after the last dot, lowercased ("ptyxis").
func lastSeg(id string) string {
	id = strings.ToLower(id)
	if i := strings.LastIndex(id, "."); i >= 0 {
		return id[i+1:]
	}
	return id
}

// iconName: an icon given as a path counts by its file name.
func iconName(icon string) string {
	if strings.Contains(icon, "/") {
		icon = filepath.Base(icon)
		if ext := filepath.Ext(icon); ext != "" {
			icon = strings.TrimSuffix(icon, ext)
		}
	}
	return icon
}

// execName is the program an Exec line runs, lowercased, without its
// directory; "env VAR=x prog" counts as prog. Flatpak's launcher says
// nothing (its entries are found by id).
func execName(exec string) string {
	for _, f := range strings.Fields(exec) {
		f = strings.Trim(f, `"'`)
		if f == "env" || strings.Contains(f, "=") {
			continue
		}
		name := strings.ToLower(filepath.Base(f))
		if name == "flatpak" || name == "sh" || name == "bash" {
			return ""
		}
		return name
	}
	return ""
}

// reUnitChar is the escaping the shell's launch applies to an id in a
// unit name (internal/shell/launch.go).
var reUnitChar = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

func unitKey(id string) string {
	return strings.ToLower(strings.Trim(reUnitChar.ReplaceAllString(id, "_"), "_"))
}

var (
	reBasaltUnit  = regexp.MustCompile(`^app-basalt-(.+)-[0-9a-f]{8}\.service$`)
	reFlatpakUnit = regexp.MustCompile(`^app-flatpak-(.+)-[0-9]+\.scope$`)
	// The XDG standard for applications started by a desktop's launcher:
	// app-<launcher>-<id>-<random>.scope or app-<launcher>-<id>@<random>.service,
	// with "-" inside the id written \x2d.
	reXDGScope   = regexp.MustCompile(`^app-[^-]+-(.+)-[^-]+\.scope$`)
	reXDGService = regexp.MustCompile(`^app-[^-]+-(.+)@[^@]*\.service$`)
)

// UnitApp is the application id a process's cgroup names (the line of
// /proc/PID/cgroup, or its path), or "".
func UnitApp(cgroup string) string {
	leaf := cgroup
	if i := strings.LastIndex(leaf, "/"); i >= 0 {
		leaf = leaf[i+1:]
	}
	leaf = strings.TrimSpace(leaf)
	for _, re := range []*regexp.Regexp{reBasaltUnit, reFlatpakUnit, reXDGService, reXDGScope} {
		if m := re.FindStringSubmatch(leaf); m != nil {
			return strings.ReplaceAll(m[1], `\x2d`, "-")
		}
	}
	return ""
}

// keys are the names a window goes by: its app id (or X11 class) and its
// X11 instance, without a ".desktop" some apps add.
func keys(w compositor.Window) []string {
	var out []string
	for _, k := range []string{w.AppID, w.Instance} {
		k = strings.TrimSuffix(strings.TrimSpace(k), ".desktop")
		if k != "" {
			out = append(out, k)
		}
	}
	return out
}

// Match is the desktop id of the window's application, or "". unit is
// what UnitApp found for the window's process ("" when unknown).
func (x *Index) Match(w compositor.Window, unit string) string {
	return x.MatchProc(w, unit, "")
}

// MatchProc is Match knowing also the window's program (ProgramName of
// its process, "" when unknown), for the rules on names in the Index
// comment.
func (x *Index) MatchProc(w compositor.Window, unit, program string) string {
	i, tier := x.byName(w)
	if i >= 0 && tier <= tierIDFold {
		return x.list[i].ID
	}
	u := -1
	if unit != "" {
		if j, ok := x.units[unitKey(unit)]; ok {
			u = j
		}
	}
	switch {
	case i < 0 && u < 0:
		return ""
	case i < 0:
		return x.list[u].ID
	case u < 0 || u == i:
		return x.list[i].ID
	}
	if tier == tierClass {
		if c := x.claims[strings.ToLower(x.list[i].WMClass)]; len(c) > 1 {
			for _, j := range c {
				if j == u {
					return x.list[u].ID
				}
			}
		}
	}
	if program != "" && execName(x.list[u].Exec) == program {
		return x.list[u].ID
	}
	return x.list[i].ID
}

// Certain is Match without the unit, and whether the process could not
// change the answer: true only for a match by desktop id. A caller that
// reads the process only when needed (a few file reads per process) asks
// this first.
func (x *Index) Certain(w compositor.Window) (string, bool) {
	i, tier := x.byName(w)
	if i < 0 {
		return "", false
	}
	return x.list[i].ID, tier <= tierIDFold
}

// byName is the entry the names of the window give (-1 for none) and the
// tier that found it.
func (x *Index) byName(w compositor.Window) (int, int) {
	ks := keys(w)
	for _, k := range ks {
		if i, ok := x.tiers[tierID][k]; ok {
			return i, tierID
		}
	}
	for tier := tierIDFold; tier < tierCount; tier++ {
		for _, k := range ks {
			lk := strings.ToLower(k)
			if i, ok := x.tiers[tier][lk]; ok {
				return i, tier
			}
			if tier == tierSegment {
				// A reverse-DNS window id whose last part is an entry's id.
				if seg := lastSeg(k); seg != lk {
					if i, ok := x.tiers[tierIDFold][seg]; ok {
						return i, tierSegment
					}
				}
			}
		}
	}
	return -1, 0
}

// ProgramName is the program a process runs, as execName gives it for
// an Exec line: the file name of /proc/PID/exe, lowercased ("" when it
// cannot be read). exe is that link's target.
func ProgramName(exe string) string {
	exe = strings.TrimSuffix(strings.TrimSpace(exe), " (deleted)")
	if exe == "" {
		return ""
	}
	return strings.ToLower(filepath.Base(exe))
}

// App is the indexed entry with that desktop id.
func (x *Index) App(id string) (apps.App, bool) {
	if i, ok := x.tiers[tierID][id]; ok {
		return x.list[i], true
	}
	return apps.App{}, false
}
