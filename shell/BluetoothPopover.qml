import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Wayland

// The panel's Bluetooth popover (the Bluetooth item next to the status
// icons): on or off and the paired devices (BluetoothPanel.qml). It is
// built only while open (shell.qml loads it lazily, so the always-on
// shell does not hold it); it opens under the panel at the right, like
// the network popover; a click outside or Escape closes it and the focus
// goes back to the panel item.
PanelWindow {
    id: win
    screen: Ui.screenNamed(Ui.anchorScreen)
    Component.onCompleted: {
        Ui.registerSurface("bluetooth", win, card);
        Bt.refresh();
        card.opacity = 1;
        Qt.callLater(() => { Nav.initial(col, Ui.focusKey); Ui.focusKey = ""; });
    }
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Normal
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-bluetooth"
    WlrLayershell.keyboardFocus: !Ui.modal ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    MouseArea { anchors.fill: parent; onClicked: Ui.bluetooth = false }

    Surface {
        id: card
        width: Math.min(380, parent.width - Theme.popoverGap * 2)
        height: Math.min(col.implicitHeight + Theme.s4 * 2, parent.height - Theme.popoverGap * 2)
        anchors.right: parent.right
        anchors.rightMargin: Theme.popoverGap
        y: Theme.panelPosition === "bottom" ? parent.height - height - Theme.popoverGap : Theme.popoverGap
        opacity: 0
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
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
                Accessible.name: Tr.t("Bluetooth")
                BluetoothPanel { Layout.fillWidth: true }
            }
        }
    }
}
