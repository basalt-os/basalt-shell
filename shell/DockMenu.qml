import QtQuick
import Quickshell
import Quickshell.Wayland

// The menu of a dock icon (right click, or Menu and Shift+F10 on the
// icon): the app's windows, a new window, its desktop actions ("New
// Private Window"), pin or unpin, move along the pins, close its
// windows. Everything goes through the daemon (dock.launch, dock.pin,
// dock.move, dock.close, typed actions for windows). Keyboard: Up and
// Down (Home, End) move, Return chooses, Escape goes back to the icon.
PanelWindow {
    id: win
    readonly property var menu: Ui.dockMenu
    readonly property var st: Bus.dock || ({})
    readonly property var item: menu ? (st.items || []).find(i => i.id === menu.app) || null : null
    readonly property string pos: st.position || "bottom"
    readonly property bool vertical: pos !== "bottom"
    screen: {
        const name = menu ? menu.screen : "";
        const list = Quickshell.screens;
        for (let i = 0; i < list.length; i++)
            if (list[i].name === name) return list[i];
        return list.length > 0 ? list[0] : null;
    }
    visible: item !== null && !Ui.modal
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    // Inside what the panel (and an always shown dock) leave, so the menu
    // sits next to the dock and never under the panel.
    exclusionMode: ExclusionMode.Normal
    exclusiveZone: 0
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-dock-menu"
    WlrLayershell.keyboardFocus: visible ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    onItemChanged: if (menu && !item) Ui.dockMenu = null
    onVisibleChanged: if (visible) Qt.callLater(() => Nav.initial(list, ""))

    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onClicked: Ui.dismiss()
    }

    // The dock's thickness when it does not reserve its space (auto hide):
    // the menu goes past it.
    readonly property real dockRoom: (st.visibility === "always") ? 0 : (st.icon_size || 48) * 1.32 + Theme.s2 * 2 + 8

    function close() { Ui.dockMenu = null; }
    function run(fn) {
        const back = Ui.returnTo;
        // First the action (it reads the menu's item), then close.
        fn();
        win.close();
        // From the keyboard: back to the icon.
        if (back && back.surface === "dock") { Ui.returnTo = null; Ui.focusKey = back.key; Ui.dockFocus = true; }
    }

    readonly property var pins: st.pins || []
    readonly property int pinAt: item ? pins.indexOf(item.id) : -1
    readonly property int nwin: item ? (item.windows || []).length : 0

    Surface {
        id: card
        width: 280
        height: list.implicitHeight + Theme.s2 * 2
        radius: Theme.radiusMd
        readonly property real along: win.menu ? win.menu.offset : 0
        x: win.pos === "bottom" ? Math.max(Theme.s2, Math.min(win.width - width - Theme.s2, win.width / 2 + along - width / 2))
           : (win.pos === "left" ? win.dockRoom + Theme.s2 : win.width - win.dockRoom - width - Theme.s2)
        y: win.pos === "bottom" ? win.height - win.dockRoom - height - Theme.s2
           : Math.max(Theme.s2, Math.min(win.height - height - Theme.s2, win.height / 2 + along - height / 2))
        opacity: win.visible ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.fast } }
        MouseArea { anchors.fill: parent }
        Keys.onEscapePressed: Ui.dismiss()

        NavColumn {
            id: list
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: Theme.s2
            spacing: 2
            accessibleRole: Accessible.PopupMenu
            Accessible.name: win.item ? win.item.name : ""

            Txt {
                width: parent.width
                leftPadding: Theme.s2
                rightPadding: Theme.s2
                bottomPadding: Theme.s1
                text: win.item ? win.item.name : ""
                role: "small"
                color: Theme.textMuted
            }

            // Its windows, when there is more than one: go to one.
            Repeater {
                model: win.nwin > 1 ? win.item.windows : []
                delegate: MenuRow {
                    required property var modelData
                    label: modelData.title || win.item.name
                    hint: modelData.minimized ? Tr.t("minimized") : ""
                    e2e: "dock-menu-window"
                    checked: modelData.focused
                    onTriggered: win.run(() => {
                        if (modelData.minimized) Bus.act("window.set_state", { window: modelData.id, state: "normal" });
                        else Bus.act("window.focus", { window: modelData.id });
                    })
                }
            }
            Rectangle { visible: win.nwin > 1; width: parent.width; height: 1; color: Theme.border; opacity: 0.7 }

            MenuRow {
                visible: win.item !== null && win.item.entry
                label: Tr.t("New window")
                hint: Tr.t("Middle click")
                e2e: "dock-menu-new"
                onTriggered: win.run(() => Bus.call("dock.launch", { app: win.item.id }))
            }
            Repeater {
                // The app's own "new-window" is what New window runs.
                model: win.item && win.item.entry ? (win.item.actions || []).filter(a => a.id !== "new-window") : []
                delegate: MenuRow {
                    required property var modelData
                    label: modelData.name
                    e2e: "dock-menu-action"
                    onTriggered: win.run(() => Bus.call("dock.launch", { app: win.item.id, action: modelData.id }))
                }
            }

            Rectangle { visible: win.item !== null && win.item.entry; width: parent.width; height: 1; color: Theme.border; opacity: 0.7 }

            MenuRow {
                visible: win.item !== null && win.item.entry
                label: win.pinAt >= 0 ? Tr.t("Unpin from the dock") : Tr.t("Pin to the dock")
                e2e: win.pinAt >= 0 ? "dock-menu-unpin" : "dock-menu-pin"
                onTriggered: win.run(() => Bus.dockCall(win.pinAt >= 0 ? "dock.unpin" : "dock.pin", { app: win.item.id }))
            }
            MenuRow {
                visible: win.pinAt > 0
                label: win.vertical ? Tr.t("Move up") : Tr.t("Move left")
                e2e: "dock-menu-move-back"
                onTriggered: { const at = win.pinAt - 1; win.run(() => Bus.dockCall("dock.move", { app: win.item.id, index: at })); }
            }
            MenuRow {
                visible: win.pinAt >= 0 && win.pinAt < win.pins.length - 1
                label: win.vertical ? Tr.t("Move down") : Tr.t("Move right")
                e2e: "dock-menu-move-forward"
                onTriggered: { const at = win.pinAt + 1; win.run(() => Bus.dockCall("dock.move", { app: win.item.id, index: at })); }
            }

            Rectangle { visible: win.nwin > 0; width: parent.width; height: 1; color: Theme.border; opacity: 0.7 }

            MenuRow {
                visible: win.nwin > 0
                label: win.nwin === 1 ? Tr.t("Close") : Tr.n("Close %1 window", "Close %1 windows", win.nwin)
                e2e: "dock-menu-close"
                danger: true
                onTriggered: win.run(() => Bus.call("dock.close", { app: win.item.id }))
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
        color: pressed ? Theme.pressed : (hovered ? Theme.hover : (checked ? Theme.accentSoft : "transparent"))
        Txt {
            anchors.left: parent.left
            anchors.leftMargin: Theme.s2
            anchors.right: hintText.left
            anchors.rightMargin: Theme.s2
            anchors.verticalCenter: parent.verticalCenter
            text: row.label
            elide: Text.ElideRight
            color: row.danger ? Theme.danger : Theme.text
        }
        Txt {
            id: hintText
            anchors.right: parent.right
            anchors.rightMargin: Theme.s2
            anchors.verticalCenter: parent.verticalCenter
            text: row.hint
            role: "small"
            color: Theme.textMuted
        }
    }
}
