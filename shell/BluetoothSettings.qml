import QtQuick
import QtQuick.Layouts

// Settings, Bluetooth: Bluetooth on or off, visible to other devices for
// two minutes, the devices this computer knows (connect, disconnect,
// forget, trust, battery), and nearby devices to pair, found by a scan
// that runs while this page shows (a minute at a time). Every change asks
// the daemon (bluetooth.*), which asks BlueZ. A pairing question (a
// number to compare, a code to type) opens on the shell's own sheet, never
// in this program: Settings cannot answer it.
ColumnLayout {
    id: page
    spacing: Theme.s4

    property string status: ""
    property bool statusError: false
    // The device whose row shows its actions (forget, trust).
    property string open: ""
    readonly property bool shown: visible && Ui.settings
    readonly property var ad: Bt.adapter
    readonly property bool scanning: Bt.hasAdapter && Bt.adapter.discovering === true

    function done(ok, res) {
        page.status = ok ? "" : String(res);
        page.statusError = !ok;
    }
    // A scan runs while the page shows: started on showing, again each
    // minute, stopped when the page goes.
    function scan(on) { if (Bt.on) Bt.act("bluetooth.scan", { on: on }, null); }
    onShownChanged: {
        if (shown) { Bt.refresh(); scan(true); }
        else scan(false);
    }
    Timer {
        running: page.shown && Bt.on
        interval: 55000; repeat: true
        onTriggered: page.scan(true)
    }
    Connections {
        target: Bt
        function onOnChanged() { if (page.shown && Bt.on) page.scan(true); }
    }
    Component.onDestruction: if (shown) scan(false)

    Txt { text: Tr.t("Bluetooth"); role: "display" }

    Txt {
        visible: Bt.problem !== ""
        text: Bt.problem + " " + (Bt.available ? "" : Tr.t("An administrator can start it: systemctl enable --now bluetooth."))
        color: Theme.warning
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    RowLayout {
        visible: Bt.hasAdapter
        Layout.fillWidth: true
        spacing: Theme.s3
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 0
            Txt { text: Tr.t("Bluetooth"); Layout.fillWidth: true }
            Txt {
                text: Bt.state && Bt.state.hard_blocked ? Tr.t("Turned off by the computer's switch.")
                      : (!Bt.on && Bt.blocked ? Tr.t("Off: airplane mode. Turning Bluetooth on leaves airplane mode for Bluetooth only.")
                      : (Bt.on && page.ad ? Tr.t("Other devices see this computer as %1 while it is visible.").arg(page.ad.name) : ""))
                visible: text !== ""
                role: "small"; color: Theme.textMuted
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }
        }
        Toggle {
            e2e: "bt-settings-power"
            label: Tr.t("Bluetooth")
            enabled: !(Bt.state && Bt.state.hard_blocked)
            checked: Bt.on
            onToggled: Bt.setPower(!checked, page.done)
        }
    }
    RowLayout {
        visible: Bt.on
        Layout.fillWidth: true
        spacing: Theme.s3
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 0
            Txt { text: Tr.t("Visible to other devices"); Layout.fillWidth: true }
            Txt {
                text: page.ad && page.ad.discoverable ? Tr.t("For two minutes, so a phone or another computer can find this one.")
                                                      : Tr.t("Only needed when the other device starts the pairing.")
                role: "small"; color: Theme.textMuted
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }
        }
        Toggle {
            e2e: "bt-settings-visible"
            label: Tr.t("Visible to other devices")
            checked: page.ad !== null && page.ad.discoverable === true
            onToggled: Bt.act("bluetooth.discoverable", { on: !checked }, page.done)
        }
    }

    // ---- My devices --------------------------------------------------------
    Section { title: Tr.t("My devices"); visible: Bt.on }
    Txt {
        visible: Bt.on && Bt.paired.length === 0
        text: Tr.t("No paired devices yet. Put a device in pairing mode, then choose it below.")
        color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
    Repeater {
        model: Bt.on ? Bt.paired.length : 0
        delegate: ColumnLayout {
            id: mine
            required property int index
            readonly property var d: Bt.paired[index] || ({})
            readonly property string busy: Bt.busyOf(d)
            Layout.fillWidth: true
            spacing: Theme.s1
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s3
                Icon { name: Bt.iconFor(mine.d); size: Theme.fontLarge * 1.4; color: mine.d.connected ? Theme.accentFg : Theme.textMuted }
                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 0
                    Txt { text: mine.d.name; Layout.fillWidth: true; elide: Text.ElideRight; font.weight: Font.Medium }
                    Txt {
                        text: Bt.typeLabel(mine.d) + ", " + Bt.stateText(mine.d) + (mine.d.trusted ? "" : ", " + Tr.t("asks before connecting"))
                        role: "small"; color: Theme.textMuted
                        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                    }
                }
                NavRow {
                    spacing: Theme.s2
                    Accessible.name: mine.d.name
                    Btn {
                        text: mine.d.connected ? Tr.t("Disconnect") : Tr.t("Connect")
                        variant: mine.d.connected ? "outline" : "primary"
                        e2e: "bt-settings-connect:" + mine.d.id
                        enabled: mine.busy === ""
                        onClicked: Bt.device(mine.d.connected ? "disconnect" : "connect", mine.d, page.done)
                    }
                    Btn {
                        icon: "sliders"
                        variant: "ghost"
                        e2e: "bt-settings-more:" + mine.d.id
                        accessibleName: Tr.t("More for %1").arg(mine.d.name)
                        checkable: true
                        checked: page.open === mine.d.id
                        onClicked: page.open = page.open === mine.d.id ? "" : mine.d.id
                    }
                }
            }
            Txt {
                visible: Bt.errorOf(mine.d) !== ""
                text: Bt.errorOf(mine.d)
                color: Theme.danger; role: "small"
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }
            // Forget and trust, behind the row's second button.
            NavFlow {
                visible: page.open === mine.d.id
                Layout.fillWidth: true
                Layout.leftMargin: Theme.fontLarge * 1.4 + Theme.s3
                spacing: Theme.s2
                Accessible.name: Tr.t("More for %1").arg(mine.d.name)
                Btn {
                    text: mine.d.trusted ? Tr.t("Ask before it connects") : Tr.t("Let it connect without asking")
                    variant: "outline"
                    e2e: "bt-settings-trust:" + mine.d.id
                    onClicked: Bt.device(mine.d.trusted ? "untrust" : "trust", mine.d, page.done)
                }
                Btn {
                    text: Tr.t("Forget this device")
                    variant: "outline"
                    e2e: "bt-settings-forget:" + mine.d.id
                    onClicked: forgetAsk.who = mine.d.id
                }
            }
            // Asked first; the keyboard lands on Keep.
            RowLayout {
                id: forgetAsk
                property string who: ""
                visible: who === mine.d.id && page.open === mine.d.id
                Layout.fillWidth: true
                Layout.leftMargin: Theme.fontLarge * 1.4 + Theme.s3
                spacing: Theme.s2
                Txt { text: Tr.t("Forget %1? It has to be paired again to connect.").arg(mine.d.name); Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
                NavRow {
                    spacing: Theme.s2
                    Accessible.name: Tr.t("Forget this device")
                    Btn { id: keepBtn; text: Tr.t("Keep"); variant: "outline"; e2e: "bt-settings-forget-no"; onClicked: forgetAsk.who = "" }
                    Btn { text: Tr.t("Forget"); variant: "danger"; e2e: "bt-settings-forget-yes"; onClicked: { forgetAsk.who = ""; page.open = ""; Bt.device("forget", mine.d, page.done); } }
                }
                onVisibleChanged: if (visible) Qt.callLater(() => keepBtn.forceActiveFocus(Qt.TabFocusReason))
            }
        }
    }

    // ---- Nearby --------------------------------------------------------------
    RowLayout {
        visible: Bt.on
        Layout.fillWidth: true
        Section { title: Tr.t("Nearby devices"); Layout.fillWidth: true }
        Txt { visible: page.scanning; text: Tr.t("Searching"); role: "small"; color: Theme.textMuted }
        Btn {
            visible: !page.scanning
            text: Tr.t("Search again")
            icon: "restart"
            variant: "outline"
            e2e: "bt-settings-scan"
            onClicked: page.scan(true)
        }
    }
    Txt {
        visible: Bt.on && Bt.nearby.length === 0
        text: page.scanning ? Tr.t("Looking for devices in pairing mode.") : Tr.t("No devices found. Put the device in pairing mode and search again.")
        color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
    Repeater {
        model: Bt.on ? Math.min(Bt.nearby.length, 20) : 0
        delegate: ColumnLayout {
            id: near
            required property int index
            readonly property var d: Bt.nearby[index] || ({})
            readonly property string busy: Bt.busyOf(d)
            Layout.fillWidth: true
            spacing: Theme.s1
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s3
                Icon { name: Bt.iconFor(near.d); size: Theme.fontLarge * 1.4; color: Theme.textMuted }
                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 0
                    Txt { text: near.d.name; Layout.fillWidth: true; elide: Text.ElideRight }
                    Txt { text: Bt.typeLabel(near.d) + ", " + Bt.stateText(near.d); role: "small"; color: Theme.textMuted; Layout.fillWidth: true; elide: Text.ElideRight }
                }
                Btn {
                    text: near.busy === "pairing" ? Tr.t("Cancel") : Tr.t("Pair")
                    variant: near.busy === "pairing" ? "outline" : "primary"
                    e2e: "bt-settings-pair:" + near.d.id
                    enabled: near.busy === "" || near.busy === "pairing"
                    onClicked: near.busy === "pairing" ? Bt.device("cancel", near.d, page.done) : Bt.device("pair", near.d, page.done)
                }
            }
            Txt {
                visible: Bt.errorOf(near.d) !== ""
                text: Bt.errorOf(near.d)
                color: Theme.danger; role: "small"
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }
        }
    }
    Txt {
        visible: Bt.on
        text: Tr.t("When you pair, the shell asks you to compare a number or type a code, on its own sheet. A device that asks to pair by itself is never accepted without you.")
        role: "small"; color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    Txt {
        visible: page.status !== ""
        text: page.status
        color: page.statusError ? Theme.danger : Theme.success
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.AlertMessage
        Accessible.name: page.status
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
