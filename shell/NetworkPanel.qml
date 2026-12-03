import QtQuick
import QtQuick.Layouts

// The network, in the spirit of GNOME's quick settings: the cable, Wi-Fi
// (on or off, the networks in range, joining one with its password), every
// VPN and WireGuard connection with a switch, what each one is doing and
// why the last attempt failed, and airplane mode. Shown in the panel's
// network popover and under quick settings' network tile. Every change
// asks the daemon (network.*, the shell UI only), which asks
// NetworkManager; a switch shows what NetworkManager says, never what was
// only asked. A password typed here goes to the daemon, then to
// NetworkManager, nowhere else. When a VPN needs a password or a code it
// does not hold, the shell's own dialog asks for it (SecretDialog.qml).
ColumnLayout {
    id: np
    spacing: Theme.s2

    // Compact: under quick settings' tiles (no title, no airplane mode).
    property bool compact: false
    property string error: ""
    property string info: ""
    property string asking: ""          // the network asking for its password
    property string joining: ""         // the network being joined
    property var busy: ({})             // uuid -> true while a switch waits

    readonly property var st: Net.state
    readonly property var wifi: Net.wifi
    readonly property bool hasWifi: wifi !== null && wifi !== undefined && wifi.device !== ""
    readonly property var networks: hasWifi && wifi.networks ? wifi.networks.slice(0, 8) : []

    function reset() { np.error = ""; np.info = ""; np.asking = ""; pw.text = ""; }
    function setBusy(uuid, on) { const b = Object.assign({}, np.busy); if (on) b[uuid] = true; else delete b[uuid]; np.busy = b; }
    function done(ok, res) { if (!ok) np.error = String(res); }

    function toggleConn(c, on) {
        np.error = ""; np.info = "";
        np.setBusy(c.uuid, true);
        Net.act(on ? "network.connect" : "network.disconnect", { uuid: c.uuid }, (ok, res) => { np.setBusy(c.uuid, false); np.done(ok, res); });
    }
    function wiredConn(w) {
        if (w.uuid) return { uuid: w.uuid };
        const c = Net.connections.find(x => x.kind === "wired");
        return c ? { uuid: c.uuid } : null;
    }
    function pick(n) {
        np.error = ""; np.info = "";
        if (n.active) return;
        if (n.enterprise || n.security === "wep") { np.error = Tr.t("%1 uses a company login (802.1X) or WEP: join it in the network settings.").arg(n.ssid); return; }
        if (n.secure && !n.known) {
            np.asking = n.ssid;
            pw.text = "";
            Qt.callLater(pw.focusInput);
            return;
        }
        np.join(n.ssid, "");
    }
    function join(ssid, password) {
        np.joining = ssid;
        np.error = ""; np.info = "";
        Net.act("network.wifi.connect", { ssid: ssid, password: password }, (ok, res) => {
            np.joining = "";
            if (ok) { np.asking = ""; pw.text = ""; np.info = Tr.t("Connecting to %1").arg(ssid); }
            else np.error = String(res);
        });
    }
    function openSettings() {
        Ui.network = false; Ui.quickSettings = false;
        Ui.open("settings", "network");
    }

    function vpnSub(v) {
        if (np.busy[v.uuid] && v.state === "off") return Tr.t("Asking NetworkManager");
        switch (v.state) {
        case "on": return Tr.t("Connected");
        case "connecting": return Tr.t("Connecting");
        case "disconnecting": return Tr.t("Disconnecting");
        }
        return v.error ? v.error : (v.kind === "wireguard" ? "WireGuard" : (v.plugin === "openvpn" ? "OpenVPN" : (v.plugin === "l2tp" ? "L2TP" : (v.plugin || Tr.t("VPN")))));
    }
    function wiredSub(w) {
        switch (w.state) {
        case "connected": return w.speed > 0 ? Tr.t("Connected, %1").arg(w.speed >= 1000 ? Tr.t("%1 Gb/s").arg(w.speed / 1000) : Tr.t("%1 Mb/s").arg(w.speed)) : Tr.t("Connected");
        case "connecting": return Tr.t("Connecting");
        case "unavailable": return Tr.t("Cable unplugged");
        case "unmanaged": return Tr.t("Not managed by NetworkManager");
        }
        return Tr.t("Disconnected");
    }

    // ---- Title and airplane mode --------------------------------------
    RowLayout {
        visible: !np.compact
        Layout.fillWidth: true
        spacing: Theme.s2
        Txt { text: Tr.t("Network"); role: "large"; font.weight: Font.DemiBold; Layout.fillWidth: true }
        Icon { visible: np.st && np.st.airplane_available; name: "airplane"; size: Theme.fontSize * 1.3; color: Theme.textMuted }
        Txt { visible: np.st && np.st.airplane_available; text: Tr.t("Airplane mode"); role: "small"; color: Theme.textMuted }
        Toggle {
            visible: np.st && np.st.airplane_available
            e2e: "net-airplane"
            label: Tr.t("Airplane mode")
            checked: Net.airplane
            onToggled: Net.act("network.airplane", { on: !checked }, np.done)
        }
    }
    Txt {
        visible: Net.state !== null && !Net.available
        text: Tr.t("NetworkManager does not answer.")
        color: Theme.warning; role: "small"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    // ---- Wired --------------------------------------------------------
    // The lists are index-based: a new state from NetworkManager updates
    // the rows in place instead of rebuilding them, so the keyboard focus
    // stays on the row it was on.
    Repeater {
        model: Net.wired.length
        delegate: RowLayout {
            id: wr
            required property int index
            readonly property var modelData: Net.wired[index] || ({})
            Layout.fillWidth: true
            spacing: Theme.s2
            Icon { name: "network"; size: Theme.fontLarge * 1.3; color: wr.modelData.state === "connected" ? Theme.text : Theme.textMuted }
            Column {
                Layout.fillWidth: true
                Txt { text: Net.wired.length > 1 ? Tr.t("Wired (%1)").arg(wr.modelData.device) : Tr.t("Wired"); width: parent.width; font.weight: Font.DemiBold }
                Txt { text: np.wiredSub(wr.modelData); role: "small"; color: Theme.textMuted; width: parent.width }
            }
            Toggle {
                e2e: "net-wired-" + wr.index
                label: Tr.t("Wired")
                visible: wr.modelData.state !== "unmanaged"
                enabled: wr.modelData.state !== "unavailable" && np.wiredConn(wr.modelData) !== null
                checked: wr.modelData.state === "connected" || wr.modelData.state === "connecting"
                busy: !!np.busy[(np.wiredConn(wr.modelData) || {}).uuid]
                onToggled: { const c = np.wiredConn(wr.modelData); if (c) np.toggleConn(c, !checked); }
            }
        }
    }

    // ---- Wi-Fi --------------------------------------------------------
    RowLayout {
        visible: np.hasWifi
        Layout.fillWidth: true
        spacing: Theme.s2
        Icon { name: "wifi"; size: Theme.fontLarge * 1.3; color: np.hasWifi && np.wifi.enabled ? Theme.text : Theme.textMuted }
        Column {
            Layout.fillWidth: true
            Txt { text: Tr.t("Wi-Fi"); font.weight: Font.DemiBold; width: parent.width }
            Txt {
                width: parent.width; role: "small"; color: Theme.textMuted
                text: !np.hasWifi ? "" : (!np.wifi.hardware ? Tr.t("Turned off by the computer's switch")
                      : (!np.wifi.enabled ? Tr.t("Off") : (np.wifi.active ? np.wifi.active : Tr.t("Not connected"))))
            }
        }
        Btn {
            visible: np.hasWifi && np.wifi.enabled
            icon: "restart"
            e2e: "net-wifi-rescan"
            accessibleName: Tr.t("Search again")
            onClicked: Net.act("network.wifi.scan", {}, np.done)
        }
        Toggle {
            e2e: "net-wifi"
            label: Tr.t("Wi-Fi")
            enabled: np.hasWifi && np.wifi.hardware
            checked: np.hasWifi && np.wifi.enabled
            onToggled: Net.act("network.wifi.radio", { on: !checked }, np.done)
        }
    }
    Txt {
        visible: np.hasWifi && np.wifi.enabled && np.networks.length === 0
        text: Tr.t("Searching for networks")
        role: "small"; color: Theme.textMuted
        Layout.fillWidth: true
    }
    NavColumn {
        id: list
        visible: np.networks.length > 0
        Layout.fillWidth: true
        spacing: 2
        Accessible.name: Tr.t("Wi-Fi networks")
        Repeater {
            model: np.networks.length
            delegate: Pressable {
                id: row
                required property int index
                readonly property var modelData: np.networks[index] || ({})
                width: list.width
                implicitHeight: Theme.fontSize * 3.2
                radius: Theme.radiusMd
                color: modelData.active ? Theme.alpha(Theme.accent, 0.18) : (hovered ? Theme.hover : "transparent")
                e2e: "net-wifi-net:" + modelData.ssid
                accessibleName: modelData.ssid
                accessibleDescription: netSub.text
                onClicked: np.pick(modelData)
                Icon {
                    id: netIcon
                    name: "wifi"
                    size: Theme.fontLarge * 1.2
                    color: Theme.text
                    opacity: row.modelData.signal >= 50 ? 1 : 0.55
                    anchors.left: parent.left; anchors.leftMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                }
                Column {
                    anchors.left: netIcon.right; anchors.leftMargin: Theme.s2
                    anchors.right: lockIcon.left; anchors.rightMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                    Txt { text: row.modelData.ssid; width: parent.width; font.weight: row.modelData.active ? Font.DemiBold : Font.Normal }
                    Txt {
                        id: netSub
                        width: parent.width
                        role: "small"; color: Theme.textMuted
                        text: np.joining === row.modelData.ssid ? Tr.t("Connecting")
                              : (row.modelData.active ? Tr.t("Connected")
                              : (row.modelData.known ? Tr.t("Saved") : (row.modelData.secure ? Tr.t("Needs a password") : Tr.t("Open network"))))
                    }
                }
                Icon {
                    id: lockIcon
                    name: row.modelData.active ? "check" : "lock"
                    visible: row.modelData.active || row.modelData.secure
                    size: Theme.fontSize * 1.2
                    color: Theme.textMuted
                    anchors.right: parent.right; anchors.rightMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                }
            }
        }
    }
    // The password of the network the person picked.
    ColumnLayout {
        visible: np.asking !== ""
        Layout.fillWidth: true
        spacing: Theme.s2
        Txt { text: Tr.t("Password for %1").arg(np.asking); role: "small"; Layout.fillWidth: true }
        Field {
            id: pw
            Layout.fillWidth: true
            e2e: "net-wifi-password"
            icon: "key"
            placeholder: Tr.t("Password")
            accessibleName: Tr.t("Password for %1").arg(np.asking)
            input.echoMode: TextInput.Password
            input.inputMethodHints: Qt.ImhSensitiveData | Qt.ImhNoPredictiveText | Qt.ImhHiddenText
            onAccepted: if (pw.text !== "" && np.joining === "") np.join(np.asking, pw.text)
            onEscapePressed: { np.asking = ""; pw.text = ""; }
        }
        RowLayout {
            Layout.fillWidth: true
            Item { Layout.fillWidth: true }
            Btn { text: Tr.t("Cancel"); e2e: "net-wifi-cancel"; onClicked: { np.asking = ""; pw.text = ""; } }
            Btn {
                text: Tr.t("Connect"); variant: "primary"; e2e: "net-wifi-connect"
                enabled: pw.text !== "" && np.joining === ""
                onClicked: np.join(np.asking, pw.text)
            }
        }
    }

    // ---- VPN ------------------------------------------------------------
    RowLayout {
        visible: Net.available
        Layout.fillWidth: true
        Layout.topMargin: Theme.s1
        spacing: Theme.s2
        Icon { name: "vpn"; size: Theme.fontLarge * 1.3; color: Net.vpnActive > 0 ? Theme.accent : Theme.textMuted }
        Txt { text: Tr.t("VPN"); font.weight: Font.DemiBold; Layout.fillWidth: true }
        Txt { visible: Net.vpnActive > 0; text: Tr.n("%1 on", "%1 on", Net.vpnActive); role: "small"; color: Theme.accent }
    }
    Txt {
        visible: Net.available && Net.vpns.length === 0
        text: Tr.t("No VPN connections. Import one in Settings, Network.")
        role: "small"; color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
    NavColumn {
        id: vpnList
        visible: Net.vpns.length > 0
        Layout.fillWidth: true
        spacing: 2
        Accessible.name: Tr.t("VPN connections")
        Repeater {
            model: Net.vpns.length
            // The whole row is the switch (one Tab stop in the list; Space
            // or Return turns it on or off).
            delegate: Pressable {
                id: vr
                required property int index
                readonly property var modelData: Net.vpns[index] || ({})
                readonly property bool on: modelData.state === "on" || modelData.state === "connecting"
                readonly property bool waiting: !!np.busy[modelData.uuid] || modelData.state === "connecting" || modelData.state === "disconnecting"
                width: vpnList.width
                implicitHeight: Math.max(Theme.fontSize * 3.2, vcol.implicitHeight + Theme.s2)
                radius: Theme.radiusMd
                color: modelData.state === "on" ? Theme.alpha(Theme.accent, 0.14) : (hovered ? Theme.hover : "transparent")
                e2e: "net-vpn-" + index
                navKey: "net-vpn:" + modelData.uuid
                accessibleRole: Accessible.CheckBox
                accessibleName: modelData.name
                accessibleDescription: np.vpnSub(modelData)
                checkable: true
                checked: on
                onClicked: if (!waiting) np.toggleConn(modelData, !on)
                Column {
                    id: vcol
                    anchors.left: parent.left; anchors.leftMargin: Theme.s2
                    anchors.right: vtoggle.left; anchors.rightMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                    Txt { text: vr.modelData.name; width: parent.width; font.weight: vr.modelData.state === "on" ? Font.DemiBold : Font.Normal }
                    Txt {
                        width: parent.width
                        role: "small"
                        color: vr.modelData.state === "off" && vr.modelData.error ? Theme.danger : Theme.textMuted
                        text: np.vpnSub(vr.modelData)
                        wrapMode: Text.Wrap; elide: Text.ElideNone
                    }
                }
                Toggle {
                    id: vtoggle
                    focusable: false
                    anchors.right: parent.right; anchors.rightMargin: Theme.s2
                    anchors.verticalCenter: parent.verticalCenter
                    label: vr.modelData.name
                    checked: vr.on
                    busy: vr.waiting
                    onToggled: if (!vr.waiting) np.toggleConn(vr.modelData, !vr.on)
                }
            }
        }
    }

    Txt {
        visible: np.error !== "" || np.info !== ""
        text: np.error !== "" ? np.error : np.info
        color: np.error !== "" ? Theme.danger : Theme.textMuted
        role: "small"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.StaticText
        Accessible.name: text
    }

    Btn {
        text: Tr.t("Network settings"); icon: "sliders"; variant: "outline"; e2e: "net-settings"
        onClicked: np.openSettings()
    }
}
