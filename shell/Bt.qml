pragma Singleton

import QtQuick
import Quickshell

// Bluetooth, as the daemon reports it (the "bluetooth" event and
// bluetooth.state): the adapter, the devices it knows, the radio's rfkill
// state. The daemon talks to BlueZ over D-Bus; nothing here runs
// bluetoothctl. In the shell UI it also holds the pairing questions
// waiting for the person (the "bluetooth-question" event), shown by
// BluetoothPrompt.qml; Settings never gets them.
Singleton {
    id: bt

    property var state: null
    // Pairing questions waiting, oldest first (the shell UI only).
    property var questions: []

    readonly property bool available: state !== null && state.available === true
    readonly property var adapter: state ? state.adapter : null
    readonly property bool hasAdapter: adapter !== null && adapter !== undefined
    readonly property bool on: hasAdapter && adapter.powered === true
    readonly property bool blocked: state !== null && (state.blocked === true || state.hard_blocked === true)
    readonly property var devices: state ? (state.devices || []) : []
    readonly property var paired: devices.filter(d => d.paired)
    readonly property var nearby: devices.filter(d => !d.paired)
    readonly property var connected: devices.filter(d => d.connected)
    // The name the tile and the panel show: the connected device, or how
    // many are connected.
    readonly property string connectedName: connected.length === 1 ? connected[0].name
                                            : (connected.length > 1 ? Tr.n("%1 device", "%1 devices", connected.length) : "")
    // Why Bluetooth cannot be used, for the person, or "".
    readonly property string problem: {
        if (state === null) return "";
        if (!available) return Tr.t("The Bluetooth service is not running.");
        if (!hasAdapter) return state.radio ? Tr.t("The Bluetooth adapter is off or blocked.") : Tr.t("This computer has no Bluetooth adapter.");
        return "";
    }

    function iconFor(d) {
        switch (d.type) {
        case "audio": return d.icon === "audio-card" ? "speaker" : "headphones";
        case "input": return d.icon === "input-mouse" ? "mouse" : (d.icon === "input-gaming" ? "gamepad" : "keyboard");
        case "phone": return "phone";
        case "computer": return "computer";
        }
        return "device";
    }
    function typeLabel(d) {
        switch (d.type) {
        case "audio": return Tr.t("Audio");
        case "input": return d.icon === "input-mouse" ? Tr.t("Mouse") : (d.icon === "input-gaming" ? Tr.t("Game controller") : Tr.t("Keyboard"));
        case "phone": return Tr.t("Phone");
        case "computer": return Tr.t("Computer");
        }
        return Tr.t("Device");
    }
    // What a device is doing, for its row.
    function stateText(d) {
        const busy = state && state.busy ? state.busy[d.id] : "";
        if (busy === "pairing") return Tr.t("Pairing");
        if (busy === "connecting") return Tr.t("Connecting");
        if (busy === "disconnecting") return Tr.t("Disconnecting");
        if (d.connected) return d.battery >= 0 ? Tr.t("Connected, battery %1%").arg(d.battery) : Tr.t("Connected");
        if (d.paired) return Tr.t("Not connected");
        return d.rssi ? (d.rssi > -60 ? Tr.t("Close by") : (d.rssi > -80 ? Tr.t("In range") : Tr.t("Far"))) : Tr.t("Not paired");
    }
    function errorOf(d) { return state && state.errors ? (state.errors[d.id] || "") : ""; }
    function busyOf(d) { return state && state.busy ? (state.busy[d.id] || "") : ""; }

    function refresh() {
        Bus.call("bluetooth.state", {}, (ok, res) => { if (ok) bt.state = res; });
        if (!App.settings) Bus.call("bluetooth.questions", {}, (ok, res) => { if (ok && Array.isArray(res)) bt.questions = res; });
    }
    // Every change asks the daemon; the state comes back with the answer
    // and the next event. cb(ok, result).
    function act(op, args, cb) {
        Bus.call(op, args || {}, (ok, res) => {
            if (ok && res && res.available !== undefined) bt.state = res;
            if (cb) cb(ok, res);
        });
    }
    function setPower(on, cb) { act("bluetooth.power", { on: on }, cb); }
    function device(op, d, cb) { act("bluetooth." + op, { device: d.id }, cb); }

    Connections {
        target: Bus
        function onEvent(name, data) {
            if (name === "bluetooth") bt.state = data;
            else if (name === "bluetooth-question") bt.questions = bt.questions.filter(q => q.id !== data.id).concat([data]);
            else if (name === "bluetooth-question-done") bt.questions = bt.questions.filter(q => q.id !== data.id);
        }
        function onReadyChanged() { if (Bus.ready) bt.refresh(); }
    }
    Component.onCompleted: if (Bus.ready) bt.refresh()
}
