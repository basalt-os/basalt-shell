// Pure functions of the notifications (shell/Notifs.qml and
// NotificationCard.qml): which of a notification's actions are buttons,
// whether it has a default action, the name it shows before the daemon
// resolved its application, and whether a click on it does anything. No
// QML or Quickshell types here, so the same file runs in the shell
// (imported as a JavaScript resource) and in the unit tests (shell/tests,
// Node).

// The action the notification specification reserves for a click on the
// notification itself; never a button.
var DEFAULT_ACTION = "default";

// isDefault: the default action ("default", as the specification and
// libnotify name it).
function isDefault(action) {
    return !!action && String(action.id) === DEFAULT_ACTION;
}

// hasDefault: the notification has a default action.
function hasDefault(actions) {
    return (actions || []).some(isDefault);
}

// buttons are the actions shown as buttons: not the default action (a
// click on the notification runs it; the desktop portal's GTK backend
// sends it with an empty label), not an action without a label (a button
// with no text), and not "inline-reply" (the server does not advertise
// inline replies, so a sender that still sends it gets no text field).
function buttons(actions) {
    const out = [];
    for (const a of (actions || [])) {
        if (!a) continue;
        const id = String(a.id === undefined || a.id === null ? "" : a.id);
        const text = String(a.text === undefined || a.text === null ? "" : a.text).trim();
        if (id === DEFAULT_ACTION || id === "inline-reply" || text === "") continue;
        out.push(Object.assign({}, a, { id: id, text: text }));
    }
    return out;
}

// shownName is the name shown until the daemon names the application:
// the sender's app name, else one made from its desktop id (pretty);
// never a generic word like "App".
function shownName(appName, pretty) {
    const n = String(appName || "").trim();
    return n !== "" ? n : String(pretty || "");
}

// running: an application with that desktop id has a window (the dock's
// items, from the daemon).
function running(appId, items) {
    if (!appId) return false;
    return (items || []).some(it => it && it.id === appId && it.running === true);
}

// canActivate: a click on the notification does something: it still has
// its default action (the app has not closed it), or the shell knows its
// application and that application has a window to bring forward.
// Otherwise the notification must not look clickable.
function canActivate(entry, items) {
    if (!entry || entry.agent) return false;
    if (entry.hasDefault && entry.live) return true;
    return running(entry.appId, items);
}

// clickKind: what a click asks of the daemon: "default" when the app is
// told too (its default action), "focus" when only its window comes
// forward.
function clickKind(entry) {
    return entry && entry.hasDefault && entry.live ? "default" : "focus";
}
