import QtQuick
import QtQuick.Layouts
import Quickshell

// The settings window: a normal (floating) window so it behaves like any
// app. Every token is editable here; simple controls on the Appearance
// page, the full token list on the Tokens page. Changes apply at once.
// It is the window of the Settings program (settings.qml): closing it
// ends the program.
FloatingWindow {
    id: win
    visible: true
    // One title: the window's (the sidebar shows the mark and the pages).
    title: Tr.t("Settings")
    // Fits a 1280x800 screen with the panel; never smaller than 720x480.
    implicitWidth: 960
    implicitHeight: 640
    minimumSize: Qt.size(720, 480)
    color: Theme.surface
    // The compositor closed the window (its title bar's close button,
    // Super+Q): Quickshell reports it as closed, not as hidden.
    onClosed: Qt.quit()
    onVisibleChanged: {
        if (!visible) { Qt.quit(); return; }
        Qt.callLater(win.focusSidebar);
    }

    // Keyboard: the sidebar is one Tab stop (Up, Down, Home, End and the
    // first letter move, and the page follows); Right, Return or Tab go
    // into the page; Left at the start of a row, or Escape, come back to
    // the sidebar. Ctrl+W closes the window.
    function focusSidebar() {
        const it = Nav.find(side, "settings-nav-" + Ui.settingsPage);
        if (it) it.forceActiveFocus(Qt.TabFocusReason);
    }
    function focusPage() {
        Nav.initial(page, "");
    }
    // A new page starts at its top.
    Connections {
        target: Ui
        function onSettingsPageChanged() { pageFlick.contentY = 0; }
    }

    readonly property var st: Bus.themeState
    readonly property var settings: st ? st.settings : null
    readonly property var specs: st ? st.specs : []

    function setTokens(obj) { Bus.act("theme.set_tokens", { tokens: obj }); }
    function overridden(key) {
        if (!settings) return false;
        const o = settings.overrides || {}, l = settings.light || {}, d = settings.dark || {};
        return key in o || (Theme.dark ? key in d : key in l);
    }

    readonly property var pages: [
        { id: "appearance", label: Tr.t("Appearance"), icon: "palette" },
        { id: "tokens", label: Tr.t("Design tokens"), icon: "sliders" },
        { id: "motion", label: Tr.t("Motion"), icon: "motion" },
        { id: "windows", label: Tr.t("Windows"), icon: "window" },
        { id: "dock", label: Tr.t("Dock"), icon: "dock" },
        { id: "displays", label: Tr.t("Displays"), icon: "screen" },
        { id: "keyboard", label: Tr.t("Keyboard"), icon: "keyboard" },
        { id: "pointer", label: Tr.t("Mouse and touchpad"), icon: "mouse" },
        { id: "network", label: Tr.t("Network"), icon: "network" },
        { id: "bluetooth", label: Tr.t("Bluetooth"), icon: "bluetooth" },
        { id: "datetime", label: Tr.t("Date and time"), icon: "clock" },
        { id: "screenlock", label: Tr.t("Screen lock"), icon: "lock" },
        { id: "ai", label: Tr.t("Assistant and AI"), icon: "spark" },
        { id: "voice", label: Tr.t("Voice and assistant"), icon: "mic" },
        { id: "updates", label: Tr.t("Updates and channels"), icon: "download" },
        { id: "snapshots", label: Tr.t("Snapshots"), icon: "undo" },
        { id: "drivers", label: Tr.t("Additional drivers"), icon: "chip" },
        { id: "about", label: Tr.t("About"), icon: "info" }
    ]

    Behavior on color { ColorAnimation { duration: Theme.normal; easing.type: Theme.easing } }

    RowLayout {
        anchors.fill: parent
        spacing: 0
        Keys.onPressed: e => {
            if ((e.modifiers & Qt.ControlModifier) && (e.key === Qt.Key_W || e.key === Qt.Key_Q)) { e.accepted = true; Qt.quit(); return; }
            e.accepted = false;
        }

        // Sidebar.
        Rectangle {
            Layout.fillHeight: true
            Layout.preferredWidth: 240
            color: Theme.bg
            Behavior on color { ColorAnimation { duration: Theme.normal } }
            ColumnLayout {
                anchors.fill: parent
                anchors.margins: Theme.s4
                spacing: Theme.s1
                Item {
                    implicitWidth: mark.width
                    implicitHeight: mark.height + Theme.s4
                    Icon { id: mark; name: "logo"; size: Theme.fontTitle * 1.6 }
                }
                NavColumn {
                    id: side
                    Layout.fillWidth: true
                    spacing: Theme.s1
                    wrap: false
                    typeAhead: true
                    accessibleRole: Accessible.PageTabList
                    Accessible.name: Tr.t("Settings pages")
                    Keys.onRightPressed: win.focusPage()
                    Repeater {
                        model: win.pages
                        delegate: Btn {
                            required property var modelData
                            width: side.width
                            icon: modelData.icon
                            text: modelData.label
                            alignLeft: true
                            e2e: "settings-nav-" + modelData.id
                            accessibleRole: Accessible.PageTab
                            checkable: true
                            active: Ui.settingsPage === modelData.id
                            onClicked: {
                                // Return or Space on the current page goes into it.
                                if (Ui.settingsPage === modelData.id && Ui.focusVisible) win.focusPage();
                                Ui.settingsPage = modelData.id;
                            }
                            // The page follows the keyboard focus along the sidebar.
                            onActiveFocusChanged: if (activeFocus && Ui.focusVisible) Ui.settingsPage = modelData.id
                        }
                    }
                }
                Item { Layout.fillHeight: true }
                Txt { text: Bus.connected ? Tr.t("Connected to basalt-shell %1").arg(Bus.version) : Tr.t("Daemon not running"); role: "small"; color: Bus.connected ? Theme.textMuted : Theme.danger; Layout.fillWidth: true }
            }
        }

        Flickable {
            id: pageFlick
            Layout.fillWidth: true
            Layout.fillHeight: true
            contentHeight: page.implicitHeight + Theme.s6 * 2
            clip: true
            ColumnLayout {
                id: page
                x: Theme.s6
                y: Theme.s6
                width: parent.width - Theme.s6 * 2
                spacing: Theme.s4
                Accessible.role: Accessible.PageTab
                Accessible.name: (win.pages.find(x => x.id === Ui.settingsPage) || { label: "" }).label
                // Keys no control of the page used.
                Keys.onPressed: e => {
                    if (e.key === Qt.Key_Escape || (e.key === Qt.Key_Left && !(e.modifiers & ~Qt.KeypadModifier))) {
                        Ui.focusVisible = true;
                        win.focusSidebar();
                        e.accepted = true;
                        return;
                    }
                    e.accepted = false;
                }

                // The daemon refused this program the settings role (a policy
                // without the Settings domain, a second Settings): every
                // change would be refused, so say it once, on top.
                Txt {
                    visible: Bus.ready && Bus.role !== "" && Bus.role !== "settings" && Bus.role !== "ui"
                    text: Tr.t("Settings could not take its role in the shell's daemon: changes are refused. Restart the shell, or reinstall it.")
                    color: Theme.danger; wrapMode: Text.Wrap; Layout.fillWidth: true; elide: Text.ElideNone
                }

                // Appearance.
                ColumnLayout {
                    visible: Ui.settingsPage === "appearance"
                    Layout.fillWidth: true
                    spacing: Theme.s4
                    Txt { text: Tr.t("Appearance"); role: "display" }
                    Txt { text: Tr.t("Pick a theme, then make it yours. Everything below also changes your apps (GTK, libadwaita, Qt) and window borders."); color: Theme.textMuted; wrapMode: Text.Wrap; Layout.fillWidth: true; elide: Text.ElideNone }

                    NavFlow {
                        Layout.fillWidth: true
                        spacing: Theme.s3
                        Accessible.name: Tr.t("Theme")
                        Repeater {
                            model: win.st ? win.st.themes : []
                            delegate: ThemeCard { required property var modelData; meta: modelData }
                        }
                    }

                    Section { title: Tr.t("Mode") }
                    NavRow {
                        spacing: Theme.s2
                        Accessible.name: Tr.t("Mode")
                        Btn { text: Tr.t("Light"); icon: "sun"; variant: "outline"; checkable: true; e2e: "settings-mode-light"; active: !Theme.dark; onClicked: Bus.act("theme.switch", { mode: "light" }) }
                        Btn { text: Tr.t("Dark"); icon: "moon"; variant: "outline"; checkable: true; e2e: "settings-mode-dark"; active: Theme.dark; onClicked: Bus.act("theme.switch", { mode: "dark" }) }
                    }

                    Section { title: Tr.t("Accent color") }
                    NavRow {
                        spacing: Theme.s2
                        Accessible.name: Tr.t("Accent color")
                        Repeater {
                            model: [["#a3472e", Tr.t("Terra")], ["#c0392b", Tr.t("Red")], ["#d9772b", Tr.t("Orange")], ["#c99a06", Tr.t("Yellow")],
                                    ["#3f8f4f", Tr.t("Green")], ["#2f7d78", Tr.t("Teal")], ["#3b6fd1", Tr.t("Blue")], ["#7b4fc9", Tr.t("Violet")],
                                    ["#c4497f", Tr.t("Pink")], ["#5f6f7f", Tr.t("Slate")]]
                            delegate: Pressable {
                                required property var modelData
                                width: 30; height: 30; radius: 15
                                color: modelData[0]
                                border.width: active ? 3 : 0
                                border.color: Theme.text
                                accessibleName: modelData[1]
                                e2e: "settings-accent-" + modelData[0].slice(1)
                                checkable: true
                                active: ("" + Theme.accent) === modelData[0]
                                checked: active
                                onClicked: win.setTokens({ "color.accent": modelData[0] })
                            }
                        }
                    }

                    Section { title: Tr.t("Shape and size") }
                    LabeledSlider {
                        e2e: "settings-radius"
                        label: Tr.t("Corner roundness"); from: 0; to: 24; stepSize: 1; value: Theme.radiusMd; suffix: " px"
                        // One scale from one slider: chips, controls, popovers, sheets
                        // and windows keep their proportions (6, 10, 12, 16, 8
                        // at the default 10).
                        onCommitted: v => win.setTokens({ "radius.sm": Math.round(v * 0.6), "radius.md": v, "radius.lg": Math.min(40, Math.round(v * 1.2)),
                                                          "radius.xl": Math.min(48, Math.round(v * 1.6)), "radius.window": Math.min(32, Math.round(v * 0.8)) })
                    }
                    LabeledSlider {
                        label: Tr.t("Text size"); from: 8; to: 16; stepSize: 0.5; value: Theme.fontSize; suffix: " pt"
                        onCommitted: v => win.setTokens({ "font.size": v })
                    }
                    LabeledSlider {
                        label: Tr.t("Spacing"); from: 2; to: 8; stepSize: 1; value: Theme.unit; suffix: Tr.t(" px unit")
                        onCommitted: v => win.setTokens({ "spacing.unit": v })
                    }
                    LabeledSlider {
                        label: Tr.t("Panel opacity"); from: 0.5; to: 1; stepSize: 0.05; value: Theme.panelOpacity
                        onCommitted: v => win.setTokens({ "panel.opacity": v })
                    }
                    NavRow {
                        spacing: Theme.s2
                        Accessible.name: Tr.t("Panel position")
                        Txt { text: Tr.t("Panel"); width: 160; anchors.verticalCenter: parent.verticalCenter }
                        Btn { text: Tr.t("Top"); variant: "outline"; checkable: true; active: Theme.panelPosition === "top"; onClicked: win.setTokens({ "panel.position": "top" }) }
                        Btn { text: Tr.t("Bottom"); variant: "outline"; checkable: true; active: Theme.panelPosition === "bottom"; onClicked: win.setTokens({ "panel.position": "bottom" }) }
                    }
                    // Attached to the screen edge (the default) or the
                    // floating pill.
                    NavRow {
                        spacing: Theme.s2
                        Accessible.name: Tr.t("Panel style")
                        Txt { text: Tr.t("Panel style"); width: 160; anchors.verticalCenter: parent.verticalCenter }
                        Btn { text: Tr.t("Attached"); e2e: "settings-panel-attached"; variant: "outline"; checkable: true; active: !Theme.panelFloating; onClicked: win.setTokens({ "panel.style": "attached" }) }
                        Btn { text: Tr.t("Floating"); e2e: "settings-panel-floating"; variant: "outline"; checkable: true; active: Theme.panelFloating; onClicked: win.setTokens({ "panel.style": "floating" }) }
                    }
                    // Every display or one (this computer's monitors, so
                    // not part of a theme: the daemon keeps it in
                    // ~/.config/basalt/panel.json). Shown with two or more
                    // displays, or while the chosen one is away.
                    RowLayout {
                        id: panelOn
                        readonly property var choices: Bus.panel.choices || []
                        property string status: ""
                        visible: choices.length > 1 || (Bus.panel.display || "") !== ""
                        Layout.fillWidth: true
                        spacing: Theme.s2
                        function choose(name) {
                            Bus.call("panel.set", { display: name }, (ok, res) => {
                                if (ok && res) Bus.panel = res;
                                panelOn.status = ok ? "" : String(res);
                            });
                        }
                        Txt { text: Tr.t("Panel shows on"); Layout.preferredWidth: 160; Layout.alignment: Qt.AlignTop; topPadding: Theme.s2 }
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: Theme.s1
                            NavFlow {
                                Layout.fillWidth: true
                                spacing: Theme.s2
                                Accessible.name: Tr.t("Panel shows on")
                                Btn { text: Tr.t("Every display"); variant: "outline"; checkable: true; e2e: "settings-panel-display-all"; active: (Bus.panel.display || "") === ""; onClicked: panelOn.choose("") }
                                Repeater {
                                    model: panelOn.choices
                                    delegate: Btn {
                                        required property var modelData
                                        text: modelData.main ? Tr.t("%1 (main display)").arg(modelData.label || modelData.name) : (modelData.label || modelData.name)
                                        variant: "outline"
                                        checkable: true
                                        e2e: "settings-panel-display-" + modelData.name
                                        active: Bus.panel.chosen === modelData.name
                                        onClicked: panelOn.choose(modelData.name)
                                    }
                                }
                            }
                            Txt {
                                visible: !!Bus.panel.fallback || panelOn.status !== ""
                                text: panelOn.status !== "" ? panelOn.status
                                    : Tr.t("The chosen display is not connected: the panel shows on every display until it is back.")
                                role: "small"
                                color: Theme.textMuted
                                wrapMode: Text.Wrap
                                Layout.fillWidth: true
                            }
                        }
                    }

                    Section { title: Tr.t("Keep this look") }
                    Row {
                        spacing: Theme.s2
                        Field { id: saveName; width: 260; placeholder: Tr.t("Name for a new theme"); e2e: "settings-theme-name"; onAccepted: saveBtn.clicked() }
                        Btn {
                            id: saveBtn
                            text: Tr.t("Save as theme"); variant: "primary"
                            onClicked: {
                                const name = saveName.text.trim();
                                if (!name) return;
                                const id = name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "custom";
                                Bus.call("theme.save_as", { id: id, name: name }, () => {});
                                saveName.text = "";
                            }
                        }
                        Btn { text: Tr.t("Reset to theme"); variant: "outline"; onClicked: Bus.act("theme.reset", {}) }
                    }
                }

                // Tokens.
                ColumnLayout {
                    visible: Ui.settingsPage === "tokens"
                    Layout.fillWidth: true
                    spacing: Theme.s3
                    Txt { text: Tr.t("Design tokens"); role: "display" }
                    Txt { text: Theme.dark ? Tr.t("Every value the shell is drawn with. Colors apply to the current mode (dark). A dot marks your overrides.")
                                            : Tr.t("Every value the shell is drawn with. Colors apply to the current mode (light). A dot marks your overrides."); color: Theme.textMuted; wrapMode: Text.Wrap; Layout.fillWidth: true; elide: Text.ElideNone }
                    Repeater {
                        // [token group id, its title].
                        model: [["color", Tr.t("Color")], ["typography", Tr.t("Typography")], ["shape", Tr.t("Shape")], ["spacing", Tr.t("Spacing")],
                                ["elevation", Tr.t("Elevation")], ["motion", Tr.t("Motion")], ["windows", Tr.t("Windows")], ["apps", Tr.t("Apps")]]
                        delegate: ColumnLayout {
                            id: grp
                            required property var modelData
                            Layout.fillWidth: true
                            spacing: Theme.s1
                            Section { title: grp.modelData[1] }
                            Repeater {
                                model: win.specs.filter(s => s.group === grp.modelData[0])
                                delegate: TokenRow { required property var modelData; spec: modelData; Layout.fillWidth: true }
                            }
                        }
                    }
                }

                // Motion.
                ColumnLayout {
                    visible: Ui.settingsPage === "motion"
                    Layout.fillWidth: true
                    spacing: Theme.s4
                    Txt { text: Tr.t("Motion"); role: "display" }
                    Txt { text: Tr.t("Subtle animations by default. Auto turns them off on weak hardware (software rendering, very few CPUs or little memory)."); color: Theme.textMuted; wrapMode: Text.Wrap; Layout.fillWidth: true; elide: Text.ElideNone }
                    NavRow {
                        spacing: Theme.s2
                        Accessible.name: Tr.t("Motion")
                        Repeater {
                            model: [["auto", Tr.t("Auto")], ["full", Tr.t("Full")], ["reduced", Tr.t("Reduced")]]
                            delegate: Btn {
                                required property var modelData
                                text: modelData[1]; variant: "outline"; checkable: true
                                e2e: "settings-motion-" + modelData[0]
                                active: !!win.settings && win.settings.motion === modelData[0]
                                onClicked: Bus.act("motion.set", { motion: modelData[0] })
                            }
                        }
                    }
                    Rectangle {
                        Layout.fillWidth: true
                        implicitHeight: hwCol.implicitHeight + Theme.s3 * 2
                        radius: Theme.radiusMd
                        color: Theme.bg
                        border.width: 1; border.color: Theme.border
                        Column {
                            id: hwCol
                            anchors.fill: parent
                            anchors.margins: Theme.s3
                            spacing: Theme.s1
                            Txt { text: Theme.animate ? Tr.t("Now: animations on") : Tr.t("Now: animations off"); font.weight: Font.DemiBold }
                            Txt { text: win.st ? Tr.t("GPU: %1, CPUs: %2, memory: %3 MiB").arg(win.st.hardware.gpu).arg(win.st.hardware.cpus).arg(win.st.hardware.mem_mib) : ""; color: Theme.textMuted }
                            Txt { text: win.st && win.st.hardware.weak ? Tr.t("Weak hardware: %1").arg(win.st.hardware.reasons.join("; ")) : Tr.t("Hardware can animate smoothly"); color: Theme.textMuted; width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone }
                        }
                    }
                    Repeater {
                        model: win.specs.filter(s => s.group === "motion")
                        delegate: TokenRow { required property var modelData; spec: modelData; Layout.fillWidth: true }
                    }
                    Txt { text: Tr.t("Preview"); role: "large" }
                    Rectangle {
                        id: demo
                        Layout.preferredWidth: 360; Layout.preferredHeight: 60
                        radius: Theme.radiusMd; color: Theme.bg; border.width: 1; border.color: Theme.border
                        property bool atEnd: false
                        Rectangle {
                            width: 44; height: 44; radius: Theme.radiusSm; color: Theme.accent
                            anchors.verticalCenter: parent.verticalCenter
                            x: demo.atEnd ? demo.width - width - 8 : 8
                            Behavior on x { NumberAnimation { duration: Theme.slow; easing.type: Theme.easing } }
                        }
                        Timer { interval: 1200; running: Ui.settings && Ui.settingsPage === "motion"; repeat: true; onTriggered: demo.atEnd = !demo.atEnd }
                    }
                }

                // Windows.
                ColumnLayout {
                    visible: Ui.settingsPage === "windows"
                    Layout.fillWidth: true
                    spacing: Theme.s4
                    Txt { text: Tr.t("Windows"); role: "display" }
                    Txt {
                        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
                        text: !Bus.desktop.compositor
                              ? Tr.t("Compositor: none. New windows float by default; tiling is one click away.")
                              : Bus.desktop.version
                                ? Tr.t("Compositor: %1 (%2). New windows float by default; tiling is one click away.").arg(Bus.desktop.compositor).arg(Bus.desktop.version)
                                : Tr.t("Compositor: %1. New windows float by default; tiling is one click away.").arg(Bus.desktop.compositor)
                    }
                    NavFlow {
                        Layout.fillWidth: true
                        spacing: Theme.s2
                        Accessible.name: Tr.t("Arrange windows")
                        Repeater {
                            model: [["grid", Tr.t("Grid")], ["columns", Tr.t("Side by side")], ["cascade", Tr.t("Cascade")], ["center", Tr.t("Center")], ["tile", Tr.t("Tile")], ["float", Tr.t("Float all")]]
                            delegate: Btn { required property var modelData; text: modelData[1]; variant: "outline"; onClicked: Bus.act("windows.arrange", { layout: modelData[0] }) }
                        }
                    }
                    Repeater {
                        model: win.specs.filter(s => s.group === "windows")
                        delegate: TokenRow { required property var modelData; spec: modelData; Layout.fillWidth: true }
                    }
                    // The window grid's keys (its switch, size and gap are
                    // the window tokens above).
                    Section { title: Tr.t("Window grid") }
                    Repeater {
                        model: [
                            Tr.t("Super and a keypad digit: the focused window on that cell of its display (7 8 9 the top row, 1 2 3 the bottom). Another digit while Super is held: the block from the first cell to that one (Super+7 then 9: the top row)."),
                            Tr.t("Super and the keypad's 0 restores the window, Enter maximizes it, plus and minus make it a column wider or narrower."),
                            Tr.t("Without a keypad, once turned on above: Super+Ctrl with 7 8 9, U I O, J K L (the keypad printed on many laptop keys); Super+Ctrl+M restores. They are off by default because Ctrl with those letters is an everyday key in apps. The window menu has the grid too."),
                            Tr.t("The gap between cells is the window gap. On wide displays (21:9) the keypad reaches the first, middle and last columns.")
                        ]
                        delegate: Txt { required property var modelData; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; text: modelData }
                    }
                    Section { title: Tr.t("What this compositor supports") }
                    Repeater {
                        model: Object.keys(Bus.desktop.caps || {})
                        delegate: Row {
                            required property var modelData
                            spacing: Theme.s2
                            Icon { name: Bus.desktop.caps[modelData] ? "check" : "close"; color: Bus.desktop.caps[modelData] ? Theme.success : Theme.textMuted; size: Theme.fontSize * 1.3 }
                            Txt { text: modelData.replace(/_/g, " ") }
                        }
                    }
                }

                // AI.
                ColumnLayout {
                    visible: Ui.settingsPage === "ai"
                    Layout.fillWidth: true
                    spacing: Theme.s4
                    Txt { text: Tr.t("Assistant and AI"); role: "display" }
                    Txt {
                        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
                        text: Tr.n("Models never act directly. They ask for typed actions (%1 kind); every change waits for you on a confirmation sheet and is written to the activity log.",
                                   "Models never act directly. They ask for typed actions (%1 kinds); every change waits for you on a confirmation sheet and is written to the activity log.",
                                   Bus.actions.length)
                    }
                    // A status line: an icon and a sentence that wraps inside the
                    // page (a plain Row takes the sentence's whole width and
                    // pushes the page past the window's right edge).
                    RowLayout { Layout.fillWidth: true; spacing: Theme.s2
                          Icon { Layout.alignment: Qt.AlignTop; name: Bus.translatorAvailable ? "check" : "info"; color: Bus.translatorAvailable ? Theme.success : Theme.textMuted }
                          Txt { Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                                text: Bus.translatorAvailable ? Tr.t("Command bar: local language model (fixed phrases as fallback)") : Tr.t("Command bar: fixed phrases (no local model configured)") } }
                    RowLayout { Layout.fillWidth: true; spacing: Theme.s2
                          Icon { Layout.alignment: Qt.AlignTop; name: Bus.assistantAvailable ? "check" : "info"; color: Bus.assistantAvailable ? Theme.success : Theme.textMuted }
                          Txt { Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                                text: Bus.assistantAvailable ? Tr.t("System assistant (basalt) installed: system questions and its proposals work here") : Tr.t("System assistant (basalt) not installed") } }
                    RowLayout { Layout.fillWidth: true; spacing: Theme.s2
                          Icon { Layout.alignment: Qt.AlignTop; name: Bus.uiCheck && Bus.uiCheck.mode === "selinux" ? "check" : "info"; color: Bus.uiCheck && Bus.uiCheck.mode === "selinux" ? Theme.success : Theme.warning }
                          Txt { Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                                text: Bus.uiCheck && Bus.uiCheck.mode === "selinux"
                                ? Tr.t("Confirmations: only this shell's SELinux domain can confirm; agents run confined and can only ask")
                                : Bus.uiCheck
                                  ? Tr.t("Confirmations: checked by program name only (%1)").arg(Bus.uiCheck.reason)
                                  : Tr.t("Confirmations: checked by program name only (reason unknown)") } }
                    Section { title: Tr.t("Connect an MCP client") }
                    Rectangle {
                        Layout.fillWidth: true
                        implicitHeight: mcpTxt.implicitHeight + Theme.s3 * 2
                        radius: Theme.radiusMd; color: Theme.bg; border.width: 1; border.color: Theme.border
                        Txt {
                            id: mcpTxt
                            anchors.fill: parent; anchors.margins: Theme.s3
                            // Wrap anywhere: the snippet has long words and must not widen the page.
                            role: "mono"; wrapMode: Text.WrapAtWordBoundaryOrAnywhere; elide: Text.ElideNone
                            text: '{ "mcpServers": { "basalt-shell": { "command": "basalt-shell", "args": ["mcp"] } } }' // i18n: not text (a configuration snippet)
                        }
                    }
                    Section { title: Tr.t("Available actions") }
                    Repeater {
                        model: Bus.actions
                        delegate: Column {
                            id: act
                            required property var modelData
                            Layout.fillWidth: true
                            Txt { text: Tr.t(act.modelData.title); font.weight: Font.Medium; width: act.width; wrapMode: Text.Wrap; elide: Text.ElideNone }
                            Txt { text: act.modelData.name + ": " + Tr.t(act.modelData.description); role: "small"; color: Theme.textMuted; width: act.width; wrapMode: Text.WrapAtWordBoundaryOrAnywhere; elide: Text.ElideNone }
                        }
                    }
                }

                // Displays: scale, resolution, refresh rate, orientation,
                // which displays are on and their arrangement.
                DisplaysSettings {
                    visible: Ui.settingsPage === "displays" && Ui.settings
                    Layout.fillWidth: true
                }
                DockSettings {
                    visible: Ui.settingsPage === "dock" && Ui.settings
                    Layout.fillWidth: true
                }

                // Keyboard: layouts, the switch key, Caps Lock, compose, repeat.
                KeyboardSettings {
                    visible: Ui.settingsPage === "keyboard" && Ui.settings
                    Layout.fillWidth: true
                }

                // Mouse and touchpad: the touchpad on or off, tap, scrolling,
                // speed; the mouse's speed, acceleration, left handed.
                PointerSettings {
                    visible: Ui.settingsPage === "pointer" && Ui.settings
                    Layout.fillWidth: true
                }

                // Bluetooth: on or off, visible to others, nearby devices,
                // pairing, connecting, forgetting. Scans only while shown.
                BluetoothSettings {
                    visible: Ui.settingsPage === "bluetooth" && Ui.settings
                    Layout.fillWidth: true
                }

                // Date and time: automatic time, the time zone, the time by
                // hand, the hardware clock's mode (shown only).
                DateTimeSettings {
                    visible: Ui.settingsPage === "datetime" && Ui.settings
                    Layout.fillWidth: true
                }

                // Screen lock: the lock and screen-off times on idle, the
                // lock before sleep (shown only), what runs now.
                ScreenLockSettings {
                    visible: Ui.settingsPage === "screenlock" && Ui.settings
                    Layout.fillWidth: true
                }

                // Network: connections, VPNs, importing a VPN file, the editor.
                NetworkSettings {
                    visible: Ui.settingsPage === "network" && Ui.settings
                    Layout.fillWidth: true
                }

                // Voice and assistant: the person's own languages and models.
                VoiceSettings {
                    visible: Ui.settingsPage === "voice" && Ui.settings
                    Layout.fillWidth: true
                }

                // Updates and channels (basalt updates, basalt channels).
                UpdatesSettings {
                    visible: Ui.settingsPage === "updates" && Ui.settings
                    Layout.fillWidth: true
                }

                // Snapshots: roll the system back, clean up, take one. Loaded
                // only while shown (its reports and sizes cost nothing else).
                Loader {
                    visible: Ui.settingsPage === "snapshots" && Ui.settings
                    active: visible
                    Layout.fillWidth: true
                    source: "SnapshotsSettings.qml"
                }

                // Additional drivers (the NVIDIA driver of basalt-nonfree).
                DriversSettings {
                    visible: Ui.settingsPage === "drivers" && Ui.settings
                    Layout.fillWidth: true
                }

                // About.
                ColumnLayout {
                    visible: Ui.settingsPage === "about"
                    Layout.fillWidth: true
                    spacing: Theme.s3
                    Txt { text: Tr.t("About"); role: "display" }
                    Txt { text: Tr.t("Basalt shell %1 (prototype)").arg(Bus.version); font.weight: Font.Medium }
                    Txt { text: Tr.t("Compositor: %1").arg(Bus.desktop.version || Bus.desktop.compositor); color: Theme.textMuted }
                    Txt { text: Tr.t("Theme files: /usr/share/basalt-shell/themes and ~/.config/basalt-shell/themes (JSON). Settings: ~/.config/basalt-shell/settings.json."); color: Theme.textMuted; wrapMode: Text.Wrap; Layout.fillWidth: true; elide: Text.ElideNone }
                    Repeater {
                        model: win.st && win.st.errors ? win.st.errors : []
                        delegate: Txt { required property var modelData; text: modelData; color: Theme.warning; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
                    }
                    Repeater {
                        model: win.st && win.st.apps_appearance ? (win.st.apps_appearance.applied || []) : []
                        delegate: Txt { required property var modelData; text: Tr.t("Applied to apps: %1").arg(modelData); role: "small"; color: Theme.textMuted; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
                    }
                    Btn { text: Tr.t("Reload themes"); variant: "outline"; onClicked: Bus.call("reload", {}, () => {}) }
                    // Problem reports: the notice after a crash of the desktop
                    // (crashes.go). Off: crashes are not looked at for it.
                    Section { title: Tr.t("Problem reports") }
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: Theme.s3
                        onVisibleChanged: if (visible) Bus.call("crash.list", {}, (ok, res) => { if (ok && res) Bus.crash = res; })
                        Toggle {
                            id: crashToggle
                            checked: Bus.crash.enabled !== false
                            label: Tr.t("Offer to report a problem when the desktop stops unexpectedly")
                            e2e: "about-crash-reports"
                            onToggled: Bus.call("crash.settings", { enabled: !checked }, (ok, res) => {
                                if (ok && res) Bus.crash = Object.assign({}, Bus.crash, { enabled: res.enabled });
                            })
                        }
                        Txt { text: crashToggle.label; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
                    }
                    Txt {
                        text: Tr.t("After a crash, a notice shows the whole text of the report first. Reports are public issues on GitHub, sent only when you choose Report. Saved reports are in ~/.local/state/basalt/reports.")
                        role: "small"; color: Theme.textMuted; wrapMode: Text.Wrap; Layout.fillWidth: true; elide: Text.ElideNone
                    }
                    // GNOME as the fallback session: which login screen starts.
                    FallbackSettings { Layout.fillWidth: true }
                }
            }
        }
    }

    component Section: Txt {
        property string title
        text: title.charAt(0).toUpperCase() + title.slice(1)
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }

    component LabeledSlider: RowLayout {
        id: ls
        property string label
        property real from
        property real to
        property real stepSize
        property real value
        property string suffix: ""
        property string e2e: ""
        property real live: value
        signal committed(real v)
        Layout.fillWidth: true
        spacing: Theme.s3
        onValueChanged: live = value
        Txt { text: ls.label; Layout.preferredWidth: 160 }
        Slider {
            Layout.fillWidth: true
            accessibleName: ls.label
            e2e: ls.e2e
            from: ls.from; to: ls.to; stepSize: ls.stepSize; value: ls.live
            onMoved: v => { ls.live = v; commitTimer.restart(); }
        }
        Txt { text: (Math.round(ls.live * 100) / 100) + ls.suffix; Layout.preferredWidth: 90; role: "mono" }
        Timer { id: commitTimer; interval: 250; onTriggered: ls.committed(ls.live) }
    }

    component ThemeCard: Pressable {
        id: tc
        property var meta
        // A shipped theme's name and description are catalog messages; a
        // theme the person wrote keeps its own words.
        readonly property string themeName: Tr.t(meta.name)
        readonly property string themeAbout: meta.description ? Tr.t(meta.description) : ""
        readonly property var sw: Theme.dark ? meta.dark : meta.light
        width: 200; height: 128
        radius: Theme.radiusLg
        color: sw[0]
        accessibleName: tc.themeName
        accessibleDescription: tc.themeAbout
        e2e: "settings-theme-" + meta.id
        checkable: true
        active: Theme.themeId === meta.id
        checked: active
        onClicked: Bus.act("theme.switch", { theme: tc.meta.id })
        border.width: Theme.themeId === meta.id ? 3 : 1
        border.color: Theme.themeId === meta.id ? Theme.accent : Theme.border
        Behavior on border.color { ColorAnimation { duration: Theme.normal } }
        Rectangle { x: 12; y: 12; width: parent.width - 24; height: 16; radius: 5; color: tc.sw[1] }
        Rectangle { x: 12; y: 36; width: 70; height: 34; radius: 6; color: tc.sw[1] }
        Rectangle { x: 90; y: 36; width: 40; height: 14; radius: 7; color: tc.sw[2] }
        Txt { x: 12; anchors.bottom: parent.bottom; anchors.bottomMargin: 26; text: tc.themeName; color: tc.sw[3]; font.weight: Font.DemiBold }
        Txt { x: 12; anchors.bottom: parent.bottom; anchors.bottomMargin: 8; width: parent.width - 24; text: tc.themeAbout; color: tc.sw[3]; opacity: 0.7; role: "small" }
    }

    component TokenRow: RowLayout {
        id: tr
        property var spec
        // The token's label in the session's language (the catalog has every label).
        readonly property string label: Tr.t(spec.label)
        readonly property var val: Bus.tokens ? Bus.tokens[spec.key] : undefined
        // The number shown while a slider moves, until the daemon answers.
        property real liveNum: typeof val === "number" ? val : 0
        onValChanged: if (typeof val === "number") liveNum = val
        spacing: Theme.s3
        Rectangle { width: 6; height: 6; radius: 3; color: Bus.overridden(tr.spec.key) ? Theme.accent : "transparent" }
        Column {
            Layout.preferredWidth: 240
            Txt { text: tr.label; width: 240; wrapMode: Text.Wrap; elide: Text.ElideNone }
            Txt { text: tr.spec.key; role: "mono"; color: Theme.textMuted; width: 240 }
        }
        // Color.
        Row {
            visible: tr.spec.kind === "color"
            spacing: Theme.s2
            Rectangle {
                width: 30; height: 30; radius: Theme.radiusSm
                color: tr.spec.kind === "color" && tr.val ? (tr.val.length === 9 ? "#" + tr.val.substr(7, 2) + tr.val.substr(1, 6) : tr.val) : "transparent"
                border.width: 1; border.color: Theme.border
            }
            Field {
                width: 140
                accessibleName: tr.label
                text: tr.spec.kind === "color" ? (tr.val || "") : ""
                onAccepted: Bus.setToken(tr.spec.key, text.trim())
            }
        }
        // Number.
        Slider {
            visible: tr.spec.kind === "number"
            Layout.fillWidth: true
            accessibleName: tr.label
            from: tr.spec.min || 0; to: tr.spec.max || 1; stepSize: tr.spec.step || 0
            value: tr.liveNum
            onMoved: v => { tr.liveNum = v; numTimer.v = v; numTimer.restart(); }
            Timer { id: numTimer; property real v; interval: 250; onTriggered: Bus.setToken(tr.spec.key, v) }
        }
        Txt { id: numLive; visible: tr.spec.kind === "number"; text: Math.round(tr.liveNum * 100) / 100; role: "mono"; Layout.preferredWidth: 60 }
        // Bool.
        Btn {
            visible: tr.spec.kind === "bool"
            text: tr.val ? Tr.t("On") : Tr.t("Off"); variant: "outline"; active: tr.val === true
            checkable: true
            accessibleName: tr.label
            onClicked: Bus.setToken(tr.spec.key, !tr.val)
        }
        // Enum.
        NavRow {
            visible: tr.spec.kind === "enum"
            spacing: Theme.s1
            Accessible.name: tr.label
            Repeater {
                model: tr.spec.kind === "enum" ? tr.spec.options : []
                delegate: Btn { required property var modelData; text: Tr.t(modelData); variant: "outline"; checkable: true; active: tr.val === modelData
                    onClicked: Bus.setToken(tr.spec.key, modelData) }
            }
        }
        // Text.
        Field {
            visible: tr.spec.kind === "text"
            accessibleName: tr.label
            Layout.preferredWidth: 220
            text: tr.spec.kind === "text" ? (tr.val || "") : ""
            onAccepted: Bus.setToken(tr.spec.key, text.trim())
        }
        Item { Layout.fillWidth: tr.spec.kind !== "number" }
        Btn {
            visible: Bus.overridden(tr.spec.key)
            text: Tr.t("Reset"); variant: "ghost"
            accessibleName: Tr.t("Reset %1").arg(tr.label)
            onClicked: Bus.act("theme.reset", { tokens: [tr.spec.key] })
        }
    }
}
