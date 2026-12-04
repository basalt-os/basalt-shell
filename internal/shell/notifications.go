package shell

import (
	"context"
	"errors"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/dock"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Notifications of applications (org.freedesktop.Notifications) live in
// the shell UI (shell/Notifs.qml, Quickshell's notification server). The
// daemon helps it with two things the UI cannot do alone:
//
//   - notification.app: which installed application sent a notification,
//     for its name (in the session's language) and its icon. Senders
//     often say little: the desktop portal's GTK backend, which carries
//     every notification of a Flatpak app (and of any app that uses the
//     portal), sends an empty app name and only the "desktop-entry" hint
//     with the app's id.
//   - notification.activate: a click on a notification, or on one of its
//     buttons. It is one of the shell UI's own operations, refused right
//     after agent input (an agent in a control session can click a popup
//     as the person), and written to the activity log. A click on the
//     notification brings the app's window forward (switching to its
//     workspace and output, restoring it if minimized): the notification
//     server cannot hand the app an activation token (Quickshell does not
//     send ActivationToken), and sway gives the focus to a window that
//     asks for it only when the person's configuration says so (its
//     default marks the window urgent). The UI tells the app (ActionInvoked)
//     only after the daemon said yes.

// NotificationQuery is what the UI knows of a notification's sender.
type NotificationQuery struct {
	// DesktopEntry is the "desktop-entry" hint: the sender's desktop id,
	// or, through the portal, the app id of the calling app.
	DesktopEntry string `json:"desktop_entry"`
	// AppName and AppIcon are the Notify call's own fields.
	AppName string `json:"app_name"`
	AppIcon string `json:"app_icon"`
	// SenderPID is the "sender-pid" hint, when the sender gives it (KDE
	// apps do): its process's systemd unit names the app.
	SenderPID int `json:"sender_pid"`
}

// NotificationApp is the application a notification belongs to.
type NotificationApp struct {
	// App is the desktop id ("" when no installed application matched).
	App string `json:"app"`
	// Name is what the notification shows: the entry's name in the
	// session's language, else the sender's own app name, else a name
	// made from its desktop id; "" when nothing names it.
	Name string `json:"name"`
	// Icon is the entry's icon (a theme name or a path), else the
	// sender's app icon.
	Icon string `json:"icon"`
	// By says which hint resolved it: desktop-entry, sender-pid,
	// app-name, app-icon or "".
	By string `json:"by"`
}

// ResolveNotificationApp finds the installed application of a
// notification, most certain first:
//
//  1. the desktop-entry hint (the portal's app id for portal
//     notifications), by id and then as a window's app id would match
//     (dock.Index: "firefox" for org.mozilla.firefox, StartupWMClass);
//  2. the sender's systemd unit (app-flatpak-<id>-N.scope,
//     app-basalt-<id>-<random>.service, the XDG launchers' units), when
//     the sender gives its pid;
//  3. the app name ("Firefox", "Slack"), matched as a window's name,
//     then the entry's untranslated name;
//  4. the app icon, when it is a theme name.
func ResolveNotificationApp(list []apps.App, q NotificationQuery, cgroup func(int) string) NotificationApp {
	x := dock.NewIndex(list)
	found := func(id, by string) (NotificationApp, bool) {
		if id == "" {
			return NotificationApp{}, false
		}
		a, ok := x.App(id)
		if !ok {
			return NotificationApp{}, false
		}
		return NotificationApp{App: a.ID, Name: a.Name, Icon: a.Icon, By: by}, true
	}
	key := func(s string) string { return strings.TrimSuffix(strings.TrimSpace(s), ".desktop") }
	if de := key(q.DesktopEntry); de != "" {
		if r, ok := found(de, "desktop-entry"); ok {
			return r
		}
		if r, ok := found(x.Match(compositor.Window{AppID: de}, ""), "desktop-entry"); ok {
			return r
		}
	}
	if q.SenderPID > 0 && cgroup != nil {
		if unit := dock.UnitApp(cgroup(q.SenderPID)); unit != "" {
			if r, ok := found(x.Match(compositor.Window{}, unit), "sender-pid"); ok {
				return r
			}
		}
	}
	if n := key(q.AppName); n != "" {
		if r, ok := found(x.Match(compositor.Window{AppID: n}, ""), "app-name"); ok {
			return r
		}
		// The untranslated name ("Files" in a session where the entry
		// reads "Arquivos").
		for _, a := range list {
			if a.NameC != "" && strings.EqualFold(a.NameC, n) {
				return NotificationApp{App: a.ID, Name: a.Name, Icon: a.Icon, By: "app-name"}
			}
		}
	}
	if ic := strings.TrimSpace(q.AppIcon); ic != "" && !strings.Contains(ic, "/") && !strings.Contains(ic, ":") {
		if r, ok := found(x.Match(compositor.Window{AppID: ic}, ""), "app-icon"); ok {
			return r
		}
	}
	// Nothing installed matched: the sender's own words, never a generic
	// "App".
	r := NotificationApp{Name: strings.TrimSpace(q.AppName), Icon: strings.TrimSpace(q.AppIcon)}
	if r.Name == "" {
		r.Name = dock.PrettyID(key(q.DesktopEntry))
	}
	return r
}

// NotificationApp resolves a notification's application on this desktop.
func (c *Core) NotificationApp(q NotificationQuery) NotificationApp {
	return ResolveNotificationApp(c.Apps(), q, cgroupOf)
}

// NotificationClick is one click on a notification, from the shell UI.
type NotificationClick struct {
	// App is the desktop id notification.app found ("" for none).
	App string `json:"app"`
	// Name is the name the notification shows, for the activity log.
	Name string `json:"name"`
	// Kind: "default" (a click on the notification: its default action
	// and the app's window), "focus" (a click on a notification without a
	// default action: the app's window only), "action" (one of its
	// buttons) or "shell" (a button of the shell's own notifications:
	// open a Settings page, review a problem report).
	Kind string `json:"kind"`
	// Action is the action's id ("default" for the default action) and
	// Label its button's text.
	Action string `json:"action"`
	Label  string `json:"label"`
}

// ActivateNotification runs a click on a notification after the UI's
// own checks: refused right after agent input, written to the activity
// log (the app and the action, never the notification's text), and for a
// click on the notification itself the app's window is brought forward.
// The UI invokes the app's action only when this returns no error.
func (c *Core) ActivateNotification(ctx context.Context, n NotificationClick) (map[string]any, error) {
	switch n.Kind {
	case "default", "focus", "action", "shell":
	default:
		return nil, errors.New("kind must be default, focus, action or shell")
	}
	if len(n.App) > 255 || len(n.Name) > 200 || len(n.Action) > 255 || len(n.Label) > 200 {
		return nil, errors.New("notification fields too long")
	}
	if err := c.refuseAfterInput("notification.activate"); err != nil {
		return nil, err
	}
	name := n.Name
	if a, ok := dock.NewIndex(c.Apps()).App(n.App); ok && name == "" {
		name = a.Name
	}
	if name == "" {
		name = i18n.G("an application")
	}
	out := map[string]any{"allowed": true, "op": "none"}
	if (n.Kind == "default" || n.Kind == "focus") && n.App != "" {
		st, err := c.notificationBring(ctx, n.App)
		out["op"], out["window"] = st.Op, st.Window
		if err != nil {
			// The app is told anyway: it may raise its window itself.
			out["error"] = err.Error()
		}
	}
	data := map[string]any{"app": n.App, "kind": n.Kind}
	var summary string
	switch n.Kind {
	case "default", "focus":
		summary = i18n.G("Opened a notification of %s", name)
	case "action", "shell":
		data["action"] = n.Action
		summary = i18n.G("Chose %s on a notification of %s", n.Label, name)
	}
	_, _ = c.Audit.Append(actNotification, "apply", "ui", summary, data)
	return out, nil
}

// notificationBring focuses the app's window used last (dock.Bring): the
// compositor switches to its workspace and output; a minimized window
// comes back.
func (c *Core) notificationBring(ctx context.Context, app string) (dock.Step, error) {
	// An installed application's desktop id only (dock.Find also takes a
	// position: "3" would be the dock's third icon).
	if _, ok := dock.NewIndex(c.Apps()).App(app); !ok {
		return dock.Step{Op: "none"}, nil
	}
	it, _, err := c.dockItem(ctx, app)
	if err != nil {
		// Not on the dock: no window of this app is open.
		return dock.Step{Op: "none"}, nil
	}
	c.dock.mu.Lock()
	recent := make(map[string]int64, len(c.dock.recent))
	for k, v := range c.dock.recent {
		recent[k] = v
	}
	c.dock.mu.Unlock()
	st := dock.Bring(it, recent)
	var call Call
	switch st.Op {
	case "focus":
		call = Call{Action: "window.focus", Args: map[string]any{"window": st.Window}}
	case "restore":
		call = Call{Action: "window.set_state", Args: map[string]any{"window": st.Window, "state": "normal"}}
	default:
		return st, nil
	}
	_, err = c.Execute(ctx, "ui", []Call{call})
	return st, err
}

// notificationOp runs notification.app and notification.activate: the
// shell UI only (they carry the person's notifications).
func (ss *session) notificationOp(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	if err := ss.requireUI(); err != nil {
		_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), req.Op+" refused: not the shell UI", map[string]any{"pid": ss.pid, "op": req.Op})
		return nil, err
	}
	switch req.Op {
	case "notification.app":
		var q NotificationQuery
		if err := decode(req.Args, &q); err != nil {
			return nil, err
		}
		return c.NotificationApp(q), nil
	case "notification.activate":
		var n NotificationClick
		if err := decode(req.Args, &n); err != nil {
			return nil, err
		}
		return c.ActivateNotification(ctx, n)
	}
	return nil, errors.New("unknown notification operation")
}
