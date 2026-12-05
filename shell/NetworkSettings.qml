import QtQuick
import QtQuick.Layouts

// Settings, Network: every saved connection (wired, Wi-Fi, VPN and
// WireGuard), with its state and why its last attempt failed; connect or
// disconnect, connect automatically or not, forget; import a VPN file
// (.ovpn, WireGuard .conf) through NetworkManager; and NetworkManager's
// own editor (nm-connection-editor) for everything else: this page is not
// a connection editor. Changes go to the daemon (network.*, the shell UI
// only), which asks NetworkManager over D-Bus; nothing here runs nmcli.
ColumnLayout {
    id: ns
    spacing: Theme.s4

    property string status: ""
    property bool statusError: false
    property string confirmForget: ""   // the connection asking "forget it?"
    property var busy: ({})
    property bool importing: false

    readonly property var conns: Net.connections
    function ofKind(kinds) { return ns.conns.filter(c => kinds.indexOf(c.kind) >= 0); }

    function say(ok, res, good) {
        if (ok) { ns.status = good || ""; ns.statusError = false; }
        else { ns.status = String(res); ns.statusError = true; }
    }
    function setBusy(uuid, on) { const b = Object.assign({}, ns.busy); if (on) b[uuid] = true; else delete b[uuid]; ns.busy = b; }
    function run(op, args, good) {
        ns.status = "";
        if (args.uuid) ns.setBusy(args.uuid, true);
        Net.act(op, args, (ok, res) => { if (args.uuid) ns.setBusy(args.uuid, false); ns.say(ok, res, good); });
    }
    function importFile() {
        ns.status = ""; ns.importing = true;
        Bus.call("network.import", {}, (ok, res) => {
            ns.importing = false;
            if (ok && res.cancelled) return;
            if (ok) {
                ns.say(true, res, res.name ? Tr.t("Imported %1. Its password is asked when it connects.").arg(res.name) : Tr.t("Imported."));
                Net.refresh();
            } else ns.say(false, res);
        });
    }
    function editor(uuid) {
        ns.status = "";
        Bus.call("network.settings", { uuid: uuid || "" }, (ok, res) => {
            if (ok) ns.say(true, res, Tr.t("The network editor is open in its own window."));
            else ns.say(false, res);
        });
    }
    function kindText(c) {
        switch (c.kind) {
        case "wired": return Tr.t("Wired");
        case "wifi": return Tr.t("Wi-Fi");
        case "wireguard": return "WireGuard";
        case "vpn": return c.plugin === "openvpn" ? "OpenVPN" : (c.plugin === "l2tp" ? "L2TP" : Tr.t("VPN (%1)").arg(c.plugin));
        }
        return Tr.t("Other");
    }
    function stateText(c) {
        switch (c.state) {
        case "on": return c.device ? Tr.t("Connected on %1").arg(c.device) : Tr.t("Connected");
        case "connecting": return Tr.t("Connecting");
        case "disconnecting": return Tr.t("Disconnecting");
        }
        return Tr.t("Not connected");
    }

    onVisibleChanged: if (visible) { ns.status = ""; ns.confirmForget = ""; Net.refresh(); }

    Txt { text: Tr.t("Network"); role: "display" }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("Your connections: the cable, Wi-Fi networks you joined, VPNs and WireGuard. Passwords that NetworkManager does not keep are asked in the shell when a connection needs them, and can be remembered in your keyring. To change addresses, certificates or anything else, open the network editor.")
    }
    Txt {
        visible: Net.state !== null && !Net.available
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: Tr.t("NetworkManager does not answer.")
    }
    Txt {
        visible: ns.status !== ""
        text: ns.status
        color: ns.statusError ? Theme.danger : Theme.success
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.AlertMessage
        Accessible.name: ns.status
    }

    NavRow {
        spacing: Theme.s2
        Accessible.name: Tr.t("Add connections")
        Btn { text: ns.importing ? Tr.t("Choosing a file") : Tr.t("Import a VPN file"); icon: "download"; variant: "outline"; e2e: "net-import"; enabled: !ns.importing && Net.available; onClicked: ns.importFile() }
        Btn { text: Tr.t("Open the network editor"); icon: "sliders"; variant: "outline"; e2e: "net-editor"; enabled: Net.state !== null && Net.state.editor !== ""; onClicked: ns.editor("") }
    }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Import reads an OpenVPN file (.ovpn) or a WireGuard file (.conf) and adds the connection for you. New connections of other kinds, and every detail of a connection, are in the network editor.")
    }

    // Wi-Fi and airplane mode.
    RowLayout {
        visible: Net.wifi !== null && Net.wifi !== undefined
        Layout.fillWidth: true
        spacing: Theme.s3
        Txt { text: Tr.t("Wi-Fi"); Layout.fillWidth: true }
        Toggle {
            e2e: "net-settings-wifi"
            label: Tr.t("Wi-Fi")
            enabled: Net.wifi && Net.wifi.hardware
            checked: Net.wifi && Net.wifi.enabled
            onToggled: ns.run("network.wifi.radio", { on: !checked })
        }
    }
    RowLayout {
        visible: Net.state !== null && Net.state.airplane_available === true
        Layout.fillWidth: true
        spacing: Theme.s3
        Txt { text: Tr.t("Airplane mode: every radio off (Wi-Fi, Bluetooth, mobile)"); Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
        Toggle {
            e2e: "net-settings-airplane"
            label: Tr.t("Airplane mode")
            checked: Net.airplane
            onToggled: ns.run("network.airplane", { on: !checked })
        }
    }

    Repeater {
        model: [
            { title: Tr.t("Wired"), kinds: ["wired"] },
            { title: Tr.t("Wi-Fi networks you joined"), kinds: ["wifi"] },
            { title: Tr.t("VPN"), kinds: ["vpn", "wireguard"] },
            { title: Tr.t("Other connections"), kinds: ["other"] }
        ]
        delegate: ColumnLayout {
            id: sec
            required property var modelData
            readonly property var list: ns.ofKind(modelData.kinds)
            visible: list.length > 0 || modelData.kinds[0] === "vpn"
            Layout.fillWidth: true
            spacing: Theme.s2
            Section { title: sec.modelData.title }
            Txt {
                visible: sec.list.length === 0
                text: Tr.t("No VPN connections yet. Import a file, or add one in the network editor.")
                color: Theme.textMuted; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }
            // Index-based: a new state updates the rows in place (the
            // keyboard focus stays where it was).
            Repeater {
                model: sec.list.length
                delegate: Rectangle {
                    id: row
                    required property int index
                    readonly property var modelData: sec.list[index] || ({})
                    readonly property bool on: modelData.state === "on" || modelData.state === "connecting"
                    readonly property bool waiting: !!ns.busy[modelData.uuid] || modelData.state === "connecting" || modelData.state === "disconnecting"
                    Layout.fillWidth: true
                    implicitHeight: rc.implicitHeight + Theme.s3 * 2
                    radius: Theme.radiusMd
                    color: Theme.alpha(Theme.text, 0.04)
                    border.width: 1
                    border.color: row.on ? Theme.accent : Theme.border
                    ColumnLayout {
                        id: rc
                        anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
                        anchors.margins: Theme.s3
                        spacing: Theme.s2
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: Theme.s3
                            Icon { name: row.modelData.kind === "wifi" ? "wifi" : (row.modelData.kind === "wired" ? "network" : "vpn"); size: Theme.fontLarge * 1.4; color: row.on ? Theme.accent : Theme.textMuted }
                            Column {
                                Layout.fillWidth: true
                                Txt { text: row.modelData.name; font.weight: Font.DemiBold; width: parent.width }
                                Txt {
                                    width: parent.width; role: "small"; wrapMode: Text.Wrap; elide: Text.ElideNone
                                    color: row.modelData.error && row.modelData.state === "off" ? Theme.danger : Theme.textMuted
                                    text: ns.kindText(row.modelData) + "  ·  " + ns.stateText(row.modelData)
                                          + (row.modelData.error && row.modelData.state === "off" ? "  ·  " + row.modelData.error : "")
                                }
                            }
                        }
                        // The connection's actions; forgetting asks first.
                        NavFlow {
                            visible: ns.confirmForget !== row.modelData.uuid
                            Layout.fillWidth: true
                            spacing: Theme.s2
                            Accessible.name: Tr.t("Actions for %1").arg(row.modelData.name)
                            Btn {
                                text: row.on ? Tr.t("Disconnect") : Tr.t("Connect")
                                variant: row.on ? "outline" : "primary"
                                e2e: "net-conn-toggle:" + row.modelData.name
                                enabled: !row.waiting
                                onClicked: ns.run(row.on ? "network.disconnect" : "network.connect", { uuid: row.modelData.uuid })
                            }
                            Btn {
                                text: row.modelData.autoconnect ? Tr.t("Connects automatically") : Tr.t("Connects only when asked")
                                icon: row.modelData.autoconnect ? "check" : ""
                                variant: "ghost"
                                checkable: true
                                checked: row.modelData.autoconnect
                                e2e: "net-conn-auto:" + row.modelData.name
                                accessibleName: Tr.t("Connect automatically")
                                enabled: !row.waiting
                                onClicked: ns.run("network.autoconnect", { uuid: row.modelData.uuid, on: !row.modelData.autoconnect })
                            }
                            Btn {
                                text: Tr.t("Edit")
                                icon: "sliders"
                                e2e: "net-conn-edit:" + row.modelData.name
                                visible: Net.state !== null && Net.state.editor === "nm-connection-editor"
                                onClicked: ns.editor(row.modelData.uuid)
                            }
                            Btn {
                                text: Tr.t("Forget")
                                variant: "ghost"
                                e2e: "net-conn-forget:" + row.modelData.name
                                onClicked: { ns.confirmForget = row.modelData.uuid; ns.status = ""; }
                            }
                        }
                        RowLayout {
                            visible: ns.confirmForget === row.modelData.uuid
                            Layout.fillWidth: true
                            spacing: Theme.s2
                            Txt {
                                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                                text: row.modelData.shared ? Tr.t("Forget %1 for everyone on this computer? Its settings and saved password are removed.").arg(row.modelData.name)
                                                           : Tr.t("Forget %1? Its settings and saved password are removed.").arg(row.modelData.name)
                            }
                            NavRow {
                                spacing: Theme.s2
                                Btn { text: Tr.t("Keep"); variant: "outline"; e2e: "net-conn-keep:" + row.modelData.name; onClicked: ns.confirmForget = "" }
                                Btn {
                                    text: Tr.t("Forget"); variant: "danger"; e2e: "net-conn-forget-yes:" + row.modelData.name
                                    onClicked: { const u = row.modelData.uuid; const n = row.modelData.name; ns.confirmForget = ""; ns.run("network.forget", { uuid: u }, Tr.t("%1 was forgotten.").arg(n)); }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
