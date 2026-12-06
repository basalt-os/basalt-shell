package shell

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/compositor/fake"
)

var notifApps = []apps.App{
	{ID: "com.slack.Slack", Name: "Slack", Icon: "com.slack.Slack", Exec: "/usr/bin/flatpak run --branch=stable --arch=x86_64 --command=com.slack.Slack com.slack.Slack", WMClass: "Slack", Flatpak: true},
	{ID: "foot", Name: "Foot", Icon: "foot", Exec: "foot", Categories: []string{"TerminalEmulator"}},
	{ID: "org.gnome.Nautilus", Name: "Arquivos", Icon: "org.gnome.Nautilus", Exec: "nautilus --new-window", NameC: "Files"},
	{ID: "org.mozilla.firefox", Name: "Firefox", Icon: "org.mozilla.firefox", Exec: "firefox %u"},
}

// The sender of a notification, from the hints senders give, most certain
// first; never a generic "App" when one of them names it.
func TestResolveNotificationApp(t *testing.T) {
	cg := func(pid int) string {
		switch pid {
		case 11:
			return "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-flatpak-com.slack.Slack-3338.scope"
		case 12:
			return "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-org.gnome.Nautilus-0a1b2c3d.service"
		case 13:
			// notify-send typed in a terminal runs in the terminal's unit.
			return "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-foot-0a1b2c3d.service"
		}
		return ""
	}
	for _, c := range []struct {
		name string
		q    NotificationQuery
		want NotificationApp
	}{
		// The portal's GTK backend: no app name, the app id as desktop-entry
		// (what Slack's Flatpak sends).
		{"portal: desktop-entry only", NotificationQuery{DesktopEntry: "com.slack.Slack"},
			NotificationApp{App: "com.slack.Slack", Name: "Slack", Icon: "com.slack.Slack", By: "desktop-entry"}},
		{"desktop-entry with .desktop", NotificationQuery{DesktopEntry: "org.mozilla.firefox.desktop"},
			NotificationApp{App: "org.mozilla.firefox", Name: "Firefox", Icon: "org.mozilla.firefox", By: "desktop-entry"}},
		{"desktop-entry by its last part", NotificationQuery{DesktopEntry: "firefox", AppName: "Firefox"},
			NotificationApp{App: "org.mozilla.firefox", Name: "Firefox", Icon: "org.mozilla.firefox", By: "desktop-entry"}},
		{"desktop-entry wins over the app name", NotificationQuery{DesktopEntry: "com.slack.Slack", AppName: "Firefox"},
			NotificationApp{App: "com.slack.Slack", Name: "Slack", Icon: "com.slack.Slack", By: "desktop-entry"}},
		{"the translated name", NotificationQuery{DesktopEntry: "org.gnome.Nautilus", AppName: "Files"},
			NotificationApp{App: "org.gnome.Nautilus", Name: "Arquivos", Icon: "org.gnome.Nautilus", By: "desktop-entry"}},
		{"a Flatpak's scope", NotificationQuery{AppName: "electron", SenderPID: 11},
			NotificationApp{App: "com.slack.Slack", Name: "Slack", Icon: "com.slack.Slack", By: "sender-pid"}},
		{"the shell's launch unit", NotificationQuery{SenderPID: 12},
			NotificationApp{App: "org.gnome.Nautilus", Name: "Arquivos", Icon: "org.gnome.Nautilus", By: "sender-pid"}},
		{"a terminal's unit names no sender", NotificationQuery{AppName: "notify-send", SenderPID: 13},
			NotificationApp{Name: "notify-send", By: ""}},
		{"the app name", NotificationQuery{AppName: "Slack"},
			NotificationApp{App: "com.slack.Slack", Name: "Slack", Icon: "com.slack.Slack", By: "app-name"}},
		{"the app name, its X11 class", NotificationQuery{AppName: "slack"},
			NotificationApp{App: "com.slack.Slack", Name: "Slack", Icon: "com.slack.Slack", By: "app-name"}},
		{"the untranslated name in a translated session", NotificationQuery{AppName: "files"},
			NotificationApp{App: "org.gnome.Nautilus", Name: "Arquivos", Icon: "org.gnome.Nautilus", By: "app-name"}},
		{"the app icon", NotificationQuery{AppName: "Build bot", AppIcon: "org.mozilla.firefox"},
			NotificationApp{App: "org.mozilla.firefox", Name: "Firefox", Icon: "org.mozilla.firefox", By: "app-icon"}},
		{"an unknown desktop-entry: a name from it", NotificationQuery{DesktopEntry: "org.example.LabChat"},
			NotificationApp{Name: "LabChat"}},
		{"an unknown app: its own name and icon", NotificationQuery{AppName: "Backup", AppIcon: "/usr/share/icons/backup.png"},
			NotificationApp{Name: "Backup", Icon: "/usr/share/icons/backup.png"}},
		{"nothing at all: no name", NotificationQuery{}, NotificationApp{}},
	} {
		if got := ResolveNotificationApp(notifApps, c.q, cg); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// notifCore is a core with Slack's window on workspace 2 (not visible) and
// foot focused on workspace 1.
func notifCore(t *testing.T) (*Core, *fake.Adapter) {
	t.Helper()
	t.Setenv("BASALT_SHELL_NO_UNIT", "1")
	c, fk, _ := newCore(t)
	c.appsCache = notifApps
	c.appsTime = time.Now().Add(time.Hour)
	fk.Lock()
	fk.Wins = append(fk.Wins, compositor.Window{ID: "7", AppID: "Slack", Title: "Slack | general", Workspace: "11", Rect: compositor.Rect{W: 800, H: 600}})
	fk.Unlock()
	return c, fk
}

func notifCalls(fk *fake.Adapter) []string {
	var out []string
	for _, s := range fk.CallLog() {
		if !strings.HasPrefix(s, "style") {
			out = append(out, s)
		}
	}
	return out
}

// A click on a notification brings its app's window forward, on another
// workspace or minimized; a button does not move windows; the activity
// log names the app, never the notification's text.
func TestActivateNotification(t *testing.T) {
	c, fk := notifCore(t)
	ctx := context.Background()
	ui := netSession(c, RoleUI)
	res, err := netCall(ui, "notification.activate", map[string]any{"app": "com.slack.Slack", "name": "Slack", "kind": "default", "action": "default"})
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	if m["allowed"] != true || m["op"] != "focus" || m["window"] != "7" {
		t.Fatalf("click: %+v", m)
	}
	if got := notifCalls(fk); len(got) != 1 || got[0] != "focus 7" {
		t.Fatalf("compositor calls %v", got)
	}
	// Focused already: stays (no minimize, as a dock click would).
	if res, err = netCall(ui, "notification.activate", map[string]any{"app": "com.slack.Slack", "kind": "focus"}); err != nil || res.(map[string]any)["op"] != "focus" {
		t.Fatalf("second click: %+v %v", res, err)
	}
	// Minimized: restored.
	if err := fk.Minimize(ctx, "7"); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.desktop = Desktop{}
	c.mu.Unlock()
	if res, err = netCall(ui, "notification.activate", map[string]any{"app": "com.slack.Slack", "kind": "default"}); err != nil || res.(map[string]any)["op"] != "restore" {
		t.Fatalf("minimized: %+v %v", res, err)
	}
	// A button: the app is told, no window moves.
	before := len(notifCalls(fk))
	if res, err = netCall(ui, "notification.activate", map[string]any{"app": "com.slack.Slack", "kind": "action", "action": "mark-read", "label": "Mark as read"}); err != nil || res.(map[string]any)["op"] != "none" {
		t.Fatalf("button: %+v %v", res, err)
	}
	// An app with no window, an unknown app, a dock position: nothing moves.
	for _, app := range []string{"org.mozilla.firefox", "org.example.Gone", "1", "3"} {
		if res, err = netCall(ui, "notification.activate", map[string]any{"app": app, "kind": "default"}); err != nil || res.(map[string]any)["op"] != "none" {
			t.Fatalf("%s: %+v %v", app, res, err)
		}
	}
	if got := notifCalls(fk); len(got) != before {
		t.Fatalf("windows moved: %v", got[before:])
	}
	if _, err = netCall(ui, "notification.activate", map[string]any{"kind": "open"}); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
	log := auditText(c)
	for _, want := range []string{"Opened a notification of Slack", "Chose Mark as read on a notification of Slack"} {
		if !strings.Contains(log, want) {
			t.Errorf("activity log lacks %q:\n%s", want, log)
		}
	}
}

// Agents neither click notifications nor resolve their senders, and a
// click right after agent input is refused: the UI then tells the app
// nothing (it invokes the action only after a yes).
func TestActivateNotificationRefused(t *testing.T) {
	c, fk := notifCore(t)
	agent := &session{s: &Server{Core: c}, role: RoleAgent, pid: 100, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}
	settings := netSession(c, RoleSettings)
	for _, ss := range []*session{agent, settings} {
		for _, op := range []string{"notification.app", "notification.activate"} {
			if _, err := netCall(ss, op, map[string]any{"app": "com.slack.Slack", "kind": "default", "desktop_entry": "com.slack.Slack"}); err == nil {
				t.Errorf("%s by %s accepted", op, ss.role)
			}
		}
	}
	ui := netSession(c, RoleUI)
	done := c.inputStart()
	done()
	for _, kind := range []string{"default", "focus", "action", "shell"} {
		_, err := netCall(ui, "notification.activate", map[string]any{"app": "com.slack.Slack", "kind": kind, "action": "default"})
		if err == nil || !strings.Contains(err.Error(), "agent input") {
			t.Errorf("%s right after agent input: %v", kind, err)
		}
	}
	if got := notifCalls(fk); len(got) != 0 {
		t.Fatalf("a window moved right after agent input: %v", got)
	}
	if !strings.Contains(auditText(c), "notification.activate refused right after agent input") {
		t.Fatal("the refusal is not in the activity log")
	}
	// After InputQuiet the person's click works again.
	c.mu.Lock()
	c.lastInput = time.Now().Add(-InputQuiet - time.Second)
	c.mu.Unlock()
	if _, err := netCall(ui, "notification.activate", map[string]any{"app": "com.slack.Slack", "kind": "default"}); err != nil {
		t.Fatal(err)
	}
}

// notification.app answers the UI with the resolved application.
func TestNotificationAppOp(t *testing.T) {
	c, _ := notifCore(t)
	res, err := netCall(netSession(c, RoleUI), "notification.app", map[string]any{"desktop_entry": "com.slack.Slack", "app_name": ""})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	if string(b) != `{"app":"com.slack.Slack","name":"Slack","icon":"com.slack.Slack","by":"desktop-entry"}` {
		t.Fatalf("got %s", b)
	}
}
