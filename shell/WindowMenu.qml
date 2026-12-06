import QtQuick
import Quickshell
import Quickshell.Wayland

// The window menu: minimize, maximize, snap, float or tile, move to a
// workspace, close. Opened by a right click on a window's title bar
// (compositor title bars; a middle click there closes the window), on its
// entry in the panel's window list (also its Menu key), or with
// Super+Alt+Space. A right click opens it at the pointer; from the keyboard
// it opens under the title bar or the panel entry. It flips to the other
// side of that point when it would not fit and always stays whole on the
// display. A small grid places the window on cells of the window grid
// (a click: one cell; a drag: the block from the pressed cell to the
// released one). Every entry is a typed action, as from an agent or the
// command bar, but run directly because the person chose it. Keyboard: Up
// and Down (Home, End) move through the entries, Left
// and Right through the workspaces, Return chooses, N minimizes, X
// maximizes, C closes the window, Escape closes the menu.
PanelWindow {
    id: win
    readonly property var menu: Ui.windowMenu
    readonly property var target: menu ? Ui.windowById(menu.win) : null
    // The output that holds the menu's position.
    readonly property var output: {
        if (!menu) return null;
        const outs = Bus.desktop.outputs || [];
        return outs.find(o => menu.x >= o.rect.x && menu.x < o.rect.x + o.rect.width
                             && menu.y >= o.rect.y && menu.y < o.rect.y + o.rect.height) || outs[0] || null;
    }
    screen: {
        const name = output ? output.name : "";
        const list = Quickshell.screens;
        for (let i = 0; i < list.length; i++)
            if (list[i].name === name) return list[i];
        return list.length > 0 ? list[0] : null;
    }
    visible: target !== null && !Ui.modal
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-window-menu"
    WlrLayershell.keyboardFocus: visible ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    onTargetChanged: if (menu && !target) Ui.windowMenu = null
    onVisibleChanged: if (visible) Qt.callLater(() => Nav.initial(list, ""))

    // Where the menu opens, in this surface's coordinates. A right click on
    // a sway title bar ("wait") does not say where the pointer is, and sway
    // sends no pointer event to a surface that maps under a still pointer:
    // the daemon asks sway to send the position again (pointer.refresh,
    // sway's "seat - cursor move 0 0") until the pointer "enters" this full
    // screen surface; without it, the title bar after 400 ms.
    property point pointerAt: Qt.point(-1, -1)
    property bool waited: false
    property int asks: 0
    onMenuChanged: {
        pointerAt = Qt.point(-1, -1); waited = false; asks = 0;
        if (menu && menu.mode === "wait") { waitTimer.restart(); askTimer.restart(); }
    }
    Timer { id: waitTimer; interval: 400; onTriggered: win.waited = true }
    Timer {
        id: askTimer
        interval: 60
        repeat: true
        onTriggered: {
            if (!win.menu || win.menu.mode !== "wait" || win.pointerAt.x >= 0 || win.waited || win.asks >= 5) { stop(); return; }
            win.asks++;
            Bus.call("pointer.refresh", {});
        }
    }
    readonly property bool placed: menu !== null && (menu.mode !== "wait" || pointerAt.x >= 0 || waited)
    readonly property point at: {
        if (!menu || !output) return Qt.point(0, 0);
        if (menu.mode === "wait" && pointerAt.x >= 0) return pointerAt;
        return Qt.point(menu.x - output.rect.x, menu.y - output.rect.y);
    }
    // Open at p going right and down; flip to the left or up when the card
    // does not fit, then keep it whole on the display.
    function fit(p, size, room) {
        let v = p;
        if (v + size > room - Theme.s2) v = p - size;
        return Math.max(Theme.s2, Math.min(v, room - size - Theme.s2));
    }
    // For the lab (ipc windowMenuRect): the card in the global layout.
    readonly property string rectText: placed && output && visible
        ? [card.x + output.rect.x, card.y + output.rect.y, card.width, card.height].map(v => Math.round(v)).join(" ") : ""
    onRectTextChanged: Ui.windowMenuRect = rectText

    // A click outside closes the menu.
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        hoverEnabled: true
        onClicked: Ui.windowMenu = null
        function take(x, y) {
            if (win.menu && win.menu.mode === "wait" && win.pointerAt.x < 0 && !win.waited) win.pointerAt = Qt.point(x, y);
        }
        onPositionChanged: mouse => take(mouse.x, mouse.y)
        onContainsMouseChanged: if (containsMouse) take(mouseX, mouseY)
    }

    function run(op) {
        const id = win.menu ? win.menu.win : "";
        Ui.windowMenu = null;
        if (op.startsWith("grid:")) {
            Bus.act("window.set_state", { window: id, state: "grid", cells: op.slice(5) });
            return;
        }
        if (op.startsWith("ws:")) {
            Bus.act("window.to_workspace", { window: id, workspace: op.slice(3) });
            return;
        }
        Ui.windowOp(op, id);
    }

    readonly property string st: target ? (target.state || "") : ""
    // A dialog keeps its size: no maximize, snap or grid.
    readonly property bool dialog: target !== null && (target.parent || "") !== ""
    // The window grid of the menu's display (the Windows settings).
    readonly property bool gridOn: !dialog && Theme.bool("window.grid", true) && (Bus.desktop.caps || {}).move_resize === true
    readonly property bool wide: output !== null && output.rect.height > 0 && output.rect.width / output.rect.height >= 2
    readonly property int gridCols: Math.max(1, Math.min(8, Math.round(Theme.num(wide ? "window.gridWideColumns" : "window.gridColumns", 3))))
    readonly property int gridRows: Math.max(1, Math.min(4, Math.round(Theme.num("window.gridRows", 3))))
    readonly property var entries: [
        { op: "minimize", label: Tr.t("Minimize"), key: "Super+H", show: (Bus.desktop.caps || {}).minimize === true },
        { op: "maximize", label: st === "maximized" ? Tr.t("Restore size") : Tr.t("Maximize"), key: "Super+Up", show: !dialog },
        { op: "left", label: st === "left" ? Tr.t("Restore size") : Tr.t("Snap left"), key: "Super+Left", show: !dialog },
        { op: "right", label: st === "right" ? Tr.t("Restore size") : Tr.t("Snap right"), key: "Super+Right", show: !dialog },
        { op: "float", label: target && target.floating ? Tr.t("Tile") : Tr.t("Float"), key: "Super+T", show: true },
    ]

    Surface {
        id: card
        width: 260
        height: list.implicitHeight + Theme.s2 * 2
        radius: Theme.radiusMd
        // At the pointer or the anchor, whole on the screen.
        x: win.fit(win.at.x, width, win.width)
        y: win.fit(win.at.y, height, win.height)
        visible: win.placed
        opacity: win.visible && win.placed ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.fast } }

        // Swallow clicks on the card itself.
        MouseArea { anchors.fill: parent }
        // Escape closes; N minimizes, X maximizes, C closes the window.
        Keys.onEscapePressed: Ui.dismiss()
        Keys.onPressed: e => {
            if (e.modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier)) { e.accepted = false; return; }
            switch (e.key) {
            case Qt.Key_N: win.run("minimize"); break;
            case Qt.Key_X: win.run("maximize"); break;
            case Qt.Key_C: win.run("close"); break;
            default: e.accepted = false; return;
            }
            e.accepted = true;
        }

        NavColumn {
            id: list
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: Theme.s2
            spacing: 2
            accessibleRole: Accessible.PopupMenu
            Accessible.name: Tr.t("Window menu")

            Txt {
                width: parent.width
                leftPadding: Theme.s2
                rightPadding: Theme.s2
                bottomPadding: Theme.s1
                text: win.target ? (win.target.title || win.target.app_id) : ""
                role: "small"
                color: Theme.textMuted
            }
            // A window whose title bar sway draws (an X11 app, an Electron
            // app with a frame, a tiled window): that bar cannot hold
            // buttons (docs/design.md, Window decorations). Said plainly,
            // where the buttons would be looked for.
            Txt {
                visible: win.target !== null && win.target.decoration === "server"
                width: parent.width
                leftPadding: Theme.s2
                rightPadding: Theme.s2
                bottomPadding: Theme.s1
                wrapMode: Text.Wrap
                elide: Text.ElideNone
                text: Tr.t("The desktop draws this window's title bar, and it has no buttons: right-click the title bar for this menu, middle-click it to close.")
                role: "small"
                color: Theme.textMuted
                objectName: "e2e:window-menu-bar-hint"
            }

            Repeater {
                model: win.entries.filter(e => e.show)
                delegate: MenuRow {
                    required property var modelData
                    label: modelData.label
                    hint: modelData.key
                    e2e: "window-menu-" + modelData.op
                    onTriggered: win.run(modelData.op)
                }
            }

            // The window grid: a cell, or a block dragged from one cell to
            // another (keys: Super and the keypad).
            Row {
                id: gridRow
                visible: win.gridOn
                spacing: Theme.s2
                leftPadding: Theme.s2
                Txt { id: gridLabel; text: Tr.t("Grid"); role: "small"; color: Theme.textMuted; anchors.verticalCenter: parent.verticalCenter; rightPadding: Theme.s1 }
                Item {
                    id: picker
                    readonly property real cell: Theme.fontSize * 1.5
                    readonly property real gap: 3
                    // A cell's width: 3:2, narrower when many columns
                    // would not fit the menu.
                    readonly property real cw: Math.min(cell * 1.5, (list.width - gridLabel.width - Theme.s2 * 3) / win.gridCols - gap)
                    width: win.gridCols * (cw + gap) - gap
                    height: win.gridRows * (cell + gap) - gap
                    // The block under a drag (or the hovered cell).
                    property var from: null
                    property var to: null
                    function cellAt(x, y) {
                        return { c: Math.max(0, Math.min(win.gridCols - 1, Math.floor(x / (cw + gap)))),
                                 r: Math.max(0, Math.min(win.gridRows - 1, Math.floor(y / (cell + gap)))) };
                    }
                    function span(a, b) {
                        const c0 = Math.min(a.c, b.c), r0 = Math.min(a.r, b.r);
                        return [c0, r0, Math.abs(a.c - b.c) + 1, Math.abs(a.r - b.r) + 1];
                    }
                    readonly property var lit: to ? span(from || to, to) : null
                    // Wraps into the grid's rows; Left and Right move
                    // through the cells in reading order.
                    NavFlow {
                        id: cells
                        width: picker.width + 1
                        Accessible.name: gridLabel.text
                        spacing: picker.gap
                        Repeater {
                            model: win.gridCols * win.gridRows
                            delegate: Pressable {
                                required property int index
                                readonly property int col: index % win.gridCols
                                readonly property int row: Math.floor(index / win.gridCols)
                                readonly property bool lit: picker.lit !== null && col >= picker.lit[0] && col < picker.lit[0] + picker.lit[2]
                                                            && row >= picker.lit[1] && row < picker.lit[1] + picker.lit[3]
                                e2e: "window-menu-grid-" + col + "-" + row
                                accessibleName: Tr.t("Grid cell, column %1, row %2").arg(col + 1).arg(row + 1)
                                accessibleRole: Accessible.MenuItem
                                width: picker.cw
                                height: picker.cell
                                radius: Theme.radiusSm / 2
                                color: lit || activeFocus ? Theme.accentSoft : "transparent"
                                border.width: 1
                                border.color: lit ? Theme.accent : Theme.border
                                onClicked: win.run("grid:" + col + "," + row)
                            }
                        }
                    }
                    // The mouse: press on a cell, release on another.
                    MouseArea {
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onPressed: mouse => { picker.from = picker.cellAt(mouse.x, mouse.y); picker.to = picker.from; }
                        onPositionChanged: mouse => picker.to = picker.cellAt(mouse.x, mouse.y)
                        onExited: if (!pressed) { picker.from = null; picker.to = null; }
                        onReleased: mouse => {
                            const s = picker.span(picker.from || picker.cellAt(mouse.x, mouse.y), picker.cellAt(mouse.x, mouse.y));
                            picker.from = null; picker.to = null;
                            win.run("grid:" + s.join(","));
                        }
                    }
                }
            }

            Rectangle { width: parent.width; height: 1; color: Theme.border; opacity: 0.7 }

            // Move to a workspace: the numbered ones, as compact buttons.
            Row {
                spacing: Theme.s1
                leftPadding: Theme.s2
                height: Theme.fontSize * 2.6
                Txt { id: moveLabel; text: Tr.t("Move to"); role: "small"; color: Theme.textMuted; anchors.verticalCenter: parent.verticalCenter; rightPadding: Theme.s1 }
                NavRow {
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: Theme.s1
                    Accessible.name: moveLabel.text
                    Repeater {
                        model: [1, 2, 3, 4, 5]
                        delegate: Pressable {
                            required property var modelData
                            e2e: "window-menu-ws-" + modelData
                            readonly property bool here: {
                                const ws = (Bus.desktop.workspaces || []).find(w => w.id === (win.target ? win.target.workspace : ""));
                                return ws ? ws.index === modelData : false;
                            }
                            accessibleName: Tr.t("Move to workspace %1").arg(modelData)
                            accessibleRole: Accessible.MenuItem
                            width: Theme.fontSize * 2.2
                            height: width
                            radius: Theme.radiusSm
                            active: here
                            color: here ? Theme.accentSoft : (hovered ? Theme.hover : "transparent")
                            border.width: 1
                            border.color: Theme.border
                            onClicked: win.run("ws:" + modelData)
                            Txt { anchors.centerIn: parent; text: modelData; role: "small"; color: parent.here ? Theme.accent : Theme.text }
                        }
                    }
                }
            }

            Rectangle { width: parent.width; height: 1; color: Theme.border; opacity: 0.7 }

            MenuRow {
                label: Tr.t("Close")
                hint: "Super+Q"
                e2e: "window-menu-close"
                danger: true
                onTriggered: win.run("close")
            }
        }
    }

    component MenuRow: Pressable {
        id: row
        property string label: ""
        property string hint: ""
        property bool danger: false
        signal triggered()
        onClicked: row.triggered()
        text: label
        accessibleRole: Accessible.MenuItem
        width: parent ? parent.width : 0
        height: Theme.fontSize * 2.7
        radius: Theme.radiusSm
        color: pressed ? Theme.pressed : (hovered ? Theme.hover : "transparent")
        Txt {
            anchors.left: parent.left
            anchors.leftMargin: Theme.s2
            anchors.verticalCenter: parent.verticalCenter
            text: row.label
            color: row.danger ? Theme.danger : Theme.text
        }
        Txt {
            anchors.right: parent.right
            anchors.rightMargin: Theme.s2
            anchors.verticalCenter: parent.verticalCenter
            text: row.hint
            role: "small"
            color: Theme.textMuted
        }
    }
}
