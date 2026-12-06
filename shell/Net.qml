pragma Singleton

import QtQuick
import Quickshell

// The network, as the daemon reports it (the "network" event and
// network.state): NetworkManager's devices, the Wi-Fi networks in range,
// the saved connections and the VPNs, airplane mode. The daemon talks to
// NetworkManager over D-Bus; nothing here runs nmcli. It also holds the
// secret requests waiting for the person (the "network-secrets" event:
// a VPN or Wi-Fi password, a one time code), shown by SecretDialog.qml.
Singleton {
    id: net

    property var state: null
    // The secret requests waiting, oldest first.
    property var prompts: []

    readonly property bool available: state !== null && state.available === true
    readonly property var wired: state ? (state.wired || []) : []
    readonly property var wifi: state ? state.wifi : null
    readonly property var vpns: state ? (state.vpn || []) : []
    readonly property var connections: state ? (state.connections || []) : []
    readonly property int vpnActive: state ? (state.vpn_active || 0) : 0
    readonly property bool vpnConnecting: vpns.some(v => v.state === "connecting")
    readonly property bool airplane: state !== null && state.airplane === true
    // kind: wired, wifi, vpn, wireguard, other, none (offline); name: the
    // connection that carries the traffic.
    readonly property string kind: {
        if (!state) return "none";
        if (state.primary) return state.primary === "wireguard" ? "vpn" : state.primary;
        if (wired.some(w => w.state === "connected")) return "wired";
        if (wifi && wifi.state === "connected") return "wifi";
        return "none";
    }
    readonly property string name: {
        if (!state) return "";
        if (state.primary_id) return state.primary_id;
        const w = wired.find(x => x.state === "connected");
        if (w) return w.connection;
        return wifi && wifi.active ? wifi.active : "";
    }
    readonly property bool online: kind !== "none"
    // The signal of the Wi-Fi network in use (0 to 100), -1 when none.
    readonly property int wifiSignal: {
        if (!wifi || !wifi.active) return -1;
        const n = (wifi.networks || []).find(x => x.active);
        return n ? n.signal : -1;
    }

    // refresh reads the state again now.
    function refresh() {
        Bus.call("network.state", {}, (ok, res) => {
            if (!ok) return;
            net.state = res.state;
            net.prompts = res.prompts || [];
        });
    }
    // Every change asks the daemon; the state comes back with the answer
    // and with the next event. cb(ok, result).
    function act(op, args, cb) {
        Bus.call(op, args || {}, (ok, res) => {
            if (ok && res && res.available !== undefined) net.state = res;
            if (cb) cb(ok, res);
        });
    }

    Connections {
        target: Bus
        function onEvent(name, data) {
            if (name === "network") net.state = data;
            else if (name === "network-secrets") net.prompts = net.prompts.filter(p => p.id !== data.id).concat([data]);
            else if (name === "network-secrets-done") net.prompts = net.prompts.filter(p => p.id !== data.id);
        }
        function onReadyChanged() { if (Bus.ready) net.refresh(); }
    }
    Component.onCompleted: if (Bus.ready) net.refresh()
}
