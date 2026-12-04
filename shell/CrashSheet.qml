import QtQuick
import Quickshell
import Quickshell.Wayland

// A problem report (crash.preview): what crashed, and the exact text a
// report would carry, in full, before anything leaves the computer.
// Report opens the browser on a prefilled public issue (the daemon saves
// the text and copies it to the clipboard too); Save only keeps it here;
// Not now asks once more in a later session; Never silences this
// problem. The daemon refuses every answer right after agent input, and
// the shell is modal while the sheet is up (agents cannot press Report).
// Keyboard: focus starts on Not now, so a stray Return sends nothing.
PanelWindow {
    id: win
    property var preview: null
    property string status: ""
    property bool statusError: false
    property bool busy: false
    property bool reported: false
    // Report and the others take no input for 0.7 s after the sheet
    // opens: a click meant for what was there before never sends anything.
    property bool armed: false
    Timer { id: arm; interval: 700; onTriggered: win.armed = true }

    visible: Ui.crashId !== ""
    screen: Ui.screenNamed(Ui.focusedScreen)
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-crash-report"
    WlrLayershell.keyboardFocus: visible && !Ui.polkitActive ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None
    Binding { target: Ui; property: "crashActive"; value: win.visible }

    function load() {
        win.preview = null; win.status = ""; win.statusError = false; win.reported = false;
        win.armed = false; arm.restart();
        if (Ui.crashId === "") return;
        Bus.call("crash.preview", { id: Ui.crashId }, (ok, res) => {
            if (ok) win.preview = res;
            else { win.status = String(res); win.statusError = true; }
            Ui.focusVisible = true;
            Qt.callLater(() => Nav.initial(col, "crash-later"));
        });
    }
    function close() { Ui.crashId = ""; }
    function decide(op) {
        if (!win.preview || win.busy || !win.armed) return;
        win.busy = true;
        Bus.call(op, { id: win.preview.id }, (ok, res) => {
            win.busy = false;
            if (!ok) { win.status = String(res); win.statusError = true; return; }
            if (op === "crash.report") {
                win.reported = true;
                win.status = Tr.t("The issue page opened in your browser. The full text is also on your clipboard and saved in %1.").arg(res.saved || "");
                win.statusError = false;
                Qt.callLater(() => link.focusInput());
                return;
            }
            win.close();
        });
    }
    function saveLink() {
        if (!win.preview || link.text.trim() === "") return;
        Bus.call("crash.link", { id: win.preview.id, link: link.text.trim() }, (ok, res) => {
            if (!ok) { win.status = String(res); win.statusError = true; return; }
            win.close();
        });
    }

    Connections {
        target: Ui
        function onCrashIdChanged() { win.load(); }
    }
    Component.onCompleted: load()

    Rectangle { anchors.fill: parent; color: Theme.scrim; MouseArea { anchors.fill: parent } }

    Surface {
        radius: Theme.radiusXl
        width: Math.min(760, parent.width - Theme.s6 * 2)
        height: Math.min(col.implicitHeight + Theme.s6 * 2, parent.height - Theme.s6 * 2)
        anchors.centerIn: parent
        Accessible.role: Accessible.Dialog
        Accessible.name: win.preview ? win.preview.summary : Tr.t("Problem report")
        Keys.onEscapePressed: win.close()
        Column {
            id: col
            anchors.fill: parent
            anchors.margins: Theme.s6
            spacing: Theme.s3
            Row {
                spacing: Theme.s3
                Icon { name: "warning"; size: Theme.fontTitle * 1.6; color: Theme.warning }
                Txt {
                    text: win.preview ? win.preview.summary : Tr.t("Problem report")
                    role: "title"; anchors.verticalCenter: parent.verticalCenter
                }
            }
            Txt {
                width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
                text: Tr.t("Reports are public. Below is the whole text a report would carry: versions, the drivers' names, the stack trace and a few filtered log lines. Your name, this computer's name, your files, addresses and the windows you had open are not in it. Nothing is sent unless you choose Report, which opens a new issue in your browser for you to send.")
            }
            Txt {
                visible: !!(win.preview && win.preview.shortened)
                width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
                text: Tr.t("The text is too long for a link: the issue page gets its beginning, and the full text goes to your clipboard to paste there.")
            }
            Rectangle {
                width: parent.width
                height: Math.min(320, Math.max(120, report.contentHeight + Theme.s3 * 2))
                radius: Theme.radiusMd
                color: Theme.surface
                border.width: 1; border.color: Theme.border
                Flickable {
                    id: flick
                    anchors.fill: parent
                    anchors.margins: Theme.s3
                    clip: true
                    contentWidth: width
                    contentHeight: report.contentHeight
                    boundsBehavior: Flickable.StopAtBounds
                    activeFocusOnTab: true
                    Accessible.role: Accessible.StaticText
                    Accessible.name: Tr.t("Report text")
                    Keys.onUpPressed: contentY = Math.max(0, contentY - 40)
                    Keys.onDownPressed: contentY = Math.min(Math.max(0, contentHeight - height), contentY + 40)
                    TextEdit {
                        id: report
                        width: flick.width
                        readOnly: true
                        selectByMouse: true
                        wrapMode: TextEdit.WrapAnywhere
                        textFormat: TextEdit.PlainText
                        font.family: Theme.fontMono
                        font.pointSize: Theme.fontSmall
                        color: Theme.text
                        selectionColor: Theme.accentSoft
                        text: win.preview ? win.preview.text : ""
                    }
                    FocusRing { parent: flick; target: flick; inside: true }
                }
            }
            Txt {
                visible: !!(win.preview && win.preview.repo)
                width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: win.preview ? Tr.t("Report goes to the public issues of github.com/%1, with your GitHub account.").arg(win.preview.repo) : ""
            }
            Txt {
                visible: win.status !== ""
                width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone
                color: win.statusError ? Theme.danger : Theme.text
                text: win.status
            }
            Row {
                visible: win.reported
                spacing: Theme.s2
                width: parent.width
                Field {
                    id: link
                    width: parent.width - saveLinkBtn.width - Theme.s2
                    placeholder: Tr.t("Paste the issue's link here (optional)")
                    accessibleName: Tr.t("Issue link")
                    e2e: "crash-link"
                    onAccepted: win.saveLink()
                }
                Btn { id: saveLinkBtn; text: Tr.t("Keep link"); variant: "outline"; e2e: "crash-link-save"; onClicked: win.saveLink() }
            }
            NavRow {
                anchors.right: parent.right
                spacing: Theme.s2
                visible: !win.reported
                Btn { text: Tr.t("Never for this problem"); variant: "ghost"; e2e: "crash-never"; enabled: win.preview !== null && !win.busy; onClicked: win.decide("crash.never") }
                Btn { text: Tr.t("Not now"); variant: "ghost"; e2e: "crash-later"; enabled: win.preview !== null && !win.busy; onClicked: win.decide("crash.later") }
                Btn { text: Tr.t("Save only"); variant: "outline"; e2e: "crash-save"; enabled: win.preview !== null && !win.busy; onClicked: win.decide("crash.save") }
                Btn { text: Tr.t("Report"); variant: "primary"; e2e: "crash-report"; enabled: win.preview !== null && !win.busy; onClicked: win.decide("crash.report") }
            }
            Btn {
                visible: win.reported
                anchors.right: parent.right
                text: Tr.t("Close"); variant: "ghost"; e2e: "crash-close"; onClicked: win.close()
            }
        }
    }
}
