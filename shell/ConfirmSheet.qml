import QtQuick
import Quickshell
import Quickshell.Wayland

// Confirmation sheet for requests from agents (MCP or IPC clients): the
// person sees who asks, every step and the token diff, and confirms or
// declines. The daemon refuses confirmations from anyone but this UI.
// Keyboard: the sheet takes it; focus starts on Decline with its ring
// showing, so a stray Return never approves anything (docs/design.md,
// Keyboard and focus). Tab and the arrows move between the buttons in
// visual order; the positive buttons take no input for 0.7 s after a
// request appears; Escape declines.
PanelWindow {
    id: win
    // The command bar and the voice card show the person's own requests.
    readonly property var queue: Bus.pending.filter(p => p.origin !== "commandbar" && p.origin !== "voice")
    readonly property var current: queue.length > 0 ? queue[0] : null
    property var shown: null
    visible: current !== null || sheet.opacity > 0
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-confirm"
    readonly property bool hasKeyboard: current !== null && !Ui.polkitActive && !Ui.chooserActive
    WlrLayershell.keyboardFocus: hasKeyboard ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None
    Binding { target: Ui; property: "confirmActive"; value: win.current !== null }

    // A new request: the content starts over (nothing armed or seen) before
    // it shows the request.
    onCurrentChanged: if (current !== null) { content.begin(current); shown = current; Ui.focusVisible = true; content.focusDecline(); }

    onHasKeyboardChanged: if (hasKeyboard) content.focusDecline()

    property int remaining: 0
    Timer {
        interval: 1000; repeat: true; running: win.current !== null
        onTriggered: win.remaining = win.current ? Math.max(0, Math.round((new Date(win.current.expires) - new Date()) / 1000)) : 0
    }

    function decide(approve) {
        if (!current) return;
        Bus.decide(current.id, approve, () => {});
    }

    Rectangle {
        anchors.fill: parent
        color: Theme.scrim
        opacity: win.current !== null ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        MouseArea { anchors.fill: parent }
    }

    Surface {
        id: sheet
        radius: Theme.radiusXl
        width: Math.min(640, parent.width - Theme.s6 * 2)
        height: Math.min(content.implicitHeight + Theme.s6 * 2, parent.height * 0.85)
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.verticalCenter: parent.verticalCenter
        anchors.verticalCenterOffset: win.current !== null ? 0 : Theme.s6
        opacity: win.current !== null ? 1 : 0
        scale: win.current !== null ? 1 : 0.97
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on scale { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on anchors.verticalCenterOffset { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Accessible.role: Accessible.Dialog
        Accessible.name: content.title
        // Escape declines, wherever the focus is on the sheet.
        Keys.onEscapePressed: content.decide(false)

        ConfirmContent {
            id: content
            anchors.fill: parent
            anchors.margins: Theme.s6
            shown: win.shown
            active: win.current !== null
            queueLength: win.queue.length
            remaining: win.remaining
            maxHeight: win.height
            onDecided: approve => win.decide(approve)
            onRememberRequested: if (win.current) Bus.decideRemember(win.current.id, () => {})
        }

    }
}
