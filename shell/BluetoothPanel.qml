import QtQuick
import QtQuick.Layouts

// Bluetooth, in the spirit of GNOME's quick settings: on or off, the
// paired devices with what each is doing (connected, battery), connect or
// disconnect with a click, and a way to Settings, Bluetooth for pairing a
// new device and everything else. Shown in the panel's Bluetooth popover
// and under quick settings' Bluetooth tile; both load it only when they
// open. Every change asks the daemon (bluetooth.*), which asks BlueZ; a
// switch shows what BlueZ says, never what was only asked.
ColumnLayout {
    id: bp
    spacing: Theme.s2

    // Compact: under quick settings' tiles (no title).
    property bool compact: false
    property string error: ""

    function done(ok, res) { bp.error = ok ? "" : String(res); }
    function openSettings() {
        Ui.bluetooth = false; Ui.quickSettings = false;
        Ui.open("settings", "bluetooth");
    }
    // At most eight devices here; the rest are in Settings.
    readonly property var list: Bt.paired.slice(0, 8)

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.s2
        Icon { name: Bt.on ? "bluetooth" : "bluetooth-off"; size: Theme.fontLarge * 1.3; color: Bt.on ? Theme.text : Theme.textMuted }
        Column {
            Layout.fillWidth: true
            Txt { text: Tr.t("Bluetooth"); role: bp.compact ? "body" : "large"; font.weight: Font.DemiBold; width: parent.width }
            Txt {
                width: parent.width; role: "small"; color: Theme.textMuted; wrapMode: Text.Wrap; elide: Text.ElideNone
                text: Bt.problem !== "" ? Bt.problem
                      : (Bt.state && Bt.state.hard_blocked ? Tr.t("Turned off by the computer's switch")
                      : (!Bt.on ? (Bt.blocked ? Tr.t("Off (airplane mode)") : Tr.t("Off"))
                      : (Bt.connectedName !== "" ? Bt.connectedName : Tr.t("On, nothing connected"))))
            }
        }
        Toggle {
            e2e: "bt-power"
            label: Tr.t("Bluetooth")
            enabled: Bt.hasAdapter && !(Bt.state && Bt.state.hard_blocked)
            checked: Bt.on
            onToggled: Bt.setPower(!checked, bp.done)
        }
    }

    Txt {
        visible: Bt.on && bp.list.length === 0
        text: Tr.t("No paired devices. Pair one in Settings, Bluetooth.")
        role: "small"; color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    // The paired devices: a click connects or disconnects. Index-based,
    // so a new state updates the rows in place and the focus stays.
    NavColumn {
        id: devs
        visible: Bt.on && bp.list.length > 0
        Layout.fillWidth: true
        spacing: 2
        Accessible.name: Tr.t("Paired devices")
        Repeater {
            model: bp.list.length
            delegate: Pressable {
                id: row
                required property int index
                readonly property var d: bp.list[index] || ({})
                readonly property string busy: Bt.busyOf(d)
                width: devs.width
                implicitHeight: Theme.fontSize * 3.2
                radius: Theme.radiusMd
                color: d.connected ? Theme.alpha(Theme.accent, 0.18) : (hovered ? Theme.hover : "transparent")
                e2e: "bt-dev:" + d.id
                accessibleName: d.name
                accessibleDescription: sub.text + ". " + (d.connected ? Tr.t("Press to disconnect") : Tr.t("Press to connect"))
                checkable: true
                checked: d.connected === true
                onClicked: if (busy === "") Bt.device(d.connected ? "disconnect" : "connect", d, bp.done)
                Icon {
                    id: devIcon
                    name: Bt.iconFor(row.d)
                    size: Theme.fontLarge * 1.3
                    color: row.d.connected ? Theme.text : Theme.textMuted
                    anchors.left: parent.left; anchors.leftMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                }
                Column {
                    anchors.left: devIcon.right; anchors.leftMargin: Theme.s2
                    anchors.right: battery.left; anchors.rightMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                    Txt { text: row.d.name; width: parent.width; elide: Text.ElideRight }
                    Txt { id: sub; text: Bt.errorOf(row.d) || Bt.stateText(row.d); role: "small"; width: parent.width; elide: Text.ElideRight
                          color: Bt.errorOf(row.d) !== "" ? Theme.danger : Theme.textMuted }
                }
                Row {
                    id: battery
                    visible: row.d.battery >= 0
                    spacing: Theme.s1
                    anchors.right: parent.right; anchors.rightMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                    Icon { name: "battery"; size: Theme.fontSize * 1.2; color: row.d.battery < 20 ? Theme.warning : Theme.textMuted; anchors.verticalCenter: parent.verticalCenter }
                    Txt { text: Tr.t("%1%").arg(row.d.battery); role: "small"; color: Theme.textMuted; anchors.verticalCenter: parent.verticalCenter }
                }
            }
        }
    }

    Txt {
        visible: bp.error !== ""
        text: bp.error
        color: Theme.danger; role: "small"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.AlertMessage
        Accessible.name: bp.error
    }
    Btn {
        text: Tr.t("Bluetooth settings")
        icon: "sliders"
        variant: "outline"
        e2e: "bt-settings"
        Layout.alignment: Qt.AlignRight
        onClicked: bp.openSettings()
    }
}
