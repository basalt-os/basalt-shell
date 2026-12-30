import QtQuick
import Quickshell
import Quickshell.Wayland
import Quickshell.Widgets
import "dock.js" as D

// The dock: the person's pinned applications, then the running ones,
// and a button for every application (the launcher). One per display, or
// only on the display chosen in Settings, Dock; at the bottom (the
// default), left or right; always shown with its space reserved, or
// hidden while a window overlaps it. The daemon owns the model and the
// rules (internal/dock, internal/shell/dock.go): which window belongs to
// which application, and what a click does.
//
// Mouse: click starts the app, or focuses its window used last, goes to
// its next window, or minimizes its only one when it has the focus;
// middle click opens a new window; right click opens the menu (windows,
// new window, the app's actions, pin or unpin, move, close); a pinned
// icon dragged along the dock moves it. Keyboard: Ctrl+Alt+Tab twice (the
// panel, then the dock), Left and Right (Up and Down on a side), Return
// or Space press, Menu or Shift+F10 open the menu, Escape gives the
// keyboard back; Super+Alt+1 to 9 press the first nine icons from
// anywhere. Under a fullscreen window the compositor hides it (top
// layer), and the panel keeps its own space (the dock sits inside what
// the panel leaves).
PanelWindow {
    id: win
    required property var modelData
    screen: modelData

    readonly property var st: Bus.dock || ({})
    readonly property string pos: st.position || "bottom"
    readonly property string mode: st.visibility || "off"
    readonly property bool vertical: pos !== "bottom"
    readonly property var screenNames: {
        const list = Quickshell.screens, out = [];
        for (let i = 0; i < list.length; i++) out.push(list[i].name);
        return out;
    }
    // By the Variants' screen (modelData), not the window's own screen
    // property: showing the window updates that one, which re-ran this
    // binding while its own change was being applied (a binding loop
    // logged whenever the dock's settings changed, e.g. opening Settings).
    readonly property bool wanted: Bus.ready && mode !== "off" && D.showOn(screenNames, st.display || "").indexOf(modelData.name) >= 0
    visible: wanted

    readonly property var items: st.items || []
    readonly property var groups: D.split(items)
    // The icons and the applications button.
    readonly property int count: items.length + 1
    readonly property real sepSpace: Theme.s2 + 1
    readonly property int seps: (groups.pinned.length > 0 && groups.running.length > 0 ? 1 : 0) + (items.length > 0 ? 1 : 0)
    // The panel's zone on this screen (none where the panel is not shown).
    readonly property real panelHere: Ui.hasPanel(screen.name) ? Theme.panelZone : 0
    readonly property real avail: (vertical ? screen.height - panelHere : screen.width) - Theme.s6 * 2 - seps * sepSpace
    readonly property var f: D.fit(count, st.icon_size || 48, avail)
    // The gap to the screen edge (Settings, Dock): 0 is flush, 8 the
    // look it always had. Older daemons do not send it.
    readonly property real margin: st.edge_gap !== undefined ? st.edge_gap : Theme.s2
    readonly property bool flush: margin < 1
    readonly property real thick: f.cell + 2 * f.strip
    readonly property real length: f.length + seps * sepSpace
    // Room beside the strip for an icon's name (input passes through it).
    readonly property real tipRoom: vertical ? 280 : Theme.fontSize * 4.5

    anchors.bottom: pos === "bottom"
    anchors.left: pos === "left"
    anchors.right: pos === "right"
    implicitWidth: vertical ? margin + thick + tipRoom : length + 320
    implicitHeight: vertical ? length : margin + thick + tipRoom
    color: "transparent"
    // Normal: inside what the panel leaves. The space is reserved only
    // when the dock is always shown.
    exclusionMode: ExclusionMode.Normal
    exclusiveZone: mode === "always" ? Math.ceil(margin + thick) : 0
    WlrLayershell.layer: WlrLayer.Top
    WlrLayershell.namespace: "basalt-dock"

    // The keyboard: the dock of the screen with the focused workspace (or
    // the only dock).
    readonly property bool keyboardScreen: {
        if ((st.display || "") !== "") return true;
        const ws = (Bus.desktop.workspaces || []).find(w => w.focused);
        if (ws && ws.output) return ws.output === screen.name;
        return screenNames.length > 0 && screenNames[0] === screen.name;
    }
    readonly property bool kbd: Ui.dockFocus && !Ui.modal && keyboardScreen && visible
    WlrLayershell.keyboardFocus: kbd ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None
    onKbdChanged: if (kbd) Qt.callLater(() => { Nav.initial(group, Ui.focusKey); Ui.focusKey = ""; })

    // Auto hide: hidden while a window of this screen's workspace overlaps
    // the strip and nobody uses the dock; the pointer at the screen edge
    // (over the strip's place) brings it back.
    readonly property var output: (Bus.desktop.outputs || []).find(o => o.name === screen.name) || null
    readonly property var shownSpaces: (Bus.desktop.workspaces || []).filter(w => w.visible && w.output === screen.name).map(w => w.id)
    readonly property var reserved: ({ top: Theme.panelPosition !== "bottom" ? panelHere : 0, bottom: Theme.panelPosition === "bottom" ? panelHere : 0 })
    readonly property bool overlap: output !== null && D.overlaps(D.rect(pos, output.rect, length, thick, margin, reserved), Bus.desktop.windows || [], shownSpaces)
    property bool dragging: false
    readonly property bool menuHere: Ui.dockMenu !== null && Ui.dockMenu.screen === screen.name
    readonly property bool wantHidden: D.hidden(mode, { overlap: overlap, hovered: hov.hovered, menu: menuHere, keyboard: kbd, dragging: dragging })
    property bool hidden: false
    onWantHiddenChanged: {
        if (wantHidden) hideTimer.restart();
        else { hideTimer.stop(); hidden = false; }
    }
    Timer { id: hideTimer; interval: 700; onTriggered: win.hidden = win.wantHidden }
    Component.onCompleted: {
        hidden = wantHidden;
        const m = Object.assign({}, Ui.dockWindows);
        m[screen.name] = win;
        Ui.dockWindows = m;
    }

    // For the lab (ipc docks): shown or hidden, per screen.
    readonly property string stateName: !visible ? "" : (hidden ? "hidden" : "shown")
    onStateNameChanged: Ui.setDockState(screen.name, stateName)
    Component.onDestruction: {
        Ui.setDockState(screen.name, "");
        const m = Object.assign({}, Ui.dockWindows);
        if (m[screen.name] === win) delete m[screen.name];
        Ui.dockWindows = m;
    }

    // For the lab (ipc dockIcons): "ID X Y" per icon, its center in the
    // global layout. The surface sits on its edge, centered along it in
    // what the panel leaves (as layer shell places it).
    function iconCenters() {
        const o = output;
        if (!o) return [];
        const r = o.rect;
        let sx, sy;
        if (pos === "bottom") {
            sx = r.x + (r.width - width) / 2;
            sy = r.y + r.height - reserved.bottom - height;
        } else {
            const h = r.height - reserved.top - reserved.bottom;
            sy = r.y + reserved.top + (h - height) / 2;
            sx = pos === "left" ? r.x : r.x + r.width - width;
        }
        const out = [];
        const kids = group.children;
        for (let i = 0; i < kids.length; i++) {
            const c = kids[i];
            if (!c || !c.visible || c.navigable !== true) continue;
            const p = c.mapToItem(root, c.width / 2, c.height / 2);
            out.push((c.it ? c.it.id : c.e2e) + " " + Math.round(sx + p.x) + " " + Math.round(sy + p.y));
        }
        return out;
    }

    // Input only on the strip (and the gap to the screen edge), or on a
    // thin line at the edge while hidden.
    mask: Region { item: win.hidden ? edgeLine : hit }

    // How far the strip slides out of the screen while hidden.
    property real slide: hidden ? margin + thick + 2 : 0
    Behavior on slide { NumberAnimation { duration: Theme.animate ? Theme.normal : 0; easing.type: Theme.easing } }

    function iconOf(it) {
        if (it.icon && Quickshell.iconPath(it.icon, true) !== "") return Quickshell.iconPath(it.icon, true);
        if (!it.entry) {
            DesktopEntries.applications.values; // read in the background
            const e = DesktopEntries.heuristicLookup(String(it.id).replace(/^window:/, ""));
            if (e && e.icon) return Quickshell.iconPath(e.icon, "application-x-executable");
        }
        return Quickshell.iconPath(it.icon || "", "application-x-executable");
    }
    // An icon's menu, placed by the icon's center along the edge.
    function openMenu(icon) {
        const c = icon.mapToItem(card, icon.width / 2, icon.height / 2);
        const offset = vertical ? c.y - card.height / 2 : c.x - card.width / 2;
        Ui.openDockMenu(icon.it.id, screen.name, offset, icon.navKey);
    }
    // The icon under the pointer comes from the dock's one HoverHandler
    // (hov, on the whole window), not from each icon's own MouseArea: an
    // icon's containsMouse can stay true while the pointer is elsewhere.
    // The dock's model changes when a window opens or closes, the
    // Repeaters make new icons, and the pointer that did not move is
    // matched against them while they are still being laid out (seen in
    // the lab: a window opening under the pointer resting on one icon left
    // another highlighted, with its name shown); a jump of the pointer
    // moves the one HoverHandler to the new place in one event. pointed
    // is true for the icon whose box holds the pointer now, re-read when
    // the pointer, the icon or the strip move.
    readonly property real layoutKey: card.x + card.y + card.width + card.height + group.x + group.y
    function pointerOver(item) {
        if (!hov.hovered || !item || !item.visible) return false;
        const p = item.mapFromItem(root, hov.point.position.x, hov.point.position.y);
        return p.x >= 0 && p.y >= 0 && p.x < item.width && p.y < item.height;
    }
    // The name beside the icon under the pointer, else beside the one with
    // the keyboard focus (while the focus ring shows). Derived, not set by
    // change signals: new icons are all made at the strip's start before
    // the Grid places them, so a signal per icon would name the last one
    // made, not the one under the pointer.
    property Item tipFor: null
    readonly property Item pointedIcon: {
        const kids = group.children;
        for (let i = 0; i < kids.length; i++) {
            const c = kids[i];
            if (c && c.visible && c.pointed === true) return c;
        }
        return null;
    }
    readonly property Item tipTarget: pointedIcon !== null ? pointedIcon
        : (tipFor !== null && tipFor.activeFocus && Ui.focusVisible ? tipFor : null)
    // For the lab: the name shown beside an icon now, "" when none.
    function tipShown() { return tip.visible ? tipText.text : ""; }
    // For the lab: the icons that show the hover highlight now (their ID,
    // or the e2e name of the applications button).
    function hoveredIcons() {
        const out = [];
        const kids = group.children;
        for (let i = 0; i < kids.length; i++) {
            const c = kids[i];
            if (c && c.visible && c.navigable === true && c.pointed) out.push(c.it ? c.it.id : c.e2e);
        }
        return out;
    }

    Item {
        id: root
        anchors.fill: parent
        HoverHandler { id: hov }

        // Where input reaches the dock: the strip and the gap to the edge.
        Item {
            id: hit
            x: win.pos === "bottom" ? card.x : (win.pos === "left" ? 0 : win.width - win.margin - win.thick)
            y: win.pos === "bottom" ? win.height - win.margin - win.thick : card.y
            width: win.vertical ? win.margin + win.thick : card.width
            height: win.vertical ? card.height : win.margin + win.thick
        }
        Item {
            id: edgeLine
            x: win.pos === "right" ? win.width - 2 : (win.pos === "left" ? 0 : card.x)
            y: win.pos === "bottom" ? win.height - 2 : card.y
            width: win.vertical ? 2 : card.width
            height: win.vertical ? card.height : 2
        }

        Rectangle {
            id: card
            width: win.vertical ? win.thick : win.length
            height: win.vertical ? win.length : win.thick
            x: win.pos === "bottom" ? (win.width - width) / 2 : (win.pos === "left" ? win.margin - win.slide : win.width - win.margin - win.thick + win.slide)
            y: win.pos === "bottom" ? win.height - win.margin - win.thick + win.slide : (win.height - height) / 2
            // Flush with the edge, the corners on the edge are square (a
            // strip that grows out of the screen edge), the others round.
            radius: Theme.radiusLg
            topLeftRadius: win.flush && (win.pos === "left") ? 0 : Theme.radiusLg
            bottomLeftRadius: win.flush && (win.pos === "left" || win.pos === "bottom") ? 0 : Theme.radiusLg
            topRightRadius: win.flush && (win.pos === "right") ? 0 : Theme.radiusLg
            bottomRightRadius: win.flush && (win.pos === "right" || win.pos === "bottom") ? 0 : Theme.radiusLg
            color: Theme.alpha(Theme.surface, Theme.panelFill)
            border.width: 1
            border.color: Theme.border
            opacity: win.hidden ? 0 : 1
            Behavior on opacity { NumberAnimation { duration: Theme.animate ? Theme.normal : 0 } }
            Accessible.role: Accessible.ToolBar
            Accessible.name: Tr.t("Dock")

            Grid {
                id: group
                // One Tab stop; arrows along the dock (Nav, roving stop).
                property bool navRoving: true
                property Item tabStop: null
                anchors.centerIn: parent
                columns: win.vertical ? 1 : 9999
                spacing: 0
                Keys.onPressed: e => {
                    if (e.key === Qt.Key_Escape) { Ui.dismiss(); e.accepted = true; return; }
                    Nav.groupKey(group, e, win.vertical ? "vertical" : "horizontal", 1, true, false);
                }

                Repeater {
                    model: win.groups.pinned
                    delegate: DockIcon { dock: win; pinIndex: index; pinCount: win.groups.pinned.length }
                }
                Item {
                    visible: win.groups.pinned.length > 0 && win.groups.running.length > 0
                    width: win.vertical ? win.f.cell : win.sepSpace
                    height: win.vertical ? win.sepSpace : win.f.cell
                    Rectangle {
                        anchors.centerIn: parent
                        width: win.vertical ? win.f.icon * 0.6 : 1
                        height: win.vertical ? 1 : win.f.icon * 0.6
                        color: Theme.border
                    }
                }
                Repeater {
                    model: win.groups.running
                    delegate: DockIcon { dock: win; pinIndex: -1; pinCount: 0 }
                }
                Item {
                    visible: win.items.length > 0
                    width: win.vertical ? win.f.cell : win.sepSpace
                    height: win.vertical ? win.sepSpace : win.f.cell
                    Rectangle {
                        anchors.centerIn: parent
                        width: win.vertical ? win.f.icon * 0.6 : 1
                        height: win.vertical ? 1 : win.f.icon * 0.6
                        color: Theme.border
                    }
                }
                // Every application: the launcher.
                Pressable {
                    id: appsBtn
                    e2e: "dock-apps"
                    accessibleName: Tr.t("Show applications")
                    width: win.f.cell
                    height: win.f.cell
                    radius: Theme.radiusMd
                    readonly property bool pointed: { win.layoutKey; x; y; width; height; return win.pointerOver(appsBtn); }
                    color: Ui.launcher ? Theme.accentSoft : (pointed ? Theme.hover : "transparent")
                    onClicked: {
                        if (Ui.launcher) Ui.closeAll();
                        else if (Ui.dockFocus) { Ui.clickedOn(win.screen.name); Ui.openFrom("launcher", "", "dock", "dock-apps"); }
                        else { Ui.clickedOn(win.screen.name); Ui.open("launcher", ""); }
                    }
                    onActiveFocusChanged: if (activeFocus) win.tipFor = appsBtn
                    readonly property string tipText: accessibleName
                    Icon { anchors.centerIn: parent; name: "apps"; size: win.f.icon * 0.62; color: Ui.launcher ? Theme.accent : Theme.text }
                }
            }
        }

        // The name of the icon under the pointer (or with the keyboard).
        Rectangle {
            id: tip
            readonly property Item target: win.tipTarget
            visible: target !== null && !win.hidden && !win.dragging && !win.menuHere
            readonly property point at: target ? target.mapToItem(root, target.width / 2, target.height / 2) : Qt.point(0, 0)
            width: tipText.implicitWidth + Theme.s3 * 2
            height: tipText.implicitHeight + Theme.s2 * 2
            radius: Theme.radiusSm
            color: Theme.surfaceAlt
            border.width: 1
            border.color: Theme.border
            x: win.pos === "bottom" ? Math.max(0, Math.min(win.width - width, at.x - width / 2))
               : (win.pos === "left" ? card.x + card.width + Theme.s2 : card.x - width - Theme.s2)
            y: win.pos === "bottom" ? card.y - height - Theme.s2 : Math.max(0, Math.min(win.height - height, at.y - height / 2))
            Txt { id: tipText; anchors.centerIn: parent; text: tip.target ? (tip.target.tipText || "") : ""; role: "small"; font.weight: Font.Medium }
        }
    }

    component DockIcon: Pressable {
        id: di
        required property var modelData
        required property int index
        property var dock
        // Its place among the pins (-1: not pinned), for drag and drop.
        property int pinIndex: -1
        property int pinCount: 0
        readonly property var it: modelData
        readonly property int nwin: (it.windows || []).length
        readonly property bool allMinimized: nwin > 0 && it.windows.every(w => w.minimized)
        readonly property string tipText: it.name
        navKey: "dock-" + it.id
        e2e: "dock-item"
        width: dock.f.cell
        height: dock.f.cell
        radius: Theme.radiusMd
        // Under the pointer now (the dock's HoverHandler, see pointerOver).
        readonly property bool pointed: { dock.layoutKey; x; y; width; height; return dock.pointerOver(di); }
        color: it.focused ? Theme.alpha(Theme.text, 0.10) : (pointed ? Theme.hover : "transparent")
        contextMenu: true
        acceptedButtons: Qt.LeftButton | Qt.MiddleButton | Qt.RightButton
        accessibleName: nwin === 0 ? it.name : Tr.n("%2, %1 window open", "%2, %1 windows open", nwin).arg(it.name)
        accessibleDescription: it.focused ? Tr.t("Active application") : (it.pinned ? Tr.t("Pinned to the dock") : "")
        onClicked: Bus.call("dock.activate", { app: di.it.id })
        onMiddleClicked: if (di.it.entry) Bus.call("dock.launch", { app: di.it.id })
        onMenuRequested: di.dock.openMenu(di)
        onActiveFocusChanged: if (activeFocus) di.dock.tipFor = di
        Behavior on color { ColorAnimation { duration: Theme.fast } }

        // Drag along the dock to move a pin.
        property real dragDelta: 0
        z: drag.active ? 10 : 0
        transform: Translate {
            x: drag.active && !di.dock.vertical ? di.dragDelta : 0
            y: drag.active && di.dock.vertical ? di.dragDelta : 0
        }
        DragHandler {
            id: drag
            enabled: di.pinIndex >= 0
            target: null
            xAxis.enabled: !di.dock.vertical
            yAxis.enabled: di.dock.vertical
            onActiveTranslationChanged: di.dragDelta = di.dock.vertical ? activeTranslation.y : activeTranslation.x
            onActiveChanged: {
                di.dock.dragging = active;
                if (active) return;
                const to = D.dropIndex(di.pinIndex, di.dragDelta, di.dock.f.cell, di.pinCount);
                di.dragDelta = 0;
                if (to !== di.pinIndex) Bus.dockCall("dock.move", { app: di.it.id, index: to });
            }
        }

        IconImage {
            anchors.centerIn: parent
            implicitSize: di.dock.f.icon
            source: di.dock.iconOf(di.it)
            opacity: di.allMinimized ? 0.6 : 1
        }
        // Running: a dot per window (at most three) on the side of the
        // screen edge; the focused app's are longer, in the accent.
        Grid {
            visible: di.nwin > 0
            columns: di.dock.vertical ? 1 : 3
            // Smaller dots for small icons (20 and 24 px), so three still
            // fit under the icon.
            readonly property real dot: di.dock.f.icon < 28 ? 3 : 4
            spacing: di.dock.f.icon < 28 ? 2 : 3
            x: di.dock.pos === "bottom" ? (parent.width - width) / 2 : (di.dock.pos === "left" ? 1 : parent.width - width - 1)
            y: di.dock.pos === "bottom" ? parent.height - height - 1 : (parent.height - height) / 2
            Repeater {
                model: D.dots(di.nwin)
                delegate: Rectangle {
                    readonly property real len: di.it.focused ? Math.round(parent.dot * 2.25) : parent.dot
                    width: di.dock.vertical ? parent.dot : len
                    height: di.dock.vertical ? len : parent.dot
                    radius: parent.dot / 2
                    color: di.it.focused ? Theme.accentFg : Theme.textMuted
                }
            }
        }
    }
}
