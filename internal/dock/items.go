package dock

import (
	"sort"
	"strconv"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// NewWindowAction is the desktop action id apps use for a new window;
// the dock's "New window" runs it when the app has it.
const NewWindowAction = "new-window"

// WindowPrefix starts the id of an item for windows no desktop entry
// names ("window:steam_app_570"): shown while they run, never pinned.
const WindowPrefix = "window:"

// Win is a window of an item.
type Win struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Focused   bool   `json:"focused"`
	Minimized bool   `json:"minimized"`
	Workspace string `json:"workspace"`
}

// ActionRef is a desktop action as the dock's menu shows it.
type ActionRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Item is one icon of the dock.
type Item struct {
	// ID is the desktop id, or WindowPrefix and the app id.
	ID      string `json:"id"`
	Name    string `json:"name"`
	Icon    string `json:"icon"`
	Pinned  bool   `json:"pinned"`
	Running bool   `json:"running"`
	Focused bool   `json:"focused"`
	// Entry: a desktop entry backs it, so it can be pinned and launched
	// (a new window).
	Entry   bool        `json:"entry"`
	Windows []Win       `json:"windows"`
	Actions []ActionRef `json:"actions,omitempty"`
}

// Matcher says which desktop id a window belongs to ("" for none).
type Matcher func(compositor.Window) string

// Items are the dock's icons: the pins in their order (those whose
// application is no longer installed are left out, and come back if it
// returns), then the running applications that are not pinned, oldest
// window first. Windows of an item are in the compositor's id order.
func Items(pins []string, list []apps.App, wins []compositor.Window, match Matcher) []Item {
	byID := map[string]apps.App{}
	for _, a := range list {
		byID[a.ID] = a
	}
	groups := map[string][]compositor.Window{}
	var order []string
	for _, w := range sortWindows(wins) {
		id := match(w)
		if id == "" {
			key := w.AppID
			if key == "" {
				key = "#" + w.ID
			}
			id = WindowPrefix + key
		}
		if _, ok := groups[id]; !ok {
			order = append(order, id)
		}
		groups[id] = append(groups[id], w)
	}
	item := func(id string) Item {
		it := Item{ID: id, Windows: []Win{}}
		if a, ok := byID[id]; ok {
			it.Entry = true
			it.Name, it.Icon = a.Name, a.Icon
			for _, act := range a.Actions {
				it.Actions = append(it.Actions, ActionRef{ID: act.ID, Name: act.Name})
			}
		} else {
			key := strings.TrimPrefix(id, WindowPrefix)
			it.Icon = key
			it.Name = prettyID(key)
			if ws := groups[id]; len(ws) > 0 && (it.Name == "" || strings.HasPrefix(key, "#")) {
				it.Name, it.Icon = ws[0].Title, ""
			}
		}
		for _, w := range groups[id] {
			it.Windows = append(it.Windows, Win{ID: w.ID, Title: w.Title, Focused: w.Focused,
				Minimized: w.State == "minimized", Workspace: w.Workspace})
			it.Focused = it.Focused || w.Focused
		}
		it.Running = len(it.Windows) > 0
		return it
	}
	var out []Item
	pinned := map[string]bool{}
	for _, id := range pins {
		if _, ok := byID[id]; !ok || pinned[id] {
			continue
		}
		pinned[id] = true
		it := item(id)
		it.Pinned = true
		out = append(out, it)
	}
	for _, id := range order {
		if pinned[id] {
			continue
		}
		out = append(out, item(id))
	}
	return out
}

// sortWindows orders windows by id, numerically where the ids are numbers
// (sway's and niri's are), so the oldest come first.
func sortWindows(wins []compositor.Window) []compositor.Window {
	out := append([]compositor.Window(nil), wins...)
	sort.SliceStable(out, func(i, j int) bool { return lessID(out[i].ID, out[j].ID) })
	return out
}

func lessID(a, b string) bool {
	x, e1 := strconv.ParseInt(a, 10, 64)
	y, e2 := strconv.ParseInt(b, 10, 64)
	if e1 == nil && e2 == nil {
		return x < y
	}
	return a < b
}

// PrettyID is prettyID for the shell's other surfaces (a notification
// whose app no installed entry names).
func PrettyID(id string) string { return prettyID(id) }

// prettyID turns an app id into a readable name ("org.foo.my-app" gives
// "My app"), as the panel does (shell/apps.js prettyId).
func prettyID(id string) string {
	s := strings.TrimSuffix(id, ".desktop")
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(s))
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Step is what a click on an item does.
type Step struct {
	// Op: "launch" (no window: start the app), "focus", "restore" (a
	// minimized window comes back and gets the focus), "minimize" (the
	// app's only window had the focus) or "none".
	Op     string `json:"op"`
	Window string `json:"window,omitempty"`
}

// Plan decides a click on an item, as GNOME's dash does: an app with no
// window starts; otherwise its window used last gets the focus (brought
// back if minimized); when the app already has the focus, a second click
// goes to its next window, or minimizes its only window where the
// compositor can. recent orders windows by their last focus (higher is
// more recent; missing is never).
func Plan(it Item, recent map[string]int64, canMinimize bool) Step {
	if len(it.Windows) == 0 {
		if it.Entry {
			return Step{Op: "launch"}
		}
		return Step{Op: "none"}
	}
	to := func(w Win) Step {
		if w.Minimized {
			return Step{Op: "restore", Window: w.ID}
		}
		return Step{Op: "focus", Window: w.ID}
	}
	cur := -1
	for i, w := range it.Windows {
		if w.Focused {
			cur = i
		}
	}
	if cur >= 0 {
		if len(it.Windows) == 1 {
			if canMinimize {
				return Step{Op: "minimize", Window: it.Windows[0].ID}
			}
			return Step{Op: "none", Window: it.Windows[0].ID}
		}
		return to(it.Windows[(cur+1)%len(it.Windows)])
	}
	best := it.Windows[0]
	for _, w := range it.Windows[1:] {
		rb, rw := recent[best.ID], recent[w.ID]
		switch {
		case rw > rb:
			best = w
		case rw == rb && best.Minimized && !w.Minimized:
			best = w
		}
	}
	return to(best)
}

// Bring decides what bringing an application forward does, for a click
// on one of its notifications: the window that has the focus stays (and
// is raised again); otherwise the window used last gets the focus,
// brought back if minimized, as Plan does. Unlike a click on the dock it
// never minimizes, never moves on to the next window and never starts the
// app ("none" when it has no window).
func Bring(it Item, recent map[string]int64) Step {
	if len(it.Windows) == 0 {
		return Step{Op: "none"}
	}
	for _, w := range it.Windows {
		if w.Focused {
			return Step{Op: "focus", Window: w.ID}
		}
	}
	return Plan(Item{ID: it.ID, Entry: it.Entry, Windows: it.Windows}, recent, false)
}

// Find is the item with that id, or with that 1-based position when ref
// is a number (Super+Alt+1 is the first icon).
func Find(items []Item, ref string) (Item, bool) {
	for _, it := range items {
		if it.ID == ref {
			return it, true
		}
	}
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(items) {
		return items[n-1], true
	}
	return Item{}, false
}
