import QtQuick
import Quickshell
import Quickshell.Wayland
import "plansheet.js" as PS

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

    onCurrentChanged: if (current !== null) { shown = current; armed = false; stepsFlick.contentY = 0; seenAll = false; Qt.callLater(updateSeen); armTimer.restart(); Ui.focusVisible = true; declineBtn.forceActiveFocus(Qt.TabFocusReason); }

    // The positive buttons take no input for a moment after a request
    // appears, so a click or a key meant for something else does not
    // approve it. Declining is always safe and needs no delay.
    property bool armed: false
    Timer { id: armTimer; interval: 700; onTriggered: { win.armed = true; win.updateSeen(); } }
    // Every step was shown (the list fits, or it was scrolled to its end
    // once): Confirm takes no input before, so a step below the fold is
    // never approved unseen.
    property bool seenAll: false
    readonly property bool canConfirm: armed && seenAll
    function updateSeen() { win.seenAll = PS.seenAll(win.seenAll, stepsFlick.contentY, stepsFlick.height, stepsFlick.contentHeight); }
    readonly property var actionNames: shown ? (shown.calls || []).map(c => c.action) : []
    readonly property bool asksControl: actionNames.indexOf("agent.control") >= 0
    readonly property bool asksScreen: actionNames.indexOf("screen.capture") >= 0
    readonly property string controlReason: {
        const pv = shown && shown.previews ? shown.previews.find(p => p.kind === "control") : null;
        return pv && pv.reason ? "" + pv.reason : "";
    }
    readonly property bool fromApp: shown !== null && shown.from_kind === "app"
    // Several steps confirmed at once (a plan): approved with its hash.
    readonly property bool isPlan: shown !== null && !!shown.plan
    // Settings (its own program) cannot confirm: what it asks the system
    // assistant or the approval gate is confirmed here (Bus._settingsRequest).
    readonly property bool fromSettings: shown !== null && shown.origin === "settings"
    onHasKeyboardChanged: if (hasKeyboard) declineBtn.forceActiveFocus(Qt.TabFocusReason)

    property int remaining: 0
    Timer {
        interval: 1000; repeat: true; running: win.current !== null
        onTriggered: win.remaining = win.current ? Math.max(0, Math.round((new Date(win.current.expires) - new Date()) / 1000)) : 0
    }

    // Where the approval gate decides, the decision goes to it from here
    // (Bus routes it); the gate may offer "Approve and remember".
    readonly property bool viaGate: shown !== null && shown.gate_mode === "enforce" && !!shown.gate
    // Never for a plan: a remembered rule must not approve the next one.
    readonly property string remember: viaGate && !isPlan && shown.gate.remember ? shown.gate.remember : ""
    function decide(approve) {
        if (!current || (approve && !canConfirm)) return;
        Bus.decide(current.id, approve, () => {});
    }
    function decideRemember() {
        if (!current || !canConfirm) return;
        Bus.decideRemember(current.id, () => {});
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
        height: Math.min(col.implicitHeight + Theme.s6 * 2, parent.height * 0.85)
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.verticalCenter: parent.verticalCenter
        anchors.verticalCenterOffset: win.current !== null ? 0 : Theme.s6
        opacity: win.current !== null ? 1 : 0
        scale: win.current !== null ? 1 : 0.97
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on scale { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on anchors.verticalCenterOffset { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Accessible.role: Accessible.Dialog
        Accessible.name: sheetTitle.text
        // Escape declines, wherever the focus is on the sheet.
        Keys.onEscapePressed: win.decide(false)

        Column {
            id: col
            anchors.fill: parent
            anchors.margins: Theme.s6
            spacing: Theme.s4

            Row {
                id: headRow
                spacing: Theme.s3
                Rectangle {
                    width: Theme.fontTitle * 2.4; height: width; radius: Theme.radiusMd
                    color: Theme.accentSoft
                    Icon { anchors.centerIn: parent; name: "spark"; color: Theme.accent; size: parent.width * 0.55 }
                }
                Column {
                    anchors.verticalCenter: parent.verticalCenter
                    Txt {
                        id: sheetTitle
                        text: win.fromSettings ? Tr.t("Confirm the change you asked for in Settings")
                            : win.asksControl ? Tr.t("An assistant wants to control your desktop")
                            : win.isPlan ? Tr.t("An assistant asks for several changes")
                            : (win.asksScreen ? Tr.t("An assistant wants to see your screen")
                               : (win.fromApp ? Tr.t("An app wants to change your desktop") : Tr.t("An assistant wants to change your desktop")))
                        role: "title"
                    }
                    Txt {
                        // Plain words only; the technical facts (program,
                        // SELinux domain, connection) are in the activity log.
                        text: win.shown ? (Tr.t("Asked by %1").arg(win.shown.from || Tr.t("an AI agent")) +
                              (win.queue.length > 1 ? "  " + Tr.n("(%1 more waiting)", "(%1 more waiting)", win.queue.length - 1) : "")) : ""
                        color: Theme.textMuted; role: "small"
                    }
                }
            }

            // A plan may hold many steps: they scroll (a scroll bar, the
            // wheel, and Up, Down, Page Up, Page Down, Home, End when the
            // list has the focus), the buttons stay, and a line says how
            // many steps are below.
            Item {
                width: parent.width
                height: stepsFlick.height
                Flickable {
                    id: stepsFlick
                    width: parent.width - (scrollBar.visible ? scrollBar.width + Theme.s2 : 0)
                    // What the sheet's other parts leave of its height (the
                    // sheet is at most 85% of the screen): the buttons always
                    // stay on the sheet.
                    // The "more steps below" line is always reserved (its own
                    // visibility follows this height).
                    readonly property real room: win.height * 0.85 - Theme.s6 * 2 - belowTxt.implicitHeight - col.spacing
                        - [headRow, planTxt, reasonBox, warnBox, footTxt, buttonRow]
                            .reduce((h, it) => h + (it.visible ? it.height + col.spacing : 0), 0)
                    height: Math.max(Math.min(pview.implicitHeight, 3 * row), Math.min(pview.implicitHeight, room))
                    contentHeight: pview.implicitHeight
                    clip: true
                    boundsBehavior: Flickable.StopAtBounds
                    activeFocusOnTab: contentHeight > height + 1
                    Accessible.role: Accessible.List
                    Accessible.name: Tr.t("The steps")
                    onContentYChanged: win.updateSeen()
                    onHeightChanged: win.updateSeen()
                    onContentHeightChanged: win.updateSeen()
                    readonly property real row: win.shown && win.shown.steps && win.shown.steps.length > 0 ? contentHeight / win.shown.steps.length : 30
                    function key(k) { contentY = PS.scrollBy(k, contentY, height, contentHeight, row); }
                    Keys.onUpPressed: key("up")
                    Keys.onDownPressed: key("down")
                    Keys.onPressed: e => {
                        const k = { [Qt.Key_PageUp]: "pageup", [Qt.Key_PageDown]: "pagedown", [Qt.Key_Home]: "home", [Qt.Key_End]: "end" }[e.key];
                        if (k) { key(k); e.accepted = true; }
                    }
                    FocusRing { parent: stepsFlick; target: stepsFlick; inside: true }
                    onActiveFocusChanged: Ui.noteFocused("confirm-steps", activeFocus, stepsFlick)
                    ProposalView { id: pview; width: stepsFlick.width; proposal: win.shown; numbered: win.isPlan }
                }
                // The scroll bar: where the view is and how much is left.
                Rectangle {
                    id: scrollBar
                    visible: stepsFlick.contentHeight > stepsFlick.height + 1
                    anchors.right: parent.right
                    width: 6; height: stepsFlick.height; radius: 3
                    color: Theme.alpha(Theme.textMuted, 0.2)
                    Rectangle {
                        width: parent.width; radius: 3
                        color: Theme.textMuted
                        height: Math.max(24, parent.height * stepsFlick.height / Math.max(1, stepsFlick.contentHeight))
                        y: (parent.height - height) * stepsFlick.contentY / Math.max(1, stepsFlick.contentHeight - stepsFlick.height)
                    }
                    MouseArea {
                        anchors.fill: parent
                        onPressed: m => stepsFlick.contentY = Math.max(0, Math.min(stepsFlick.contentHeight - stepsFlick.height,
                                         m.y / height * stepsFlick.contentHeight - stepsFlick.height / 2))
                    }
                }
            }
            Txt {
                id: belowTxt
                readonly property int below: PS.hiddenBelow(stepsFlick.contentY, stepsFlick.height, stepsFlick.contentHeight, win.shown && win.shown.steps ? win.shown.steps.length : 0)
                visible: below > 0
                width: parent.width
                role: "small"
                color: Theme.warning
                text: Tr.n("%1 more step below: scroll to see it before you confirm", "%1 more steps below: scroll to see them before you confirm", below)
            }

            Txt {
                id: planTxt
                visible: win.isPlan
                width: parent.width
                wrapMode: Text.Wrap
                elide: Text.ElideNone
                role: "small"
                text: win.shown ? Tr.n("%1 step, run in this order once you confirm. It stops at the first step that fails.",
                                       "%1 steps, run in this order once you confirm. It stops at the first step that fails.",
                                       (win.shown.steps || []).length) : ""
            }

            // The agent's reason, quoted and apart from the shell's own
            // text: its words, not something the shell checked.
            Rectangle {
                id: reasonBox
                visible: win.asksControl && win.controlReason !== ""
                width: parent.width
                height: reasonCol.implicitHeight + Theme.s3 * 2
                radius: Theme.radiusMd
                color: Theme.bg
                border.width: 1
                border.color: Theme.border
                Rectangle { width: 3; radius: 1; color: Theme.textMuted; anchors { left: parent.left; top: parent.top; bottom: parent.bottom; margins: Theme.s2 } }
                Column {
                    id: reasonCol
                    anchors { left: parent.left; right: parent.right; top: parent.top; margins: Theme.s3; leftMargin: Theme.s6 }
                    spacing: Theme.s1
                    Txt { text: Tr.t("Its reason, in its own words (not checked by Basalt):"); role: "small"; color: Theme.textMuted; width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone }
                    Txt { text: "“" + win.controlReason + "”"; textFormat: Text.PlainText; font.italic: true; width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone }
                }
            }

            Rectangle {
                id: warnBox
                visible: win.asksControl || win.asksScreen
                width: parent.width
                height: warnTxt.implicitHeight + Theme.s3 * 2
                radius: Theme.radiusMd
                color: Qt.rgba(Theme.warning.r, Theme.warning.g, Theme.warning.b, 0.16)
                border.width: 1
                border.color: Theme.warning
                Txt {
                    id: warnTxt
                    anchors.fill: parent
                    anchors.margins: Theme.s3
                    wrapMode: Text.Wrap
                    elide: Text.ElideNone
                    text: win.asksControl
                        ? Tr.t("Until the time runs out it acts as you: it sees everything on your screens and can do anything you can do in the apps it types and clicks in, with your files, accounts and permissions. Terminals and system tools are refused to it. A frame shows while it is in control; stop it any time with the Stop button or Super+Shift+Escape. It cannot answer this kind of request for itself.")
                        : Tr.t("It will receive an image of what is on the screen now, including any private content shown there.")
                }
            }

            Txt {
                id: footTxt
                width: parent.width
                wrapMode: Text.Wrap
                role: "small"
                color: Theme.textMuted
                text: (win.viaGate ? Tr.t("Nothing runs unless you confirm. Your decision goes to the approvals queue and is recorded.")
                                   : Tr.t("Nothing runs unless you confirm. Your decision is recorded in the activity log.")) +
                      (win.remaining > 0 ? "  " + Tr.t("Expires in %1.").arg(Math.floor(win.remaining / 60) + ":" + ("0" + win.remaining % 60).slice(-2)) : "")
            }

            Row {
                id: buttonRow
                spacing: Theme.s2
                anchors.right: parent.right
                Btn { id: declineBtn; text: Tr.t("Decline"); variant: "outline"; e2e: "confirm-decline"; KeyNavigation.right: rememberBtn.visible ? rememberBtn : confirmBtn; onClicked: win.decide(false) }
                Btn { id: rememberBtn; visible: win.remember !== ""; text: Tr.t("Approve and remember (%1)").arg(win.remember); variant: "outline"; e2e: "confirm-remember"; opacity: win.canConfirm ? 1 : 0.5; KeyNavigation.left: declineBtn; KeyNavigation.right: confirmBtn; onClicked: win.decideRemember() }
                Btn { id: confirmBtn; text: win.asksControl ? Tr.t("Allow control") : (win.asksScreen ? Tr.t("Show screenshot") : Tr.t("Confirm")); icon: "check"; variant: "primary"; e2e: "confirm-allow"; opacity: win.canConfirm ? 1 : 0.5; KeyNavigation.left: rememberBtn.visible ? rememberBtn : declineBtn; onClicked: win.decide(true) }
            }
        }
    }
}
