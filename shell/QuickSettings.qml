import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Wayland
import Quickshell.Io
import Quickshell.Services.Pipewire
import Quickshell.Services.UPower

// Quick settings: light/dark, theme, motion, spoken answers, volume,
// brightness, network (the Wi-Fi list opens under the tiles), battery and
// a door to the full settings page. Changes made
// here are the person's own, so they apply at once (audited as "ui").
// Keyboard: it takes the keyboard while open; Tab moves between the
// tiles, the themes, the volume and the buttons at the bottom; arrows
// move inside each; Escape closes it and returns to where it was opened.
PanelWindow {
    id: win
    // Hangs from the panel: on the display whose panel was clicked, else
    // the focused display when it has a panel, else under the panel of
    // another display (Ui.anchorScreen).
    screen: Ui.screenNamed(Ui.anchorScreen)
    Component.onCompleted: Ui.registerSurface("quicksettings", win, card)
    visible: Ui.quickSettings || card.opacity > 0
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Normal
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-quicksettings"
    WlrLayershell.keyboardFocus: Ui.quickSettings && !Ui.modal ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    readonly property var st: Bus.themeState
    readonly property var sink: Pipewire.defaultAudioSink
    PwObjectTracker { objects: win.sink ? [win.sink] : [] }

    // The person's voice and assistant settings, read when the panel
    // opens and kept current by the daemon's "voice-settings" event; the
    // spoken answers tile saves through the same path as the Settings
    // page (Bus.saveVoiceSettings, voice.settings.set).
    property var voiceInfo: null
    property string tileError: ""
    readonly property bool spoken: voiceInfo !== null && voiceInfo.prefs.spoken !== "no"
    function loadVoice() {
        Bus.call("voice.settings", {}, (ok, res) => { if (ok) { win.voiceInfo = res; win.tileError = ""; } });
    }
    function setSpoken(on) {
        if (!win.voiceInfo) return;
        Bus.saveVoiceSettings(win.voiceInfo.prefs, { spoken: on ? "yes" : "no" }, (ok, res) => {
            if (ok) { win.voiceInfo = res; win.tileError = ""; }
            else win.tileError = res;
        });
    }
    // The Wi-Fi list under the tiles (the network tile opens and closes it).
    property bool netOpen: false
    function toggleNet() {
        win.netOpen = !win.netOpen;
        win.btOpen = false;
        if (win.netOpen) { wifi.reset(); wifi.load(false); }
    }
    // The paired Bluetooth devices under the tiles (the Bluetooth tile's
    // arrow, Menu key or right click), built only while shown.
    property bool btOpen: false
    function toggleBt() {
        win.btOpen = !win.btOpen;
        win.netOpen = false;
        if (win.btOpen) Bt.refresh();
    }
    Connections {
        target: Ui
        function onQuickSettingsChanged() {
            if (!Ui.quickSettings) { win.netOpen = false; win.btOpen = false; return; }
            win.readBrightness();
            win.loadVoice();
            Qt.callLater(win.focusFirst);
        }
    }
    function focusFirst() {
        Nav.initial(col, Ui.focusKey);
        Ui.focusKey = "";
    }
    Connections {
        target: Bus
        function onVoiceSettings(data) { win.voiceInfo = data; }
    }

    // Screen brightness (bin/basalt-brightness, brightnessctl): -1 when
    // the computer has no backlight (a desktop monitor, a VM), and the
    // slider is hidden. Moving it sends at most one change every 80 ms.
    property int brightness: -1
    function readBrightness() { if (!brightGet.running) brightGet.running = true; }
    Process {
        id: brightGet
        command: ["basalt-brightness", "get"]
        stdout: StdioCollector {
            onStreamFinished: {
                const v = parseInt(text.trim(), 10);
                win.brightness = isNaN(v) ? -1 : v;
            }
        }
    }
    property int brightWanted: -1
    Process { id: brightSet }
    Timer {
        id: brightTimer
        interval: 80
        onTriggered: {
            if (win.brightWanted < 0) return;
            if (brightSet.running) { brightTimer.restart(); return; }
            brightSet.command = ["basalt-brightness", "set", win.brightWanted + "%"];
            brightSet.running = true;
            win.brightWanted = -1;
        }
    }
    function setBrightness(v) {
        win.brightness = Math.max(1, Math.min(100, Math.round(v)));
        win.brightWanted = win.brightness;
        if (!brightTimer.running) brightTimer.start();
    }

    MouseArea { anchors.fill: parent; onClicked: Ui.quickSettings = false }

    // 8 px from the panel's edge and the side (the layer starts after the
    // panel's exclusive zone).
    // 400 px like the drawer: two tiles of about 180 px hold "Spoken
    // answers" or "Ask the system" without eliding.
    Surface {
        id: card
        width: Math.min(400, parent.width - Theme.popoverGap * 2)
        height: col.implicitHeight + Theme.s4 * 2
        anchors.right: parent.right
        anchors.rightMargin: Theme.popoverGap
        y: (Theme.panelPosition === "bottom" ? parent.height - height - Theme.popoverGap : Theme.popoverGap) + (Ui.quickSettings ? 0 : (Theme.panelPosition === "bottom" ? Theme.s4 : -Theme.s4))
        opacity: Ui.quickSettings ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on y { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        MouseArea { anchors.fill: parent }
        Keys.onEscapePressed: Ui.dismiss()

        ColumnLayout {
            id: col
            anchors.fill: parent
            anchors.margins: Theme.s4
            spacing: Theme.s3
            Accessible.role: Accessible.Pane
            Accessible.name: Tr.t("Quick settings")

            // Tiles: one Tab stop, arrows move across the grid.
            GridLayout {
                id: tiles
                columns: 2
                Layout.fillWidth: true
                rowSpacing: Theme.s2
                columnSpacing: Theme.s2
                property bool navRoving: true
                property Item tabStop: null
                Keys.onPressed: e => Nav.groupKey(tiles, e, "grid", tiles.columns, false, false)
                Tile {
                    e2e: "quick-mode"
                    icon: Theme.dark ? "moon" : "sun"
                    label: Theme.dark ? Tr.t("Dark") : Tr.t("Light")
                    sub: Tr.t("Appearance")
                    on: Theme.dark
                    onClicked: Bus.act("theme.switch", { mode: "toggle" })
                }
                Tile {
                    e2e: "quick-motion"
                    icon: "motion"
                    label: Theme.animate ? Tr.t("Animations on") : Tr.t("Reduced motion")
                    sub: win.st && win.st.settings.motion === "auto" ? (win.st.hardware.weak ? Tr.t("Auto (weak GPU)") : Tr.t("Auto")) : Tr.t("Manual")
                    on: Theme.animate
                    onClicked: Bus.act("motion.set", { motion: Theme.animate ? "reduced" : "full" })
                }
                Tile {
                    e2e: "quick-network"
                    toggle: false
                    icon: "network"
                    label: Net.online ? (Net.name || Net.kind) : Tr.t("Offline")
                    sub: Net.online ? (Net.kind === "wifi" ? Tr.t("Wi-Fi") : Tr.t("Wired")) : Tr.t("Network")
                    on: Net.online
                    checkable: true
                    checked: win.netOpen
                    onClicked: win.toggleNet()
                }
                Tile {
                    // Bluetooth: a click turns it on or off; the arrow (or
                    // Menu, Shift+F10, a right click) shows the paired
                    // devices under the tiles.
                    visible: Bt.hasAdapter || (Bt.state !== null && Bt.state.radio === true)
                    e2e: "quick-bluetooth"
                    icon: Bt.on ? "bluetooth" : "bluetooth-off"
                    label: Tr.t("Bluetooth")
                    sub: Bt.problem !== "" ? Tr.t("Unavailable") : (!Bt.on ? Tr.t("Off") : (Bt.connectedName !== "" ? Bt.connectedName : Tr.t("On")))
                    on: Bt.on
                    more: true
                    moreOpen: win.btOpen
                    accessibleDescription: sub + ". " + Tr.t("Menu key: the paired devices")
                    onClicked: Bt.setPower(!Bt.on, (ok, res) => { win.tileError = ok ? "" : String(res); })
                    onMoreClicked: win.toggleBt()
                }
                Tile {
                    // The touchpad, on laptops: on or off. Turned off with
                    // no mouse, the daemon says how to come back (this tile
                    // under Super+S, the touchpad key).
                    visible: Bus.pointer.touchpad
                    e2e: "quick-touchpad"
                    icon: "touchpad"
                    label: Tr.t("Touchpad")
                    sub: Bus.pointer.touchpad_on ? Tr.t("On") : Tr.t("Off")
                    on: Bus.pointer.touchpad_on
                    onClicked: Bus.call("pointer.touchpad", { op: "toggle" }, (ok, res) => {
                        if (ok && res) Bus.pointer = { touchpad: res.touchpads > 0, touchpad_on: res.touchpad_on };
                        else if (!ok) win.tileError = String(res);
                    })
                }
                Tile {
                    // Spoken answers: off means answers are only shown and
                    // nothing is synthesized; push to talk keeps working.
                    visible: win.voiceInfo !== null
                    icon: win.spoken ? "volume" : "mute"
                    label: Tr.t("Spoken answers")
                    sub: win.spoken ? Tr.t("On") : Tr.t("Off")
                    on: win.spoken
                    e2e: "quick-spoken-answers"
                    onClicked: win.setSpoken(!win.spoken)
                }
                Tile {
                    e2e: "quick-ask"
                    icon: "spark"
                    label: Tr.t("Ask the system")
                    sub: Bus.translatorAvailable ? Tr.t("Local model") : Tr.t("Commands")
                    on: false
                    toggle: false
                    onClicked: Ui.openFrom("commandbar", "", "quicksettings", "quick-ask")
                }
            }

            WifiList {
                id: wifi
                visible: win.netOpen
                Layout.fillWidth: true
            }
            Loader {
                active: win.btOpen
                visible: active
                Layout.fillWidth: true
                sourceComponent: BluetoothPanel { compact: true }
            }

            Txt {
                visible: win.tileError !== ""
                text: win.tileError
                color: Theme.danger
                role: "small"
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }

            // Theme swatches.
            Txt { text: Tr.t("Theme"); role: "small"; color: Theme.textMuted }
            NavRow {
                spacing: Theme.s2
                Accessible.name: Tr.t("Theme")
                Repeater {
                    model: win.st ? win.st.themes : []
                    delegate: Pressable {
                        required property var modelData
                        readonly property var sw: Theme.dark ? modelData.dark : modelData.light
                        // Three swatches across the card's width.
                        width: Math.floor((col.width - Theme.s2 * 2) / 3); height: 58
                        radius: Theme.radiusMd
                        color: sw[0]
                        border.width: Theme.themeId === modelData.id ? 2 : 1
                        border.color: Theme.themeId === modelData.id ? Theme.accent : Theme.border
                        accessibleName: Tr.t(modelData.name)
                        e2e: "quick-theme-" + modelData.id
                        checkable: true
                        active: Theme.themeId === modelData.id
                        checked: active
                        onClicked: Bus.act("theme.switch", { theme: modelData.id })
                        Rectangle { x: 8; y: 8; width: 40; height: 10; radius: 3; color: sw[1] }
                        Rectangle { x: 8; y: 22; width: 24; height: 10; radius: 3; color: sw[2] }
                        Txt { anchors.left: parent.left; anchors.bottom: parent.bottom; anchors.margins: 6; text: Tr.t(modelData.name); role: "small"; color: sw[3] }
                    }
                }
            }

            // Volume.
            RowLayout {
                visible: win.sink !== null && win.sink.audio !== null
                Layout.fillWidth: true
                spacing: Theme.s2
                Btn {
                    icon: win.sink && win.sink.audio && win.sink.audio.muted ? "mute" : "volume"
                    e2e: "quick-mute"
                    accessibleName: Tr.t("Mute")
                    checkable: true
                    checked: !!(win.sink && win.sink.audio && win.sink.audio.muted)
                    onClicked: if (win.sink && win.sink.audio) win.sink.audio.muted = !win.sink.audio.muted
                }
                Slider {
                    Layout.fillWidth: true
                    e2e: "quick-volume"
                    accessibleName: Tr.t("Volume")
                    from: 0; to: 1
                    value: win.sink && win.sink.audio ? win.sink.audio.volume : 0
                    onMoved: v => { if (win.sink && win.sink.audio) win.sink.audio.volume = v; }
                }
            }

            // Brightness.
            RowLayout {
                visible: win.brightness >= 0
                Layout.fillWidth: true
                spacing: Theme.s2
                Icon { name: "sun"; size: Theme.fontSize * 1.55; color: Theme.text; Layout.leftMargin: Theme.s2; Layout.rightMargin: Theme.s2 }
                Slider {
                    Layout.fillWidth: true
                    e2e: "quick-brightness"
                    accessibleName: Tr.t("Brightness")
                    from: 1; to: 100; stepSize: 5
                    value: Math.max(1, win.brightness)
                    onMoved: v => win.setBrightness(v)
                }
            }

            RowLayout {
                visible: UPower.displayDevice && UPower.displayDevice.isLaptopBattery
                Icon { name: "battery" }
                Txt { text: UPower.displayDevice ? Tr.t("%1% battery").arg(Math.round(UPower.displayDevice.percentage * 100)) : "" }
            }

            RowLayout {
                Layout.fillWidth: true
                Btn { text: Tr.t("Settings"); icon: "sliders"; variant: "outline"; e2e: "qs-settings"; onClicked: { Ui.quickSettings = false; Ui.open("settings", "appearance"); } }
                Item { Layout.fillWidth: true }
                Btn { icon: "list"; text: Tr.t("Activity"); e2e: "qs-activity"; onClicked: Ui.openFrom("activity", "", "quicksettings", "qs-activity") }
                // Lock, log out, suspend, restart, power off.
                Btn { icon: "power"; e2e: "qs-power"; accessibleName: Tr.t("Power"); onClicked: Ui.openFrom("power", "", "quicksettings", "qs-power") }
            }
        }
    }

    // A tile: a toggle (on, off) or a door to another surface.
    component Tile: Pressable {
        id: tile
        property string icon
        property string label
        property string sub
        property bool on
        property bool toggle: true
        // more: a second action, the arrow at the right (and the Menu key,
        // Shift+F10, a right click): moreClicked; moreOpen turns the arrow.
        property bool more: false
        property bool moreOpen: false
        signal moreClicked()
        contextMenu: more
        onMenuRequested: tile.moreClicked()
        // Two equal columns that always fit the card: the same preferred
        // width for every tile (the grid shares the width evenly). A label
        // longer than the tile ("Movimento reduzido", "Pergunte ao
        // sistema") wraps to a second line instead of being cut; the tiles
        // of a row keep the same height.
        Layout.fillWidth: true
        Layout.fillHeight: true
        Layout.preferredWidth: 1
        Layout.minimumWidth: 0
        implicitWidth: 1
        implicitHeight: Math.max(Theme.fontSize * 5, tileText.implicitHeight + Theme.s3 * 2)
        radius: Theme.radiusMd
        accessibleName: tile.label
        accessibleDescription: tile.sub
        checkable: toggle
        checked: toggle && on
        color: on ? Theme.accent : (hovered ? Theme.pressed : Theme.hover)
        clip: true
        Behavior on color { ColorAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Icon {
            id: tileIcon
            name: tile.icon
            size: Theme.fontLarge * 1.5
            color: tile.on ? Theme.accentText : Theme.text
            anchors.left: parent.left
            anchors.leftMargin: Theme.s3
            anchors.verticalCenter: parent.verticalCenter
        }
        Column {
            id: tileText
            anchors.left: tileIcon.right
            anchors.leftMargin: Theme.s2
            anchors.right: tile.more ? moreBtn.left : parent.right
            anchors.rightMargin: tile.more ? Theme.s1 : Theme.s3
            anchors.verticalCenter: parent.verticalCenter
            Txt { text: tile.label; font.weight: Font.DemiBold; color: tile.on ? Theme.accentText : Theme.text; width: parent.width; wrapMode: Text.WordWrap; maximumLineCount: 2 }
            Txt { text: tile.sub; role: "small"; color: tile.on ? Theme.alpha(Theme.accentText, 0.8) : Theme.textMuted; width: parent.width; wrapMode: Text.WordWrap; maximumLineCount: 2 }
        }
        // The arrow: not a Tab stop of its own (the grid has one); the
        // keyboard reaches it with the tile's Menu key.
        Pressable {
            id: moreBtn
            visible: tile.more
            focusable: false
            width: visible ? Theme.fontSize * 2.2 : 0
            anchors.top: parent.top; anchors.bottom: parent.bottom; anchors.right: parent.right
            radius: Theme.radiusMd
            color: hovered ? Theme.alpha(tile.on ? Theme.accentText : Theme.text, 0.12) : "transparent"
            e2e: tile.e2e + "-more"
            accessibleName: Tr.t("More")
            onClicked: tile.moreClicked()
            Icon {
                anchors.centerIn: parent
                name: "chevron"
                rotation: tile.moreOpen ? 180 : 0
                size: Theme.fontSize * 1.1
                color: tile.on ? Theme.accentText : Theme.text
            }
        }
    }
}
