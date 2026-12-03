import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Wayland

// The panel's network popover (the network item next to the status
// icons): wired, Wi-Fi, VPNs, airplane mode (NetworkPanel.qml). It opens
// under the panel at the right, like quick settings; a click outside or
// Escape closes it and the focus goes back to the panel item.
PanelWindow {
    id: win
    // Hangs from the panel like quick settings: on the display whose
    // panel was clicked, else the focused display when it has a panel,
    // else under the panel of another display (Ui.anchorScreen).
    screen: Ui.screenNamed(Ui.anchorScreen)
    Component.onCompleted: Ui.registerSurface("network", win, card)
    visible: Ui.network || card.opacity > 0
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Normal
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-network"
    WlrLayershell.keyboardFocus: Ui.network && !Ui.modal ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    Connections {
        target: Ui
        function onNetworkChanged() {
            if (!Ui.network) return;
            panel.reset();
            Net.refresh();
            Qt.callLater(() => { Nav.initial(col, Ui.focusKey); Ui.focusKey = ""; });
        }
    }

    MouseArea { anchors.fill: parent; onClicked: Ui.network = false }

    Surface {
        id: card
        width: Math.min(380, parent.width - Theme.popoverGap * 2)
        height: Math.min(col.implicitHeight + Theme.s4 * 2, parent.height - Theme.popoverGap * 2)
        anchors.right: parent.right
        anchors.rightMargin: Theme.popoverGap
        y: (Theme.panelPosition === "bottom" ? parent.height - height - Theme.popoverGap : Theme.popoverGap) + (Ui.network ? 0 : (Theme.panelPosition === "bottom" ? Theme.s4 : -Theme.s4))
        opacity: Ui.network ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on y { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        MouseArea { anchors.fill: parent }
        Keys.onEscapePressed: Ui.dismiss()

        Flickable {
            anchors.fill: parent
            anchors.margins: Theme.s4
            contentHeight: col.implicitHeight
            clip: true
            boundsBehavior: Flickable.StopAtBounds
            ColumnLayout {
                id: col
                width: parent.width
                Accessible.role: Accessible.Pane
                Accessible.name: Tr.t("Network")
                NetworkPanel { id: panel; Layout.fillWidth: true }
            }
        }
    }
}
