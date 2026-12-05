import QtQuick
import Quickshell

// Notifications (NotificationCard.qml, Notifs.qml), offscreen, with the
// entries and the dock's items set by hand: the portal's default action
// is no button, an action without a label is no button, a notification
// looks clickable only when a click does something, the chevron unfolds a
// long body, the close button dismisses, and with no daemon to say yes a
// click opens nothing. Keys (Return opens, Delete dismisses) are checked
// in lab/notifications, in a real session. Run by scripts/qml-test.sh.
ShellRoot {
    id: root
    property int fails: 0

    function check(ok, what) {
        console.warn((ok ? "PASS " : "FAIL ") + what);
        if (!ok) fails++;
    }
    function all(item, out) {
        out = out || [];
        for (let i = 0; i < item.children.length; i++) {
            out.push(item.children[i]);
            all(item.children[i], out);
        }
        return out;
    }
    function shown(item) {
        for (let p = item; p; p = p.parent) if (!p.visible) return false;
        return true;
    }
    function body(card) { return all(card).find(x => x.text === root.longBody && x.lineCount !== undefined); }
    function buttons(card, e2e) { return all(card).filter(x => x.e2e === e2e && x.clicked !== undefined && shown(x)); }

    readonly property string longBody: "A long message. ".repeat(60)

    // Slack through the desktop portal: no app name, the app id as
    // desktop-entry, the default action with an empty label, an avatar.
    readonly property var portal: ({ key: 9001, appId: "com.slack.Slack", appName: "Slack", appIcon: "com.slack.Slack", desktopEntry: "com.slack.Slack",
        image: "", summary: "Ana", body: root.longBody, urgency: "normal", time: new Date(), agent: false,
        hasDefault: true, live: true, actions: [] })
    // An app without a default action, with one real button.
    readonly property var plain: ({ key: 9002, appId: "org.example.Builds", appName: "Builds", appIcon: "", desktopEntry: "",
        image: "", summary: "Build finished", body: "short", urgency: "normal", time: new Date(), agent: false,
        hasDefault: false, live: true, actions: [{ id: "app.logs", text: "Show log" }] })
    // The daemon's own notification: a button that opens a page.
    readonly property var own: ({ key: 9003, appId: "", appName: "Basalt assistant", appIcon: "", image: "", summary: "Drivers", body: "",
        urgency: "normal", time: new Date(), agent: true, hasDefault: false, live: false, actions: [{ id: "open", text: "Open", page: "drivers" }] })

    // A window (offscreen): text is laid out again only in one.
    FloatingWindow {
        visible: true
        implicitWidth: 420; implicitHeight: 1400
        Column {
            width: 400
            spacing: 8
            NotificationCard { id: cPortal; width: 400; entry: root.portal; popup: true }
            NotificationCard { id: cPlain; width: 400; entry: root.plain }
            NotificationCard { id: cOwn; width: 400; entry: root.own }
        }
    }

    readonly property var script: [
        [300, () => {
            check(buttons(cPortal, "notification-action").length === 0, "the portal's default action (empty label) is no button");
            check(cPortal.clickable, "a live notification with a default action is clickable");
            check(cPortal.cursorShape === Qt.PointingHandCursor, "and shows the hand cursor");
            check(buttons(cPlain, "notification-action").length === 1 && buttons(cPlain, "notification-action")[0].text === "Show log", "a real action is a button with its label");
            Bus.dock = Object.assign({}, Bus.dock, { items: [] });
        }],
        [100, () => {
            check(!cPlain.clickable && cPlain.cursorShape === Qt.ArrowCursor, "no default action, its app has no window: not clickable");
            check(!cOwn.clickable && buttons(cOwn, "notification-action").length === 1, "the shell's own notification: its button only");
            Bus.dock = Object.assign({}, Bus.dock, { items: [{ id: "org.example.Builds", running: true, windows: [{ id: "4" }] }] });
        }],
        [100, () => {
            check(cPlain.clickable, "its app has a window: clickable (the window comes forward)");
            const ex = buttons(cPortal, "notification-expand");
            check(ex.length === 1, "a long body has the chevron");
            check(buttons(cPlain, "notification-expand").length === 0, "a short one has none");
            root.h0 = body(cPortal).lineCount;
            check(root.h0 === 3 && body(cPortal).truncated, "a popup shows 3 lines of a long body");
            ex[0].clicked();
        }],
        [200, () => {
            check(cPortal.expanded && body(cPortal).lineCount > root.h0 && !body(cPortal).truncated, "the chevron unfolds the body (" + root.h0 + " to " + body(cPortal).lineCount + " lines)");
            buttons(cPortal, "notification-expand")[0].clicked();
        }],
        [200, () => {
            check(!cPortal.expanded && body(cPortal).lineCount === root.h0, "and folds it again");
            // A click with no daemon to say yes: nothing opens, the entry stays.
            const k = Notifs._push({ appId: "com.slack.Slack", appName: "Slack", appIcon: "", image: "", summary: "s", body: "b",
                                     urgency: "normal", actions: [], agent: false, hasDefault: true, live: true });
            root.k = k;
            Notifs.activate(k);
            Notifs.invoke(k, { id: "app.x", text: "X" });
        }],
        [200, () => {
            check(Notifs.list.some(e => e.key === root.k), "no daemon: a click opens nothing and the notification stays");
            Notifs._closed(root.k);
        }],
        [100, () => {
            const e = Notifs.list.find(x => x.key === root.k);
            check(e && e.live === false && e.actions.length === 0, "the app closed it: no default action, no buttons");
            probe.entry = e;
            check(!probe.clickable, "and with its app not running, not clickable");
            // Dismiss (the close button, Delete) on a card of the
            // notification center removes it.
            root.dk = Notifs._push({ appId: "", appName: "Del", appIcon: "", image: "", summary: "delete me", body: "", urgency: "normal", actions: [], agent: false });
        }],
        [200, () => {
            probe.entry = Notifs.list.find(x => x.key === root.dk);
            buttons(probe, "notification-dismiss")[0].clicked();
        }],
        [100, () => {
            check(!Notifs.list.some(e => e.key === root.dk), "the close button removes it from the notification center");
        }],
    ]
    property int h0: 0
    property int k: 0
    property int dk: 0
    Item {
        width: 420; height: 300
        NotificationCard { id: probe; width: 400; entry: null }
    }

    property int step: 0
    Timer {
        interval: 50
        running: true
        onTriggered: {
            if (root.step >= root.script.length) {
                console.warn(root.fails === 0 ? "DONE ok" : "DONE failed");
                Qt.quit();
                return;
            }
            const s = root.script[root.step];
            root.step++;
            interval = Math.max(1, s[0]);
            s[1]();
            start();
        }
    }
}
