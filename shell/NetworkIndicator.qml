import QtQuick

// The panel's network item: the link in use (wired, Wi-Fi with its
// strength, offline, airplane mode) and, while any VPN or WireGuard
// connection is up, a VPN mark next to it. It opens the network popover.
Pressable {
    id: ni
    signal open()
    readonly property string kind: Net.kind
    implicitWidth: row.implicitWidth + Theme.s3
    radius: Theme.radiusSm
    color: hovered || Ui.network ? Theme.hover : "transparent"
    e2e: "panel-network"
    accessibleName: {
        const link = Net.airplane ? Tr.t("Airplane mode") : (!Net.online ? Tr.t("Offline")
                     : (ni.kind === "wifi" ? Tr.t("Wi-Fi, %1").arg(Net.name) : (ni.kind === "wired" ? Tr.t("Wired network") : Net.name)));
        return Net.vpnActive > 0 ? Tr.t("%1, VPN on").arg(link) : link;
    }
    accessibleDescription: Tr.t("Opens the network menu")
    onClicked: ni.open()

    Row {
        id: row
        anchors.centerIn: parent
        spacing: Theme.s1
        Icon {
            name: Net.airplane ? "airplane" : (!Net.online ? "offline" : (ni.kind === "wifi" ? "wifi" : "network"))
            size: Theme.fontSize * 1.5
            color: !Net.online ? Theme.textMuted : Theme.text
            opacity: ni.kind === "wifi" && Net.wifiSignal >= 0 && Net.wifiSignal < 40 ? 0.6 : 1
            anchors.verticalCenter: parent.verticalCenter
        }
        // The VPN mark: accent while up, muted and pulsing while one connects.
        Icon {
            visible: Net.vpnActive > 0 || Net.vpnConnecting
            name: "vpn"
            size: Theme.fontSize * 1.35
            color: Net.vpnActive > 0 ? Theme.accent : Theme.textMuted
            anchors.verticalCenter: parent.verticalCenter
            SequentialAnimation on opacity {
                running: Net.vpnConnecting && Net.vpnActive === 0 && Theme.animate
                loops: Animation.Infinite
                alwaysRunToEnd: true
                NumberAnimation { from: 1; to: 0.35; duration: 600 }
                NumberAnimation { from: 0.35; to: 1; duration: 600 }
            }
        }
    }
}
