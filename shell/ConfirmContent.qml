import QtQuick
import "plansheet.js" as PS

// What the confirmation sheet shows (ConfirmSheet.qml hosts it on its
// layer surface): who asks, the steps, the token diff, the warnings and the
// buttons. It decides nothing itself: Decline and Confirm emit decided(),
// "Approve and remember" rememberRequested(). Kept apart from the layer
// surface so it can be tested offscreen (shell/tests/qml).
//
// Confirm takes no input until the request has been shown for 0.7 s
// (armed) and every step was shown (seenAll). "Shown" is decided only
// after the list of THIS request was laid out (its Column finished
// positioning for the current epoch, then a short settle), from the real
// sizes and scroll position, and is reset for each new request (begin).
Item {
    id: content
    // The request shown; begin() is called before it changes.
    property var shown: null
    property bool active: shown !== null
    property int queueLength: 0
    property int remaining: 0
    // The screen's height (the sheet is at most 85% of it).
    property real maxHeight: 800
    implicitHeight: col.implicitHeight
    signal decided(bool approve)
    signal rememberRequested()

    // The request's key (its id and, for a plan, its hash): a new key is a
    // new request (an update of the same one keeps what was seen).
    property string key: ""
    property int epoch: 0
    property int measured: -1
    property bool armed: false
    property bool seenAll: false
    readonly property bool canConfirm: armed && seenAll
    // A new request: nothing is armed or seen until its list was laid out
    // and shown to its end.
    function begin(p) {
        const k = p ? p.id + "/" + (p.plan_hash || "") : "";
        if (k === key) return;
        key = k;
        epoch++;
        measured = -1;
        seenAll = false;
        armed = false;
        settle.stop();
        stepsFlick.contentY = 0;
        armTimer.restart();
    }
    Timer { id: armTimer; interval: 700; onTriggered: content.armed = true }
    // The list of this request was positioned: measure once it settled
    // (rows that wrap change their height after their own layout).
    Connections {
        target: pview
        function onPositioningComplete() {
            if (content.shown && pview.stepCount === (content.shown.steps || []).length) {
                content.measured = content.epoch;
                settle.restart();
            }
        }
    }
    Timer { id: settle; interval: 150; onTriggered: content.updateSeen() }
    function updateSeen() {
        if (measured !== epoch || settle.running) return;
        seenAll = PS.seenAll(seenAll, stepsFlick.contentY, stepsFlick.height, stepsFlick.contentHeight);
    }
    function decide(approve) {
        if (!active || (approve && !canConfirm)) return;
        decided(approve);
    }
    function decideRemember() {
        if (!active || !canConfirm) return;
        rememberRequested();
    }
    function focusDecline() { declineBtn.forceActiveFocus(Qt.TabFocusReason); }
    // For the tests and the lab: the list and the buttons.
    readonly property alias list: stepsFlick
    readonly property alias confirmButton: confirmBtn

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
    // Where the approval gate decides, the decision goes to it (Bus routes
    // it); the gate may offer "Approve and remember", never for a plan.
    readonly property bool viaGate: shown !== null && shown.gate_mode === "enforce" && !!shown.gate
    readonly property string remember: viaGate && !isPlan && shown.gate.remember ? shown.gate.remember : ""
    readonly property alias title: sheetTitle.text

    Column {
        id: col
        anchors.fill: parent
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
                    text: content.fromSettings ? Tr.t("Confirm the change you asked for in Settings")
                        : content.asksControl ? Tr.t("An assistant wants to control your desktop")
                        : content.isPlan ? Tr.t("An assistant asks for several changes")
                        : (content.asksScreen ? Tr.t("An assistant wants to see your screen")
                           : (content.fromApp ? Tr.t("An app wants to change your desktop") : Tr.t("An assistant wants to change your desktop")))
                    role: "title"
                }
                Txt {
                    // Plain words only; the technical facts (program,
                    // SELinux domain, connection) are in the activity log.
                    text: content.shown ? (Tr.t("Asked by %1").arg(content.shown.from || Tr.t("an AI agent")) +
                          (content.queueLength > 1 ? "  " + Tr.n("(%1 more waiting)", "(%1 more waiting)", content.queueLength - 1) : "")) : ""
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
                readonly property real room: content.maxHeight * 0.85 - Theme.s6 * 2 - belowTxt.implicitHeight - col.spacing
                    - [headRow, planTxt, reasonBox, warnBox, footTxt, buttonRow]
                        .reduce((h, it) => h + (it.visible ? it.height + col.spacing : 0), 0)
                height: Math.max(Math.min(pview.implicitHeight, 3 * row), Math.min(pview.implicitHeight, room))
                contentHeight: pview.implicitHeight
                clip: true
                boundsBehavior: Flickable.StopAtBounds
                activeFocusOnTab: contentHeight > height + 1 || activeFocus
                Accessible.role: Accessible.List
                Accessible.name: Tr.t("The steps")
                onContentYChanged: content.updateSeen()
                onHeightChanged: content.updateSeen()
                readonly property real row: content.shown && content.shown.steps && content.shown.steps.length > 0 ? contentHeight / content.shown.steps.length : 30
                function key(k) { contentY = PS.scrollBy(k, contentY, height, contentHeight, row); }
                Keys.onUpPressed: key("up")
                Keys.onDownPressed: key("down")
                Keys.onPressed: e => {
                    const k = { [Qt.Key_PageUp]: "pageup", [Qt.Key_PageDown]: "pagedown", [Qt.Key_Home]: "home", [Qt.Key_End]: "end" }[e.key];
                    if (k) { key(k); e.accepted = true; }
                }
                FocusRing { parent: stepsFlick; target: stepsFlick; inside: true }
                onActiveFocusChanged: Ui.noteFocused("confirm-steps", activeFocus, stepsFlick)
                ProposalView { id: pview; width: stepsFlick.width; proposal: content.shown; numbered: content.isPlan; generation: content.epoch }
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
            // Counted from where the rows are (a step may take two lines, a
            // quoted text a line of its own).
            readonly property int below: { pview.implicitHeight; return PS.hiddenRows(pview.rows(), stepsFlick.contentY + stepsFlick.height); }
            visible: below > 0
            width: parent.width
            role: "small"
            color: Theme.warning
            text: Tr.n("%1 more step below: scroll to see it before you confirm", "%1 more steps below: scroll to see them before you confirm", below)
        }

        Txt {
            id: planTxt
            visible: content.isPlan
            width: parent.width
            wrapMode: Text.Wrap
            elide: Text.ElideNone
            role: "small"
            text: content.shown ? Tr.n("%1 step, run in this order once you confirm. It stops at the first step that fails.",
                                   "%1 steps, run in this order once you confirm. It stops at the first step that fails.",
                                   (content.shown.steps || []).length) : ""
        }

        // The agent's reason, quoted and apart from the shell's own
        // text: its words, not something the shell checked.
        Rectangle {
            id: reasonBox
            visible: content.asksControl && content.controlReason !== ""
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
                Txt { text: "“" + content.controlReason + "”"; textFormat: Text.PlainText; font.italic: true; width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone }
            }
        }

        Rectangle {
            id: warnBox
            visible: content.asksControl || content.asksScreen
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
                text: content.asksControl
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
            text: (content.viaGate ? Tr.t("Nothing runs unless you confirm. Your decision goes to the approvals queue and is recorded.")
                               : Tr.t("Nothing runs unless you confirm. Your decision is recorded in the activity log.")) +
                  (content.remaining > 0 ? "  " + Tr.t("Expires in %1.").arg(Math.floor(content.remaining / 60) + ":" + ("0" + content.remaining % 60).slice(-2)) : "")
        }

        Row {
            id: buttonRow
            spacing: Theme.s2
            anchors.right: parent.right
            Btn { id: declineBtn; text: Tr.t("Decline"); variant: "outline"; e2e: "confirm-decline"; KeyNavigation.right: rememberBtn.visible ? rememberBtn : confirmBtn; onClicked: content.decide(false) }
            Btn { id: rememberBtn; visible: content.remember !== ""; text: Tr.t("Approve and remember (%1)").arg(content.remember); variant: "outline"; e2e: "confirm-remember"; opacity: content.canConfirm ? 1 : 0.5; KeyNavigation.left: declineBtn; KeyNavigation.right: confirmBtn; onClicked: content.decideRemember() }
            Btn { id: confirmBtn; text: content.asksControl ? Tr.t("Allow control") : (content.asksScreen ? Tr.t("Show screenshot") : Tr.t("Confirm")); icon: "check"; variant: "primary"; e2e: "confirm-allow"; opacity: content.canConfirm ? 1 : 0.5; KeyNavigation.left: rememberBtn.visible ? rememberBtn : declineBtn; onClicked: content.decide(true) }
        }
    }
}
