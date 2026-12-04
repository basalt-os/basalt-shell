pragma Singleton

import QtQuick
import Quickshell
import Quickshell.Services.Notifications

// The freedesktop notification daemon (org.freedesktop.Notifications)
// lives in the shell, so every app's notifications use the theme. Agents'
// notification.show requests arrive from the daemon and are shown the
// same way.
Singleton {
    id: n
    // The models (the notification center's list and the popups) hold
    // plain data only: {key, appName, appIcon, image, summary, body,
    // urgency, time, agent, actions: [{id, text, page, run, crash}]}. Never a
    // QObject or a function:
    // Qt keeps a JavaScript array given to a ListView or Repeater as
    // variants with plain QObject pointers, and a notification the app
    // closed (Quickshell deletes it and its actions) left a dangling
    // pointer that crashed the UI when the notification center created
    // its delegates (SIGSEGV in QV4::QObjectWrapper::wrap).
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
        entry.time = new Date();
        n.list = [entry].concat(n.list).slice(0, 100);
        if (!Ui.drawer) n.unread++;
        if (!n.dnd || entry.urgency === "critical") {
            n.popups = [entry].concat(n.popups).slice(0, 4);
        }
        return entry.key;
    }
    // The app closed its notification (or it expired): the object and its
    // actions are gone, so the entry keeps its text without buttons.
    function _closed(key) {
        delete n._live[key];
        const strip = e => e.key === key && e.actions.length > 0 && !e.agent ? Object.assign({}, e, { actions: [] }) : e;
        n.list = n.list.map(strip);
        n.popups = n.popups.map(strip);
    }
    function _dismissLive(key) {
        const o = n._live[key];
        delete n._live[key];
        if (o) { try { o.dismiss(); } catch (err) {} }
    }
    // An action button: a settings page (the daemon's notifications), a
    // program the shell's own notification runs (run: its argv, such as
    // the screenshot's "Open folder"), or the app's action, looked up on
    // the live notification by its id.
    function invoke(key, action) {
        if (!action) return;
        if (action.page) { Ui.open("settings", action.page); return; }
        if (action.crash) { Ui.openCrash(action.crash); return; }
        if (action.run && action.run.length > 0) { Quickshell.execDetached(action.run.map(String)); return; }
        const o = n._live[key];
        if (!o) return;
        for (const a of o.actions) {
            if (a && a.identifier === action.id) { a.invoke(); return; }
        }
    }
    function dismissPopup(key) { n.popups = n.popups.filter(p => p.key !== key); }
    function remove(key) {
        n._dismissLive(key);
        n.list = n.list.filter(p => p.key !== key);
        dismissPopup(key);
    }
    function clear() {
        for (const k of Object.keys(n._live)) n._dismissLive(k);
        n.list = []; n.popups = []; n.unread = 0;
    }

    NotificationServer {
        id: server
        keepOnReload: true
        bodySupported: true
        bodyMarkupSupported: false
        actionsSupported: true
        imageSupported: true
        persistenceSupported: true
        onNotification: notif => {
            notif.tracked = true;
            const urg = notif.urgency === NotificationUrgency.Critical ? "critical" : (notif.urgency === NotificationUrgency.Low ? "low" : "normal");
            const acts = [];
            for (const a of notif.actions) acts.push({ id: String(a.identifier), text: String(a.text), page: "" });
            const key = n._push({ appName: String(notif.appName || "App"), appIcon: String(notif.appIcon || notif.desktopEntry || ""),
                                  image: String(notif.image || ""), summary: String(notif.summary), body: String(notif.body),
                                  urgency: urg, actions: acts, agent: false });
            n._live[key] = notif;
            notif.closed.connect(() => n._closed(key));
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
            n._push({ appName: d.app || "Basalt assistant", appIcon: "", image: "", summary: d.summary, body: d.body || "",
                      urgency: d.urgency || "normal", actions: acts, agent: true });
        }
    }
    Connections {
        target: Ui
        function onDrawerChanged() { if (Ui.drawer) n.unread = 0; }
    }
}
