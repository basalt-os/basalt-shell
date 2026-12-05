import QtQuick

// The panel's Bluetooth item: shown while Bluetooth is on, in the accent
// while a device is connected. It opens the Bluetooth popover.
Pressable {
    id: bi
    signal open()
    visible: Bt.on
    implicitWidth: visible ? icon.implicitWidth + Theme.s3 : 0
    radius: Theme.radiusSm
    color: hovered || Ui.bluetooth ? Theme.hover : "transparent"
    e2e: "panel-bluetooth"
    accessibleName: Bt.connected.length > 0 ? Tr.t("Bluetooth, %1").arg(Bt.connectedName) : Tr.t("Bluetooth on")
    accessibleDescription: Tr.t("Opens the Bluetooth menu")
    onClicked: bi.open()
    Icon {
        id: icon
        anchors.centerIn: parent
        name: "bluetooth"
        size: Theme.fontSize * 1.4
        color: Bt.connected.length > 0 ? Theme.accentFg : Theme.text
    }
}
