import QtQuick
import QtQuick.Layouts
import QtQuick.Effects
import Quickshell
import Quickshell.Wayland
import Quickshell.Widgets
import Quickshell.Services.SystemTray
import Quickshell.Services.Pipewire
import Quickshell.Services.UPower

// The panel: one per screen (or only on the display chosen in Settings,
// Appearance), top or bottom (token panel.position),
// attached to the screen edge across its whole width with a hairline
// toward the windows (panel.style "attached", the default), or the
// floating pill 2 units from the edges (panel.style "floating").
// Keyboard: Ctrl+Alt+Tab or Super+B give the keyboard to the panel of the
// screen with the focused workspace; Left and Right (Tab, Shift+Tab, Home,
// End) move along it, Return or Space press, Menu or Shift+F10 open a
// window's menu, Escape gives the keyboard back. A surface opened from
// here returns to its button when it is closed with Escape.
PanelWindow {
    id: bar
    required property var modelData
    screen: modelData
    // Every display, or the one chosen in Settings, Appearance (Ui
    // panelScreens: never none while a screen is connected). By the
    // Variants' screen (modelData), not the window's own screen property,
    // which showing the window updates (a binding loop at every start).
    visible: Ui.hasPanel(modelData.name)

    readonly property bool top: Theme.panelPosition !== "bottom"
    anchors.top: top
    anchors.bottom: !top
    anchors.left: true
    anchors.right: true
    implicitHeight: Theme.panelZone
    exclusiveZone: Theme.panelZone
    color: "transparent"
    WlrLayershell.namespace: "basalt-panel"
    WlrLayershell.layer: WlrLayer.Top

    // Is this the panel that takes the keyboard?
    // (The focused screen's panel, or the first panel when the focused
    // screen has none.)
    readonly property bool keyboardScreen: Ui.panelScreen === bar.screen.name
    readonly property bool kbd: Ui.panelFocus && !Ui.modal && keyboardScreen
    WlrLayershell.keyboardFocus: kbd ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None
    onKbdChanged: if (kbd) Qt.callLater(() => { Nav.initial(pill, Ui.focusKey); Ui.focusKey = ""; })

    // Open a surface from a panel button: Escape comes back to the button
    // when the panel had the keyboard.
    // A click (or Return while the panel has the keyboard) on this
    // panel: the surface opens on this panel's display.
    function openSurface(surface, key) {
        Ui.clickedOn(bar.screen.name);
        if (Ui.panelFocus) Ui.toggleFrom(surface, "panel", key);
        else Ui.toggle(surface);
    }

    readonly property var spaces: (Bus.desktop.workspaces || []).filter(w => !w.output || w.output === bar.screen.name)

    // For the lab (ipc panelChips): "NUMBER X Y" per workspace chip, its
    // center in the global layout, where a pointer click lands on it.
    function chipCenters() {
        const o = (Bus.desktop.outputs || []).find(o => o.name === bar.screen.name);
        const out = [];
        for (let i = 0; i < chips.count; i++) {
            const it = chips.itemAt(i);
            if (!it || !o) continue;
            const p = it.mapToItem(null, it.width / 2, it.height / 2);
            out.push([it.modelData.index > 0 ? it.modelData.index : it.modelData.name, Math.round(o.rect.x + p.x),
                      Math.round(o.rect.y + (bar.top ? p.y : o.rect.height - bar.height + p.y))].join(" "));
        }
        return out;
    }
    // For the lab: "WINDOW-ID X Y" per window list entry, its center in the global layout.
    function taskCenters() {
        const o = (Bus.desktop.outputs || []).find(o => o.name === bar.screen.name);
        const out = [];
        for (let i = 0; i < taskRepeater.count; i++) {
            const it = taskRepeater.itemAt(i);
            if (!it || !o) continue;
            const p = it.mapToItem(null, it.width / 2, it.height / 2);
            out.push([it.modelData.id, Math.round(o.rect.x + p.x), Math.round(o.rect.y + (bar.top ? p.y : o.rect.height - bar.height + p.y))].join(" "));
        }
        return out;
    }
    Component.onCompleted: {
        const m = Object.assign({}, Ui.barWindows);
        m[screen.name] = bar;
        Ui.barWindows = m;
    }
    Component.onDestruction: {
        const m = Object.assign({}, Ui.barWindows);
        if (m[screen.name] === bar) delete m[screen.name];
        Ui.barWindows = m;
    }
    readonly property var focusedWindow: (Bus.desktop.windows || []).find(w => w.focused)
    // The window list: windows of this screen's visible workspace, then
    // the minimized ones (any screen), in a stable order.
    readonly property var tasks: {
        const shown = (Bus.desktop.workspaces || []).filter(w => w.visible && (!w.output || w.output === bar.screen.name)).map(w => w.id);
        const all = Bus.desktop.windows || [];
        const byId = (a, b) => Number(a.id) - Number(b.id);
        const here = all.filter(w => w.state !== "minimized" && shown.indexOf(w.workspace) >= 0).sort(byId);
        const hidden = all.filter(w => w.state === "minimized").sort(byId);
        return here.concat(hidden);
    }

    // Holds the panel's keyboard focus even when the focused entry goes
    // away (a window closed from its menu), so Escape always works.
    FocusScope {
        id: panelScope
        anchors.fill: parent
        Keys.onPressed: e => {
            if (e.key === Qt.Key_Escape) { Ui.panelFocus = false; e.accepted = true; return; }
            Nav.groupKey(pill, e, "horizontal", 1, true, false);
        }

        Rectangle {
            id: pill
            anchors.fill: parent
            readonly property real margin: Theme.panelFloating ? Theme.s2 : 0
            anchors.leftMargin: margin
            anchors.rightMargin: margin
            anchors.topMargin: bar.top ? margin : 0
            anchors.bottomMargin: bar.top ? 0 : margin
            radius: Theme.panelFloating ? Theme.radiusLg : 0
            // Translucent only where the compositor blurs behind it.
            color: Theme.alpha(Theme.surface, Theme.panelFill)
            border.width: Theme.panelFloating ? 1 : 0
            border.color: Theme.border
            // Attached: one hairline on the side facing the windows (it
            // carries no meaning; the edge alone separates).
            Rectangle {
                visible: !Theme.panelFloating
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.bottom: bar.top ? parent.bottom : undefined
                anchors.top: bar.top ? undefined : parent.top
                height: 1
                color: Theme.border
            }
            Behavior on color { ColorAnimation { duration: Theme.normal; easing.type: Theme.easing } }
            Behavior on radius { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
            Accessible.role: Accessible.ToolBar
            Accessible.name: Tr.t("Panel")

            // Left: launcher, workspaces, focused window.
            RowLayout {
                anchors.left: parent.left
                anchors.leftMargin: Theme.s2
                anchors.verticalCenter: parent.verticalCenter
                spacing: Theme.s1

                Btn {
                    icon: "logo"
                    e2e: "panel-launcher"
                    accessibleName: Tr.t("Applications")
                    iconSize: Theme.panelHeight * 0.55
                    implicitHeight: Theme.panelHeight - Theme.s2
                    implicitWidth: implicitHeight
                    active: Ui.launcher
                    onClicked: bar.openSurface("launcher", e2e)
                }

                Row {
                    spacing: Theme.s1
                    Repeater {
                        id: chips
                        model: bar.spaces
                        delegate: Pressable {
                            required property var modelData
                            readonly property bool on: modelData.focused || (modelData.visible && bar.spaces.length > 1 && false)
                            navKey: "panel-ws-" + modelData.id
                            accessibleName: Tr.t("Workspace %1").arg(modelData.index > 0 ? modelData.index : modelData.name)
                            checkable: true
                            checked: on
                            onClicked: Bus.act("workspace.switch", { workspace: modelData.id })
                            // Neutral chips: the current workspace is a
                            // quiet fact, not an alert; the accent stays for
                            // what needs the person.
                            height: Theme.panelHeight - Theme.s3
                            width: height
                            radius: Math.min(Theme.radiusSm, height / 2)
                            color: on ? Theme.alpha(Theme.text, 0.12) : (hovered ? Theme.hover : "transparent")
                            border.width: modelData.windows > 0 && !on ? 1 : 0
                            border.color: Theme.border
                            Behavior on color { ColorAnimation { duration: Theme.fast } }
                            Txt {
                                anchors.centerIn: parent
                                text: modelData.index > 0 ? modelData.index : modelData.name
                                role: "small"
                                font.weight: Font.DemiBold
                                color: parent.on ? Theme.text : Theme.textMuted
                            }
                        }
                    }
                }

                // Window list (taskbar): the windows of the workspace shown on
                // this screen, then the minimized ones. Click: focus, or
                // minimize the focused one, or restore a minimized one; middle
                // click closes; right click opens the window menu. Hovering an
                // entry shows a close button, so any window can be closed with
                // the mouse, also one without a title bar of its own (X11 apps
                // on niri) or with a compositor title bar (sway cannot draw
                // buttons on it).
                //
                // It never reaches the clock in the middle: entries shrink
                // down to their icon, and when even icons do not fit the list
                // is clipped before the clock and scrolls (mouse wheel, drag),
                // keeping the focused window in view. Before, entries stopped
                // shrinking at a minimum width and many windows ran under the
                // clock. Every entry stays a keyboard stop (a Row of
                // Pressables, all created, in order, unlike a ListView's
                // delegates): Left and Right reach the ones scrolled out, and
                // Nav.reveal scrolls the list to the entry with the focus.
                Flickable {
                    id: taskbar
                    clip: true
                    flickableDirection: Flickable.HorizontalFlick
                    boundsBehavior: Flickable.StopAtBounds
                    interactive: contentWidth > width
                    // Room around the entries for the focus ring, which the
                    // clip would cut otherwise.
                    readonly property real pad: Theme.focusWidth + Theme.focusOffset
                    readonly property int count0: bar.tasks.length
                    readonly property real spacing: Theme.s1
                    // Room up to the clock (x: where the list starts in the
                    // left group, which starts Theme.s2 into the panel),
                    // keeping 12 px between the groups.
                    readonly property real maxWidth: Math.max(0, pill.width / 2 - clockBox.width / 2 - Theme.s3 - Theme.s2 - x)
                    // Entries: 32 px tall, at most 200 px wide; an
                    // icon-only entry is square.
                    readonly property real itemHeight: Theme.panelHeight - Theme.s2
                    readonly property real minItem: itemHeight
                    readonly property real itemWidth: count0 > 0
                        ? Math.max(minItem, Math.min(200, (maxWidth - 2 * pad - spacing * (count0 - 1)) / count0))
                        : 0
                    readonly property real wanted: count0 > 0 ? count0 * itemWidth + spacing * (count0 - 1) + 2 * pad : 0
                    Layout.preferredWidth: Math.min(maxWidth, wanted)
                    Layout.preferredHeight: itemHeight + 2 * pad
                    contentWidth: taskRow.width + 2 * pad
                    contentHeight: height
                    // Scroll so item (an entry) is in view.
                    function ensureVisible(item) {
                        if (!item) return;
                        const max = Math.max(0, contentWidth - width);
                        const left = item.x, right = item.x + item.width + 2 * pad;
                        if (left < contentX) contentX = Math.max(0, left);
                        else if (right > contentX + width) contentX = Math.min(max, right - width);
                    }
                    // The focused window's entry stays in view, after the
                    // entries are laid out (a new window changes the list and
                    // the focus at once).
                    readonly property int focusedIndex: bar.tasks.findIndex(w => w.focused)
                    function showFocused() {
                        if (focusedIndex >= 0) ensureVisible(taskRepeater.itemAt(focusedIndex));
                        else if (contentX > Math.max(0, contentWidth - width)) contentX = Math.max(0, contentWidth - width);
                    }
                    onFocusedIndexChanged: Qt.callLater(showFocused)
                    onContentWidthChanged: Qt.callLater(showFocused)
                    onWidthChanged: Qt.callLater(showFocused)
                    WheelHandler {
                        acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
                        onWheel: event => {
                            const d = event.angleDelta.y !== 0 ? event.angleDelta.y : event.angleDelta.x;
                            const max = Math.max(0, taskbar.contentWidth - taskbar.width);
                            taskbar.contentX = Math.max(0, Math.min(max, taskbar.contentX - d));
                        }
                    }
                    Row {
                        id: taskRow
                        x: taskbar.pad
                        y: taskbar.pad
                        spacing: taskbar.spacing
                        Repeater {
                            id: taskRepeater
                            model: bar.tasks
                            delegate: Pressable {
                                id: task
                                required property var modelData
                                e2e: "task"
                                navKey: "task-" + modelData.id
                                readonly property bool min: modelData.state === "minimized"
                                // Quickshell reads the desktop entries in the
                                // background: look again when they change, or a
                                // restart with windows open keeps generic icons.
                                // The daemon names the window's application
                                // (app, the dock's matcher): Quickshell names
                                // every window of its programs org.quickshell,
                                // Settings' and the installer's alike.
                                readonly property var entry: { DesktopEntries.applications.values; return DesktopEntries.heuristicLookup(modelData.app || modelData.app_id || ""); }
                                // A Quickshell window no entry claims: the
                                // shell's own (Settings' icon, as before).
                                readonly property string iconName: !modelData.app && modelData.app_id === "org.quickshell" ? "preferences-system" : (entry ? entry.icon : "")
                                accessibleName: (modelData.title || (entry ? entry.name : modelData.app_id)) + (min ? ", " + Tr.t("minimized") : "")
                                checkable: true
                                checked: modelData.focused
                                contextMenu: true
                                acceptedButtons: Qt.LeftButton | Qt.MiddleButton | Qt.RightButton
                                height: taskbar.itemHeight
                                width: taskbar.itemWidth
                                radius: Theme.radiusSm
                                color: modelData.focused ? Theme.alpha(Theme.text, 0.08) : (task.hot ? Theme.hover : "transparent")
                                onMiddleClicked: Bus.act("window.close", { window: modelData.id })
                                onMenuRequested: {
                                    // A right click: at the pointer. The Menu key:
                                    // under the entry (above it on a bottom panel;
                                    // the menu flips up when it does not fit).
                                    const w = task.modelData;
                                    const mouse = task.menuPoint.x >= 0;
                                    const p = mouse ? task.mapToItem(bar.contentItem, task.menuPoint.x, task.menuPoint.y)
                                                    : task.mapToItem(bar.contentItem, 0, bar.top ? task.height + Theme.s2 : -Theme.s2);
                                    const o = (Bus.desktop.outputs || []).find(o => o.name === bar.screen.name);
                                    // The panel's own top on its screen (bottom panel: the screen minus its height).
                                    const top = bar.top ? 0 : bar.screen.height - bar.height;
                                    Ui.openWindowMenu(w.id, (o ? o.rect.x : 0) + p.x, (o ? o.rect.y : 0) + top + p.y,
                                                      Ui.panelFocus ? "panel" : "", task.navKey, mouse ? "pointer" : "anchor");
                                }
                                onClicked: {
                                    const w = task.modelData;
                                    if (task.min) Bus.act("window.set_state", { window: w.id, state: "normal" });
                                    else if (w.focused) Bus.act("window.set_state", { window: w.id, state: "minimized" });
                                    else Bus.act("window.focus", { window: w.id });
                                }
                                Behavior on color { ColorAnimation { duration: Theme.fast } }
                                // The focused window: an underline across the
                                // entry in the accent as a foreground (3:1).
                                Rectangle {
                                    visible: task.modelData.focused
                                    anchors.bottom: parent.bottom
                                    anchors.horizontalCenter: parent.horizontalCenter
                                    width: Math.max(0, parent.width - 10)
                                    height: 2
                                    radius: 1
                                    color: Theme.accentFg
                                }
                                readonly property bool hot: task.hovered || closeMa.containsMouse
                                // Room for the close button, shown on hover when the
                                // entry is wide enough for a title.
                                readonly property bool showClose: hot && width > Theme.fontSize * 6
                                // Too narrow for a title: the icon alone,
                                // centered, no larger than the entry.
                                readonly property real iconSize: Math.min(16, height - Theme.s1)
                                readonly property bool iconOnly: width < 10 * 2 + Theme.s2 + iconSize + Theme.fontSize * 2
                                Row {
                                    anchors.fill: parent
                                    anchors.leftMargin: task.iconOnly ? Math.max(0, (task.width - task.iconSize) / 2) : 10
                                    anchors.rightMargin: task.showClose ? closeBtn.width + Theme.s1 : (task.iconOnly ? 0 : 10)
                                    spacing: Theme.s2
                                    IconImage {
                                        anchors.verticalCenter: parent.verticalCenter
                                        implicitSize: task.iconSize
                                        source: Quickshell.iconPath(task.iconName, "application-x-executable")
                                        opacity: task.min ? 0.55 : 1
                                    }
                                    Txt {
                                        anchors.verticalCenter: parent.verticalCenter
                                        width: parent.width - task.iconSize - parent.spacing
                                        visible: !task.iconOnly
                                        text: task.modelData.title || (task.entry ? task.entry.name : task.modelData.app_id)
                                        role: "small"
                                        font.weight: Font.Medium
                                        color: task.min || !task.modelData.focused ? Theme.textMuted : Theme.text
                                        font.italic: task.min
                                    }
                                }
                                // Close button (hover). Declared after the entry's
                                // MouseArea so it takes the click.
                                Rectangle {
                                    id: closeBtn
                                    property string e2e: "task-close"
                                    visible: task.showClose
                                    anchors.right: parent.right
                                    anchors.rightMargin: Theme.s1
                                    anchors.verticalCenter: parent.verticalCenter
                                    width: Theme.fontSize * 1.7
                                    height: width
                                    radius: width / 2
                                    color: closeMa.pressed ? Theme.pressed : (closeMa.containsMouse ? Theme.hover : "transparent")
                                    Icon {
                                        anchors.centerIn: parent
                                        name: "close"
                                        size: Theme.fontSize * 1.05
                                        color: closeMa.containsMouse ? Theme.danger : Theme.textMuted
                                    }
                                    MouseArea {
                                        id: closeMa
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: Bus.act("window.close", { window: task.modelData.id })
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Center: the clock. It opens the calendar (CalendarPopover.qml),
            // whose "Date and time settings" opens Settings on that page;
            // the notifications have the bell on the right.
            Pressable {
                id: clockBox
                anchors.centerIn: parent
                width: clockText.implicitWidth + Theme.s4
                height: Theme.panelHeight - Theme.s2
                radius: Theme.radiusSm
                e2e: "panel-clock"
                accessibleName: Tr.t("%1, calendar").arg(loc.toString(now, Locale.LongFormat))
                color: hovered || Ui.calendar ? Theme.hover : "transparent"
                active: Ui.calendar
                onClicked: bar.openSurface("calendar", e2e)
                SystemClock { id: clock; precision: SystemClock.Minutes; onDateChanged: clockBox.now = date }
                // The time shown: the clock's minute, or right away after the
                // person changed the date, the time or the time zone (the
                // daemon's "datetime" event; the clock alone would wait for
                // its next minute).
                property date now: new Date()
                Connections {
                    target: Bus
                    function onEvent(name, data) { if (name === "datetime") clockBox.now = new Date(); }
                }
                // The session's locale: day and month names in its language,
                // the day before or after the month as its short date has
                // it, and its clock (24 h or AM/PM).
                readonly property var loc: Qt.locale()
                readonly property string dayFirst: {
                    const f = loc.dateFormat(Locale.ShortFormat);
                    return f.indexOf("d") < f.indexOf("M") ? "ddd d MMM" : "ddd MMM d";
                }
                Txt {
                    id: clockText
                    anchors.centerIn: parent
                    text: clockBox.loc.toString(clockBox.now, clockBox.dayFirst) + "  " + clockBox.loc.toString(clockBox.now, clockBox.loc.timeFormat(Locale.ShortFormat))
                    font.weight: Font.Medium
                }
            }

            // Right: assistant, tray, status, notifications, quick settings.
            RowLayout {
                anchors.right: parent.right
                anchors.rightMargin: Theme.s2
                anchors.verticalCenter: parent.verticalCenter
                spacing: Theme.s1

                Btn {
                    id: askBtn
                    icon: "spark"
                    text: Tr.t("Ask")
                    e2e: "panel-ask"
                    accessibleName: Tr.t("Ask the system")
                    implicitHeight: Theme.panelHeight - Theme.s2
                    active: Ui.commandBar
                    onClicked: bar.openSurface("commandbar", e2e)
                }

                // Push to talk: hold the button (or Super+V) and speak; release
                // to send. The microphone is open only while it is held.
                // From the keyboard (Return or Space) it works as press to
                // start and stop: press again to send.
                Pressable {
                    id: ptt
                    visible: Bus.voice.enabled
                    readonly property string st: Bus.voice.state || "idle"
                    e2e: "panel-mic"
                    accessibleName: Tr.t("Push to talk")
                    accessibleDescription: Tr.t("Hold to speak to the assistant, or press Return to start and again to stop")
                    checkable: true
                    checked: st === "listening"
                    implicitHeight: Theme.panelHeight - Theme.s2
                    implicitWidth: implicitHeight
                    radius: Theme.radiusSm
                    color: st === "listening" ? Theme.danger : (st === "transcribing" || st === "thinking" || st === "speaking" ? Theme.accentSoft
                           : (hovered ? Theme.hover : "transparent"))
                    // Down and up, like the key: in "press to start and
                    // stop" the daemon ignores the up and the next click stops.
                    property bool held: false
                    onPressedChanged: {
                        if (pressed) { held = true; Bus.voicePress(false); }
                        else if (held) { held = false; Bus.voiceRelease(); }
                    }
                    onClicked: if (Ui.focusVisible) Bus.voicePress(true)
                    Behavior on color { ColorAnimation { duration: Theme.fast } }
                    Icon {
                        anchors.centerIn: parent
                        name: "mic"
                        size: Theme.panelHeight * 0.5
                        color: ptt.st === "listening" ? "#ffffff" : (ptt.st === "idle" || ptt.st === "error" ? Theme.text : Theme.accent)
                    }
                }

                // Scopes the person gave the read-only skills (folders, mail,
                // sites), while they last. Click: the list, with End buttons.
                Btn {
                    visible: Bus.grants.length > 0
                    icon: "shield"
                    e2e: "panel-grants"
                    text: Bus.grants.length === 1 ? Bus.grants[0].label : Tr.n("%1 permission", "%1 permissions", Bus.grants.length)
                    implicitHeight: Theme.panelHeight - Theme.s2
                    onClicked: bar.openSurface("commandbar", e2e)
                }

                // An agent in control: who, and Stop.
                Btn {
                    visible: Bus.control !== null
                    icon: "spark"
                    text: Tr.t("Agent in control")
                    variant: "danger"
                    e2e: "panel-agent-stop"
                    accessibleName: Tr.t("Agent in control: stop it")
                    implicitHeight: Theme.panelHeight - Theme.s2
                    onClicked: Bus.stopControl()
                }

                // StatusNotifierItem tray.
                Row {
                    spacing: Theme.s1
                    Repeater {
                        model: SystemTray.items
                        delegate: Pressable {
                            id: trayItem
                            required property var modelData
                            width: Theme.panelHeight - Theme.s2
                            height: width
                            radius: Theme.radiusSm
                            navKey: "tray-" + modelData.id
                            accessibleName: modelData.tooltipTitle || modelData.title || modelData.id
                            contextMenu: modelData.hasMenu
                            color: hovered ? Theme.hover : "transparent"
                            function showMenu() {
                                const p = trayItem.mapToItem(bar.contentItem, 0, trayItem.height);
                                modelData.display(bar, p.x, p.y);
                            }
                            onClicked: { if (modelData.onlyMenu) trayItem.showMenu(); else modelData.activate(); }
                            onMenuRequested: trayItem.showMenu()
                            // The theme icon the item names, if any. Apps in a
                            // Flatpak name icons their sandbox has but the
                            // host theme lacks (VLC names "vlc"; Flatpak
                            // exports only "org.videolan.VLC"), which drew
                            // the missing-icon checkerboard: then the icon of
                            // the app's launcher is used. Symbolic icons
                            // (Telegram) are drawn in the panel's text color,
                            // not their dark default.
                            readonly property string themeName: {
                                const u = String(modelData.icon || "");
                                return u.startsWith("image://icon/") ? decodeURIComponent(u.substring(13).split("?")[0]) : "";
                            }
                            // Items that ship their own icon directory
                            // (IconThemePath, "?path=": JetBrains Toolbox) are
                            // found there.
                            readonly property bool missing: themeName !== "" && !themeName.startsWith("/")
                                && String(modelData.icon).indexOf("path=") < 0 && Quickshell.iconPath(themeName, true) === ""
                            readonly property var entry: { DesktopEntries.applications.values; return missing ? DesktopEntries.heuristicLookup(modelData.id || themeName) : null; }
                            readonly property bool symbolic: !missing && themeName.endsWith("-symbolic")
                            IconImage {
                                anchors.centerIn: parent
                                implicitSize: 18
                                source: trayItem.missing
                                    ? Quickshell.iconPath(trayItem.entry ? trayItem.entry.icon : "", "application-x-executable")
                                    : trayItem.modelData.icon
                                layer.enabled: trayItem.symbolic
                                layer.effect: MultiEffect {
                                    // White first, then the text color
                                    // (colorization keeps the dark luminance).
                                    brightness: 1.0
                                    colorization: 1.0
                                    colorizationColor: Theme.text
                                }
                            }
                        }
                    }
                }

                // The keyboard layout in use, when there is more than one:
                // click (or Return) switches to the next, as Super+Shift+Space.
                Pressable {
                    id: kbdInd
                    readonly property var kb: Bus.keyboard || ({ labels: [], current: 0 })
                    readonly property var labels: kb.labels || []
                    readonly property string label: labels.length > 0 ? labels[Math.max(0, Math.min(kb.current || 0, labels.length - 1))] : ""
                    visible: labels.length > 1
                    e2e: "panel-keyboard"
                    accessibleName: Tr.t("Keyboard layout: %1").arg(label)
                    accessibleDescription: Tr.t("Press to switch to the next layout")
                    implicitHeight: Theme.panelHeight - Theme.s2
                    implicitWidth: kbdLabel.implicitWidth + Theme.s3
                    radius: Theme.radiusSm
                    color: hovered ? Theme.hover : "transparent"
                    onClicked: Bus.switchLayout()
                    Txt { id: kbdLabel; anchors.centerIn: parent; text: kbdInd.label; role: "small"; font.weight: Font.DemiBold }
                }

                // The network and VPNs: its own popover.
                NetworkIndicator { height: Theme.panelHeight - Theme.s2; onOpen: bar.openSurface("network", "panel-network") }
                // Bluetooth, while it is on: its own popover.
                BluetoothIndicator { height: Theme.panelHeight - Theme.s2; onOpen: bar.openSurface("bluetooth", "panel-bluetooth") }
                StatusIcons { height: Theme.panelHeight - Theme.s2; onOpen: bar.openSurface("quicksettings", "panel-status") }

                // Notifications and activity. The count is what waits for the
                // person's decision (shell and assistant proposals); a report
                // with nothing to apply is read, not decided, so it does not
                // count. With something waiting the bell opens the activity,
                // where those requests are.
                Btn {
                    id: bellBtn
                    icon: "bell"
                    e2e: "panel-notifications"
                    readonly property int waiting: Bus.pending.length + Bus.assistantPending.filter(p => !p.report_only && !p.stale).length
                    accessibleName: waiting > 0 ? Tr.n("Notifications, %1 request waiting", "Notifications, %1 requests waiting", waiting)
                        : (Notifs.unread > 0 ? Tr.n("Notifications, %1 new", "Notifications, %1 new", Notifs.unread) : Tr.t("Notifications"))
                    implicitHeight: Theme.panelHeight - Theme.s2
                    implicitWidth: implicitHeight
                    active: Ui.drawer
                    // A second press closes the drawer on whichever tab it shows.
                    onClicked: {
                        const surface = Ui.drawer ? Ui.drawerTab : (waiting > 0 ? "activity" : "notifications");
                        if (surface === "activity" && !Ui.drawer) Bus.refreshAssistant();
                        bar.openSurface(surface, e2e);
                    }
                    Rectangle {
                        readonly property int n: bellBtn.waiting
                        visible: n > 0
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.rightMargin: -2
                        anchors.topMargin: -2
                        width: Math.max(height, waitBadge.implicitWidth + 6)
                        height: Theme.fontSmall * 1.6
                        radius: height / 2
                        color: Theme.warning
                        Txt { id: waitBadge; anchors.centerIn: parent; text: parent.n; role: "small"; color: "#1b1b1b"; font.weight: Font.Bold }
                    }
                    Rectangle {
                        visible: Notifs.unread > 0 && bellBtn.waiting === 0
                        width: 8; height: 8; radius: 4
                        color: Theme.accent
                        anchors.right: parent.right; anchors.top: parent.top; anchors.margins: 5
                    }
                }
                Btn {
                    icon: "sliders"
                    e2e: "panel-quicksettings"
                    accessibleName: Tr.t("Quick settings")
                    implicitHeight: Theme.panelHeight - Theme.s2
                    implicitWidth: implicitHeight
                    active: Ui.quickSettings
                    onClicked: bar.openSurface("quicksettings", e2e)
                }
                // Lock, log out, suspend, restart, power off (Super+Shift+E).
                Btn {
                    icon: "power"
                    e2e: "panel-power"
                    accessibleName: Tr.t("Power")
                    implicitHeight: Theme.panelHeight - Theme.s2
                    implicitWidth: implicitHeight
                    active: Ui.powerMenu
                    onClicked: bar.openSurface("power", e2e)
                }
            }
        }
    }
}
