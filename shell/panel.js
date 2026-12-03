// Pure functions of the panel's displays (Bar.qml, Ui.qml): which screens
// show the panel and where the surfaces that hang from it open. No QML or
// Quickshell types here, so the same file runs in the shell and in the
// unit tests (shell/tests, Node).

// showOn: the screens (connector names) that get a panel. outputs is
// where the daemon says the panel goes (panel.state: the chosen display,
// or every display while the chosen one is not connected). A screen the
// daemon does not know yet, a daemon that says nothing (an older one, or
// none connected) or a list that matches no screen gives every screen:
// the panel is never lost.
function showOn(screens, outputs) {
    const list = Array.from(screens || []);
    const want = Array.from(outputs || []);
    if (want.length === 0) return list;
    const keep = list.filter(n => want.indexOf(n) >= 0);
    return keep.length > 0 ? keep : list;
}

// focusedScreen: the screen with the focused workspace, else the first.
function focusedScreen(screens, workspaces) {
    const list = Array.from(screens || []);
    const ws = Array.from(workspaces || []).find(w => w.focused);
    if (ws && ws.output && list.indexOf(ws.output) >= 0) return ws.output;
    return list.length > 0 ? list[0] : "";
}

// panelScreen: where a surface that hangs from the panel opens (quick
// settings, the notifications, the power menu, notification popups): the
// focused screen when it has a panel, else the first screen that has one.
function panelScreen(screens, shown, focused) {
    const on = Array.from(shown || []);
    if (focused && on.indexOf(focused) >= 0) return focused;
    if (on.length > 0) return on[0];
    return focused || (Array.from(screens || [])[0] || "");
}
