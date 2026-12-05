import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Wayland

// "Basalt shell was updated. Restart the shell to finish": shown when the
// shell was upgraded under the running session (the daemon's update
// check), when this UI and the daemon come from different packages, or
// when the daemon did not know an operation of this UI (Bus.restartNeeded).
// Restart runs basalt-shell-ui restart: the new daemon and UI start in the
// same session, windows stay. Later hides it until the next change.
PanelWindow {
    id: win
    // Under the panel, like notification popups (Ui.panelScreen).
    screen: Ui.screenNamed(Ui.anchorScreen)
    visible: Bus.restartNeeded && !Ui.updateLater && !Ui.locked
    anchors.top: Theme.panelPosition !== "bottom"
    anchors.bottom: Theme.panelPosition === "bottom"
    anchors.right: true
    implicitWidth: 400
    implicitHeight: card.implicitHeight + Theme.s4
    color: "transparent"
    exclusionMode: ExclusionMode.Normal
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-update-notice"
    WlrLayershell.keyboardFocus: WlrKeyboardFocus.OnDemand

    property bool restarting: false

    Surface {
        id: card
        x: Theme.s2
        y: Theme.s2
        width: parent.width - Theme.s2 * 2
        implicitHeight: col.implicitHeight + Theme.s3 * 2
        Accessible.role: Accessible.AlertMessage
        Accessible.name: Bus.restartMessage

        RowLayout {
            id: col
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: Theme.s3
            spacing: Theme.s3
            Icon { name: "restart"; color: Theme.accent; size: Theme.fontLarge * 1.6; Layout.alignment: Qt.AlignTop }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: Theme.s2
                Txt {
                    Layout.fillWidth: true
                    text: win.restarting ? Tr.t("Restarting the shell. Your windows stay open.") : Bus.restartMessage
                    wrapMode: Text.Wrap
                    elide: Text.ElideNone
                }
                NavRow {
                    spacing: Theme.s2
                    visible: !win.restarting
                    Accessible.name: Bus.restartMessage
                    Btn {
                        text: Tr.t("Restart the shell")
                        icon: "restart"
                        variant: "primary"
                        e2e: "update-restart"
                        onClicked: { win.restarting = true; Ui.restartShell(); }
                    }
                    Btn { text: Tr.t("Later"); variant: "ghost"; e2e: "update-later"; onClicked: Ui.updateLater = true }
                }
            }
        }
    }
}
