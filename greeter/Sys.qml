pragma Singleton

import QtQuick
import Quickshell
import Quickshell.Io
import Quickshell.Services.UPower
import "logic.js" as L

// What the login screen reads from the system: the people who can log in,
// the installed sessions, the greeter's configuration and memory, the
// network, the battery, the keyboard layout and Caps Lock. And the few
// things it does to the system: power actions and switching the layout.
// Paths can be moved for the tests (BASALT_GREETER_ROOT and friends); the
// greeter's launcher never sets them.
Singleton {
    id: sys

    readonly property string root: Quickshell.env("BASALT_GREETER_ROOT") || ""
    readonly property string stateDir: Quickshell.env("BASALT_GREETER_STATE") || "/var/cache/basalt-greeter"
    readonly property string runDir: Quickshell.env("BASALT_GREETER_RUN") || "/run/basalt-greeter"
    readonly property string sessionsDir: root + "/usr/share/wayland-sessions"
    readonly property string avatarDir: root + "/var/lib/AccountsService/icons"

    // readFile: the whole file, or "" when it cannot be read.
    function readFile(path) {
        const fv = Qt.createQmlObject('import Quickshell.Io; FileView { blockLoading: true; printErrors: false }', sys, "readFile");
        fv.path = path;
        const t = fv.text() || "";
        fv.destroy();
        return t;
    }

    // ------------------------------------------------------------ configuration
    // /etc/basalt/greeter.conf: THEME, MODE, HIDE_USERS (comma separated),
    // DEFAULT_SESSION (a file name in wayland-sessions).
    readonly property var conf: L.parseKeyValue(readFile(root + "/etc/basalt/greeter.conf"))
    readonly property string osName: L.parseKeyValue(readFile(root + "/etc/os-release")).NAME || "Basalt OS"

    // ------------------------------------------------------------ memory
    property var state: L.parseState(readFile(stateDir + "/state.json"))
    FileView {
        id: stateFile
        path: sys.stateDir + "/state.json"
        printErrors: false
    }
    function saveState(s) {
        sys.state = L.parseState(JSON.stringify(s));
        stateFile.setText(L.serializeState(sys.state));
    }

    // ------------------------------------------------------------ people
    readonly property var users: L.parsePasswd(readFile(root + "/etc/passwd"),
                                               L.parseLoginDefs(readFile(root + "/etc/login.defs")),
                                               (conf.HIDE_USERS || "").split(",").map(s => s.trim()).filter(s => s !== ""))
    function avatar(name) { return "file://" + avatarDir + "/" + name; }

    // ------------------------------------------------------------ sessions
    property var sessions: []
    Process {
        id: sessionsProc
        // One read of every sessions file: a NUL and the file name before
        // each file's text.
        command: ["/bin/sh", "-c", 'for f in "$1"/*.desktop; do [ -f "$f" ] || continue; printf "\\001%s\\n" "${f##*/}"; cat "$f"; done', "sh", sys.sessionsDir]
        running: true
        stdout: StdioCollector {
            onStreamFinished: {
                const list = [];
                for (const chunk of text.split("\u0001")) {
                    const nl = chunk.indexOf("\n");
                    if (nl <= 0) continue;
                    const file = chunk.slice(0, nl);
                    const s = L.makeSession(file, L.parseDesktopEntry(chunk.slice(nl + 1), I18n.lang));
                    if (s) list.push(s);
                }
                sys.sessions = L.sortSessions(list);
            }
        }
    }

    // ------------------------------------------------------------ network
    property var net: ({ kind: "none", name: "" })
    Process {
        id: netProc
        command: ["nmcli", "-t", "-f", "TYPE,STATE,CONNECTION", "device"]
        stdout: StdioCollector { onStreamFinished: sys.net = L.parseNmcli(text) }
    }
    Timer { interval: 10000; running: true; repeat: true; triggeredOnStart: true; onTriggered: netProc.running = true }

    // ------------------------------------------------------------ battery
    readonly property var battery: UPower.displayDevice
    readonly property bool hasBattery: battery !== null && battery.isLaptopBattery
    readonly property int batteryPercent: hasBattery ? Math.round(battery.percentage * (battery.percentage <= 1 ? 100 : 1)) : 0
    readonly property bool charging: hasBattery && (battery.state === UPowerDeviceState.Charging || battery.state === UPowerDeviceState.FullyCharged)

    // ------------------------------------------------------------ keyboard
    readonly property string layoutCodes: Quickshell.env("XKB_DEFAULT_LAYOUT") || ""
    property var inputs: ({ names: [], codes: [], active: 0 })
    readonly property string layout: L.layoutCode(inputs)
    readonly property string layoutName: inputs.names[inputs.active] || layout
    readonly property bool canSwitchLayout: inputs.names.length > 1
    Process {
        id: inputsProc
        command: ["swaymsg", "-t", "get_inputs", "-r"]
        running: true
        stdout: StdioCollector { onStreamFinished: sys.inputs = L.parseInputs(text, sys.layoutCodes) }
    }
    Process {
        id: switchProc
        command: ["swaymsg", "input", "type:keyboard", "xkb_switch_layout", "next"]
        onExited: inputsProc.running = true
    }
    function nextLayout() { if (canSwitchLayout) switchProc.running = true; }

    // Caps Lock: the keyboards' LEDs when the kernel has them, else a
    // guess from the typed letters (Login.capsGuess).
    property var capsLed: null
    Process {
        id: capsProc
        command: ["/bin/sh", "-c", "cat /sys/class/leds/*::capslock/brightness 2>/dev/null; true"]
        stdout: StdioCollector { onStreamFinished: sys.capsLed = L.capsFromLeds(text) }
    }
    function checkCaps() { if (!capsProc.running) capsProc.running = true; }

    // ------------------------------------------------------------ displays
    // The layout an administrator kept in Settings, Displays for exactly
    // the monitors connected (/var/lib/basalt-greeter/displays.json,
    // L.layoutPlan): the arrangement, modes, scales, and the display that
    // shows the login card. Without one, a readable scale for each display
    // sway started at 1 (L.scaleCommand: the shell's default rule, from the
    // EDID's physical size), so the login screen of a high density laptop
    // panel is not tiny. Applied when the greeter starts and whenever the
    // set of monitors changes; nothing is written.
    readonly property string layoutPath: Quickshell.env("BASALT_GREETER_LAYOUTS") || (root + "/var/lib/basalt-greeter/displays.json")
    // The output the layout names for the login card ("" without one).
    property string layoutMain: ""
    // The connected outputs, as a set: a change re-reads and re-applies.
    readonly property string outputSet: Array.prototype.map.call(Quickshell.screens, s => s.name).sort().join(",")
    onOutputSetChanged: displaysTimer.restart()
    Timer { id: displaysTimer; interval: 400; onTriggered: { if (!edidProc.running) edidProc.running = true; } }
    Process {
        id: edidProc
        command: ["/bin/sh", "-c",
            'for f in "$1"/card*-*/edid; do d=${f%/edid}; [ "$(cat "$d/status" 2>/dev/null)" = connected ] || continue; ' +
            'printf "%s " "${d##*/}"; od -An -tu1 -v -N 128 "$f" | tr -s " \\n" "  "; echo; done; true',
            "sh", sys.root + "/sys/class/drm"]
        running: true
        stdout: StdioCollector { onStreamFinished: { sys.edids = L.parseEdids(text); lidProc.running = true; } }
    }
    property var edids: ({})
    // The laptop's lid (/proc/acpi/button/lid): a built-in panel behind a
    // closed lid is dark, so the login card goes to another display. Read
    // with the displays, and every few seconds: a lid closed while the
    // login screen shows moves the card.
    property bool lidClosed: false
    property bool lidKnown: false
    Process {
        id: lidProc
        command: ["/bin/sh", "-c", 'cat "$1"/*/state 2>/dev/null; true', "sh", sys.root + "/proc/acpi/button/lid"]
        stdout: StdioCollector {
            onStreamFinished: {
                const closed = L.parseLid(text);
                const changed = sys.lidKnown && closed !== sys.lidClosed;
                sys.lidClosed = closed;
                sys.lidKnown = true;
                if (sys.lidPolling) { sys.lidPolling = false; if (changed) displaysTimer.restart(); return; }
                outputsProc.running = true;
            }
        }
    }
    property bool lidPolling: false
    Timer {
        interval: 3000; repeat: true; running: true
        onTriggered: if (!lidProc.running && !edidProc.running && !outputsProc.running) { sys.lidPolling = true; lidProc.running = true; }
    }
    // Connectors a lab treats as built-in panels (its virtual outputs have
    // no eDP name; the same variable as the shell's daemon); empty on a
    // real system.
    readonly property var internalNames: (Quickshell.env("BASALT_SHELL_INTERNAL_OUTPUT") || "").split(",").filter(x => x !== "")
    Process {
        id: outputsProc
        command: ["swaymsg", "-t", "get_outputs", "-r"]
        stdout: StdioCollector {
            onStreamFinished: {
                const plan = L.layoutPlan(text, sys.readFile(sys.layoutPath));
                if (plan) {
                    // The kept layout's main display, unless it is a panel
                    // behind a closed lid (L.cardOutput); the outputs are
                    // read again once the layout is on, so the choice
                    // sees the displays as the layout leaves them.
                    sys.layoutMain = plan.main;
                    scaleProc.command = ["swaymsg", plan.command];
                    scaleProc.running = true;
                    cardProc.running = true;
                    return;
                }
                sys.layoutMain = "";
                const cmd = L.scaleCommand(text, sys.edids);
                if (cmd !== "") { scaleProc.command = ["swaymsg", cmd]; scaleProc.running = true; }
                sys.placeCard(text);
            }
        }
    }
    Process { id: scaleProc }
    // The outputs after the kept layout is applied, for the card.
    Process {
        id: cardProc
        command: ["/bin/sh", "-c", "sleep 0.3; swaymsg -t get_outputs -r"]
        stdout: StdioCollector { onStreamFinished: sys.placeCard(text) }
    }
    // The login card goes to the main display (the pointer moving to
    // another display still takes it along); the keyboard and the pointer
    // go with it.
    function placeCard(outputsJson) {
        const main = L.cardOutput(sys.layoutMain, outputsJson, sys.edids, sys.lidClosed, sys.internalNames);
        if (main === "") return;
        G.activeScreen = main;
        focusProc.command = ["swaymsg", "focus output " + main];
        focusProc.running = true;
    }
    Process { id: focusProc }

    // ------------------------------------------------------------ power
    Process { id: powerProc }
    function power(action) {
        const verb = { suspend: "suspend", restart: "reboot", poweroff: "poweroff" }[action];
        if (!verb) return;
        powerProc.command = ["systemctl", verb];
        powerProc.running = true;
    }

    // ------------------------------------------------------------ ready
    // The launcher waits for this file: a greeter that never gets here
    // (broken QML, no GPU at all) is replaced by the text login.
    FileView { id: readyFile; path: sys.runDir + "/ready"; printErrors: false }
    function markReady() { readyFile.setText("ready\n"); }
}
