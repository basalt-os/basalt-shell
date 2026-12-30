pragma Singleton

import QtQuick
import Quickshell
import Quickshell.Services.Notifications
import "apps.js" as A
import "notifs.js" as N

// The freedesktop notification daemon (org.freedesktop.Notifications)
// lives in the shell, so every app's notifications use the theme. Agents'
// notification.show requests arrive from the daemon and are shown the
// same way.
Singleton {
    id: n
    // The models (the notification center's list and the popups) hold
    // plain data only: {key, appId, appName, appIcon, desktopEntry, image,
    // summary, body, urgency, time, agent, hasDefault, live,
    // actions: [{id, text, page, run, crash}]}. Never a QObject or a
    // function:
    // Qt keeps a JavaScript array given to a ListView or Repeater as
    // variants with plain QObject pointers, and a notification the app
    // closed (Quickshell deletes it and its actions) left a dangling
    // pointer that crashed the UI when the notification center created
    // its delegates (SIGSEGV in QV4::QObjectWrapper::wrap).
    //
    // actions are the buttons only (notifs.js buttons): the default action
    // runs on a click on the notification (hasDefault), and an action
    // without a label is never a button. appId is the installed
    // application the daemon found for the sender (notification.app);
    // live: the app has not closed the notification yet.
    property var list: []     // newest first
    property var popups: []
    // The live Notification objects by key, for invoking an action and
    // dismissing; an entry leaves when its notification closes.
    property var _live: ({})
    property int unread: 0
    property bool dnd: false
    property int _key: 1

    function _push(entry) {
        entry.key = n._key++;
        if (!entry.actions) entry.actions = [];
        if (entry.appId === undefined) entry.appId = "";
        if (entry.hasDefault === undefined) entry.hasDefault = false;
        if (entry.live === undefined) entry.live = false;
        entry.time = new Date();
        n.list = [entry].concat(n.list).slice(0, 100);
        if (!Ui.drawer) n.unread++;
        if (!n.dnd || entry.urgency === "critical") {
            n.popups = [entry].concat(n.popups).slice(0, 4);
        }
        return entry.key;
    }
    function _find(key) {
        for (const e of n.list) if (e.key === key) return e;
        for (const e of n.popups) if (e.key === key) return e;
        return null;
    }
    // _update replaces an entry with a changed copy (plain data: the views
    // see a new object).
    function _update(key, patch) {
        const up = e => e.key === key ? Object.assign({}, e, patch) : e;
        n.list = n.list.map(up);
        n.popups = n.popups.map(up);
    }
    // The app closed its notification (or it expired): the object and its
    // actions are gone, so the entry keeps its text without buttons and
    // without its default action (a click can still bring the app's
    // window forward).
    function _closed(key) {
        delete n._live[key];
        const strip = e => e.key === key && !e.agent ? Object.assign({}, e, { actions: [], live: false }) : e;
        n.list = n.list.map(strip);
        n.popups = n.popups.map(strip);
    }
    function _dismissLive(key) {
        const o = n._live[key];
        delete n._live[key];
        if (o) { try { o.dismiss(); } catch (err) {} }
    }
    // _invokeLive tells the app (ActionInvoked) through its live
    // notification; false when the app closed it.
    function _invokeLive(key, id) {
        const o = n._live[key];
        if (!o) return false;
        for (const a of o.actions) {
            if (a && String(a.identifier) === id) { a.invoke(); return true; }
        }
        return false;
    }
    // A click on the notification (or Return on it): its default action
    // and the app's window brought forward. The daemon decides first
    // (notification.activate): it refuses right after an agent's input
    // (an agent in a control session can click a popup as the person),
    // brings the window forward, and writes the click to the activity
    // log; the app is told only after that yes. Nothing happens when the
    // notification is not clickable (notifs.js canActivate) or the daemon
    // is not there.
    function activate(key) {
        const e = n._find(key);
        if (!e || !N.canActivate(e, Bus.dock.items)) return;
        const kind = N.clickKind(e);
        Bus.call("notification.activate", { app: e.appId, name: e.appName, kind: kind, action: kind === "default" ? N.DEFAULT_ACTION : "", label: "" }, (ok, res) => {
            if (!ok) { console.warn("basalt-shell: notification:", res); return; }
            if (kind === "default") n._invokeLive(key, N.DEFAULT_ACTION);
            n.remove(key);
            // The app's window has the focus now: the notification center
            // (it holds the keyboard) gives way to it.
            if (Ui.drawer) Ui.closeAll();
        });
    }
    // An action button: a settings page (the daemon's notifications), a
    // problem report, a program the shell's own notification runs (run:
    // its argv, such as the screenshot's "Open folder"), or the app's
    // action, looked up on the live notification by its id. The daemon
    // says yes first, as for a click on the notification.
    function invoke(key, action) {
        if (!action) return;
        const e = n._find(key);
        const own = !!(action.page || action.crash || (action.run && action.run.length > 0));
        Bus.call("notification.activate", { app: e ? e.appId : "", name: e ? e.appName : "", kind: own ? "shell" : "action",
                                            action: String(action.id || ""), label: String(action.text || "") }, (ok, res) => {
            if (!ok) { console.warn("basalt-shell: notification:", res); return; }
            if (action.page) Ui.open("settings", action.page);
            else if (action.crash) Ui.openCrash(action.crash);
            else if (action.run && action.run.length > 0) Quickshell.execDetached(action.run.map(String));
            else n._invokeLive(key, String(action.id));
            n.remove(key);
        });
    }
    function dismissPopup(key) { n.popups = n.popups.filter(p => p.key !== key); }
    function remove(key) {
        n._dismissLive(key);
        n.list = n.list.filter(p => p.key !== key);
        dismissPopup(key);
    }
    // withdraw removes the daemon's notifications with this tag, from the
    // popups and from the list.
    function withdraw(tag) {
        if (!tag) return;
        n.list = n.list.filter(e => e.tag !== tag);
        n.popups = n.popups.filter(e => e.tag !== tag);
    }
    function clear() {
        for (const k of Object.keys(n._live)) n._dismissLive(k);
        n.list = []; n.popups = []; n.unread = 0;
    }

    NotificationServer {
        id: server
        keepOnReload: true
        // What the server advertises (GetCapabilities) is what the shell
        // implements: plain text bodies, buttons (and the default action,
        // a click on the notification), images, persistence (the
        // notification center keeps them). No markup, links, action
        // icons or inline replies.
        bodySupported: true
        bodyMarkupSupported: false
        actionsSupported: true
        imageSupported: true
        persistenceSupported: true
        inlineReplySupported: false
        onNotification: notif => {
            notif.tracked = true;
            const urg = notif.urgency === NotificationUrgency.Critical ? "critical" : (notif.urgency === NotificationUrgency.Low ? "low" : "normal");
            const acts = [];
            for (const a of notif.actions) acts.push({ id: String(a.identifier), text: String(a.text || ""), page: "" });
            const appName = String(notif.appName || "");
            const appIcon = String(notif.appIcon || "");
            const entry = String(notif.desktopEntry || "");
            const hints = notif.hints || {};
            const pid = Math.floor(Number(hints["sender-pid"] || 0)) || 0;
            const key = n._push({ appId: "", appName: N.shownName(appName, A.prettyId(entry)), appIcon: appIcon || entry, desktopEntry: entry,
                                  image: String(notif.image || ""), summary: String(notif.summary), body: String(notif.body),
                                  urgency: urg, actions: N.buttons(acts), hasDefault: N.hasDefault(acts), live: true, agent: false });
            n._live[key] = notif;
            notif.closed.connect(() => n._closed(key));
            // The application behind it, with its name in the session's
            // language and its icon (notifications.go): the portal sends no
            // app name, only the app id.
            Bus.call("notification.app", { desktop_entry: entry, app_name: appName, app_icon: appIcon, sender_pid: pid > 0 ? pid : 0 }, (ok, r) => {
                if (!ok || !r) return;
                const patch = { appId: String(r.app || "") };
                if (r.name) patch.appName = String(r.name);
                if (r.icon) patch.appIcon = String(r.icon);
                n._update(key, patch);
            });
        }
    }

    Connections {
        target: Bus
        function onNotify(d) {
            // A notification of the daemon may name a settings page to open
            // (Additional drivers after a fallback).
            const acts = d.page ? [{ id: "open", text: Tr.t("Open"), page: String(d.page) }] : [];
            // A problem report: its sheet shows the text before anything
            // is sent (CrashSheet.qml).
            if (d.crash) acts.push({ id: "review", text: Tr.t("Review"), page: "", crash: String(d.crash) });
            // A tagged notification replaces the one with the same tag
            // (the check for updates says one thing at a time).
            if (d.tag) n.withdraw(String(d.tag));
            n._push({ appName: d.app || "Basalt assistant", appIcon: "", image: "", summary: d.summary, body: d.body || "",
                      urgency: d.urgency || "normal", actions: acts, agent: true, live: false, hasDefault: false, tag: String(d.tag || "") });
        }
        // The daemon withdraws a notification that no longer holds (the
        // check for updates worked again).
        function onEvent(name, data) {
            if (name === "notify-clear" && data && data.tag) n.withdraw(String(data.tag));
        }
    }
    Connections {
        target: Ui
        function onDrawerChanged() { if (Ui.drawer) n.unread = 0; }
    }
}
