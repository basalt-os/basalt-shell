import QtQuick
import Quickshell
import Quickshell.Wayland

// A Bluetooth pairing question (BlueZ asks the daemon, the session's
// pairing agent; Bt.questions, the "bluetooth-question" event, sent to the
// shell UI only). Kinds: compare a number shown on both devices, type the
// passkey or the PIN the other device shows, type this code on the other
// device, allow a device that asks to pair, allow a service. The answer
// goes to the daemon (bluetooth.answer, the shell UI only, never right
// after agent input) and from there to BlueZ; a code typed here is never
// logged. No answer before the deadline is a refusal. The sheet opens on
// its refusing button (a stray Return never pairs anything), and the shell
// is modal while it is up (the daemon refuses agent input). shell.qml
// builds it only while a question waits.
Scope {
    id: root
    readonly property var q: Bt.questions.length > 0 ? Bt.questions[0] : null
    readonly property string kind: q ? q.kind : ""
    readonly property bool typed: kind === "passkey" || kind === "pin"
    readonly property bool display: kind === "display-passkey" || kind === "display-pin"
    property bool sending: false
    property int left: 0
    // The positive button takes no input for 0.7 s after a question
    // appears (as on the confirmation sheet): a click or a key meant for
    // what was there before never pairs anything.
    property bool armed: false
    Timer { id: arm; interval: 700; onTriggered: root.armed = true }

    Binding { target: Ui; property: "btQuestionActive"; value: root.q !== null }

    function answer(accept) {
        if (!root.q || root.sending) return;
        const id = root.q.id;
        const v = root.typed && accept ? input.text : "";
        input.text = "";
        root.sending = true;
        Bus.call("bluetooth.answer", { id: id, accept: accept, value: v }, (ok, res) => {
            root.sending = false;
            if (!ok) errorText.text = String(res);
        });
    }
    function focusFirst() {
        if (root.typed) input.focusInput();
        else if (no.visible) no.forceActiveFocus(Qt.TabFocusReason);
    }
    // The person's display when it arrives (pairing from Settings or the
    // popover: there), kept while it is up.
    property string promptScreen: ""
    onQChanged: {
        if (root.q) root.promptScreen = Ui.bluetooth ? Ui.anchorScreen : Ui.focusedScreen;
        errorText.text = "";
        root.armed = false;
        arm.restart();
        Ui.focusVisible = true;
        if (root.q) Qt.callLater(root.focusFirst);
    }
    Timer {
        running: root.q !== null
        interval: 1000; repeat: true; triggeredOnStart: true
        onTriggered: root.left = root.q ? Math.max(0, Math.round((new Date(root.q.deadline).getTime() - Date.now()) / 1000)) : 0
    }

    PanelWindow {
        visible: root.q !== null
        screen: Ui.screenNamed(root.promptScreen)
        anchors { top: true; bottom: true; left: true; right: true }
        color: Theme.scrim
        exclusionMode: ExclusionMode.Ignore
        WlrLayershell.layer: WlrLayer.Overlay
        WlrLayershell.namespace: "basalt-bluetooth-pairing"
        WlrLayershell.keyboardFocus: visible ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None
        onVisibleChanged: if (visible) Qt.callLater(root.focusFirst)

        Surface {
            radius: Theme.radiusXl
            width: Math.min(520, parent.width - 48)
            height: col.implicitHeight + Theme.s6 * 2
            anchors.centerIn: parent
            Accessible.role: Accessible.Dialog
            Accessible.name: title.text
            Keys.onEscapePressed: root.answer(false)
            Column {
                id: col
                anchors.fill: parent
                anchors.margins: Theme.s6
                spacing: Theme.s3
                Row {
                    spacing: Theme.s3
                    Icon { name: root.q ? Bt.iconFor({ type: root.q.type, icon: "" }) : "bluetooth"; size: Theme.fontTitle * 1.8; color: Theme.accent }
                    Txt {
                        id: title
                        anchors.verticalCenter: parent.verticalCenter
                        role: "title"
                        text: !root.q ? "" : (root.kind === "service" ? Tr.t("Allow a Bluetooth service?")
                              : (root.q.incoming ? Tr.t("A device asks to pair") : Tr.t("Pair with %1").arg(root.q.device)))
                    }
                }
                Txt {
                    width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: {
                        if (!root.q) return "";
                        switch (root.kind) {
                        case "confirm": return Tr.t("Check that %1 shows this number, then pair. If the numbers differ, do not pair.").arg(root.q.device);
                        case "passkey": return Tr.t("Type the six digits %1 shows.").arg(root.q.device);
                        case "pin": return Tr.t("Type the PIN of %1. Older devices often use 0000 or 1234; the manual says which.").arg(root.q.device);
                        case "display-passkey": return Tr.t("Type this number on %1, then press Enter there.").arg(root.q.device);
                        case "display-pin": return Tr.t("Type this PIN on %1.").arg(root.q.device);
                        case "authorize": return Tr.t("%1 wants to pair with this computer. Allow it only if you are pairing it yourself now.").arg(root.q.device);
                        case "service": return Tr.t("%1 wants to use %2 on this computer.").arg(root.q.device).arg(root.q.service);
                        }
                        return "";
                    }
                }
                // The number or PIN to compare or to type on the other device.
                Txt {
                    visible: root.q !== null && (root.kind === "confirm" || root.display)
                    text: root.q && root.q.code ? (root.kind === "display-pin" ? root.q.code : root.q.code.replace(/(\d{3})(\d{3})/, "$1 $2")) : ""
                    role: "display"
                    font.letterSpacing: 4
                    anchors.horizontalCenter: parent.horizontalCenter
                    Accessible.role: Accessible.StaticText
                    Accessible.name: root.q && root.q.code ? root.q.code.split("").join(" ") : ""
                }
                Field {
                    id: input
                    visible: root.typed
                    width: parent.width
                    e2e: "bt-code"
                    accessibleName: root.kind === "pin" ? Tr.t("PIN") : Tr.t("Passkey")
                    icon: "key"
                    input.inputMethodHints: root.kind === "passkey" ? (Qt.ImhDigitsOnly | Qt.ImhSensitiveData | Qt.ImhNoPredictiveText) : (Qt.ImhSensitiveData | Qt.ImhNoPredictiveText)
                    input.maximumLength: root.kind === "passkey" ? 6 : 16
                    onAccepted: if (input.text !== "" && root.armed) root.answer(true)
                }
                Txt {
                    visible: root.q !== null
                    width: parent.width; role: "small"; color: Theme.textMuted
                    text: root.display ? Tr.t("This closes by itself when pairing ends.")
                                       : Tr.n("Refused in %1 second without an answer.", "Refused in %1 seconds without an answer.", root.left)
                }
                Txt {
                    id: errorText
                    visible: text !== ""
                    width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone
                    color: Theme.danger
                }
                // One Tab stop; Left and Right move between the buttons.
                NavRow {
                    anchors.right: parent.right
                    spacing: Theme.s2
                    Accessible.name: title.text
                    Btn {
                        id: no
                        text: root.display ? Tr.t("Cancel") : (root.kind === "confirm" || root.typed ? Tr.t("Cancel") : Tr.t("Don't allow"))
                        variant: "outline"
                        e2e: "bt-question-no"
                        onClicked: root.answer(false)
                    }
                    Btn {
                        visible: !root.display
                        text: root.kind === "confirm" ? Tr.t("Pair") : (root.typed ? Tr.t("Pair") : Tr.t("Allow"))
                        variant: "primary"
                        e2e: "bt-question-yes"
                        enabled: !root.sending && (!root.typed || input.text !== "")
                        opacity: root.armed ? 1 : 0.5
                        onClicked: if (root.armed) root.answer(true)
                    }
                }
            }
        }
    }
}
