import QtQuick
import Quickshell
import Quickshell.Wayland

// Notification popups, top or bottom right (opposite the panel edge is
// avoided: they appear near the panel). Auto-dismiss after a while unless
// critical, or while the pointer is over one or its body is unfolded.
PanelWindow {
    id: win
    // Hangs from the panel: on the display whose panel was clicked, else
    // the focused display when it has a panel, else under the panel of
    // another display (Ui.anchorScreen).
    screen: Ui.screenNamed(Ui.anchorScreen)
    visible: Notifs.popups.length > 0
    anchors.top: Theme.panelPosition !== "bottom"
    anchors.bottom: Theme.panelPosition === "bottom"
    anchors.right: true
    implicitWidth: 400
    implicitHeight: col.implicitHeight + Theme.s4
    color: "transparent"
    exclusionMode: ExclusionMode.Normal
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-notifications"
    Component.onCompleted: Ui.popupWindow = win

    // For the lab (ipc popupRects): each popup card in the global layout,
    // "KEY SCREEN X Y W H" and its buttons (NotificationCard.points, in the
    // card's coordinates).
    // The window hangs from the top (or bottom) right corner of its
    // output, under (or over) the panel's exclusive zone when that output
    // has the panel.
    function rects(): string {
        if (!win.visible || !win.screen) return "";
        const o = (Bus.desktop.outputs || []).find(o => o.name === win.screen.name);
        if (!o) return "";
        const panel = Ui.panelScreens.indexOf(win.screen.name) >= 0 ? Theme.panelZone : 0;
        const wx = o.rect.x + o.rect.width - win.width;
        const wy = Theme.panelPosition === "bottom" ? o.rect.y + o.rect.height - panel - win.height : o.rect.y + panel;
        const out = [];
        for (let i = 0; i < rep.count; i++) {
            const it = rep.itemAt(i);
            if (!it) continue;
            const p = it.mapToItem(null, 0, 0);
            const card = it.cardItem;
            out.push([it.modelData.key, win.screen.name].concat([wx + p.x, wy + p.y, it.width, it.height].map(v => Math.round(v))).join(" ")
                     + (card ? " " + card.points() : ""));
        }
        return out.join("\n");
    }

    Column {
        id: col
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.margins: Theme.s2
        y: Theme.s2
        spacing: Theme.s2
        move: Transition { NumberAnimation { properties: "y"; duration: Theme.normal; easing.type: Theme.easing } }
        add: Transition { NumberAnimation { property: "opacity"; from: 0; to: 1; duration: Theme.normal } }
        Repeater {
            id: rep
            model: Notifs.popups
            delegate: Surface {
                id: pop
                required property var modelData
                readonly property var cardItem: card
                width: col.width
                height: card.implicitHeight
                NotificationCard { id: card; anchors.fill: parent; entry: pop.modelData; popup: true }
                // The pointer over the popup (reading a long body, about to
                // click) holds it; it goes a while after the pointer left.
                HoverHandler { id: hover }
                Timer {
                    interval: pop.modelData.urgency === "critical" ? 0 : (pop.modelData.urgency === "low" ? 4000 : 7000)
                    running: interval > 0 && !hover.hovered && !card.expanded
                    onTriggered: Notifs.dismissPopup(pop.modelData.key)
                }
            }
        }
    }
}
