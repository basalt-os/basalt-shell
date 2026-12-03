import QtQuick
import Quickshell
import Quickshell.Wayland

// The window grid's hint: while a keypad sequence goes on (Super and a
// keypad digit, docs/design.md, Window grid) a light grid over the work
// area of the display the window is on, the chosen cells filled with the
// accent. It takes no input and no keyboard; it fades with the motion
// tokens (no fade when motion is reduced) and goes away when the daemon
// ends the sequence.
PanelWindow {
    id: win
    readonly property var g: Bus.grid || ({ active: false })
    readonly property bool shown: g.active === true && output !== null && !Ui.locked && !Ui.shotActive
    // The last grid shown, kept while it fades out.
    property var last: null
    onGChanged: if (g.active === true) last = g
    readonly property var output: {
        const name = g.output || (last ? last.output : "");
        return (Bus.desktop.outputs || []).find(o => o.name === name) || null;
    }
    screen: {
        const name = output ? output.name : "";
        const list = Quickshell.screens;
        for (let i = 0; i < list.length; i++)
            if (list[i].name === name) return list[i];
        return list.length > 0 ? list[0] : null;
    }
    visible: shown || grid.opacity > 0
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-grid"
    WlrLayershell.keyboardFocus: WlrKeyboardFocus.None
    // Clicks and the pointer go through to the windows.
    mask: Region { item: null }

    // Where cell i of n starts along total pixels with gap between cells
    // (internal/wingrid: the same arithmetic, so the hint matches the
    // window exactly).
    function edge(i, n, total, gap) { return Math.floor(i * (total + gap) / n); }

    Item {
        id: grid
        readonly property var s: win.last
        readonly property var a: s ? s.area : null
        x: a && win.output ? a.x - win.output.rect.x : 0
        y: a && win.output ? a.y - win.output.rect.y : 0
        width: a ? a.width : 0
        height: a ? a.height : 0
        opacity: win.shown ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.fast; easing.type: Theme.easing } }

        Repeater {
            model: grid.s ? grid.s.cols * grid.s.rows : 0
            delegate: Rectangle {
                required property int index
                readonly property var s: grid.s
                readonly property int col: index % s.cols
                readonly property int row: Math.floor(index / s.cols)
                readonly property bool chosen: col >= s.cells.col && col < s.cells.col + s.cells.cols
                                               && row >= s.cells.row && row < s.cells.row + s.cells.rows
                // The gap between cells, at least a hairline so the
                // cells read apart when the gap token is 0.
                readonly property int gap: Math.max(s.gap, 2)
                x: win.edge(col, s.cols, grid.width, gap) + Theme.s1
                y: win.edge(row, s.rows, grid.height, gap) + Theme.s1
                width: win.edge(col + 1, s.cols, grid.width, gap) - gap - (x - Theme.s1) - 2 * Theme.s1
                height: win.edge(row + 1, s.rows, grid.height, gap) - gap - (y - Theme.s1) - 2 * Theme.s1
                radius: Theme.radiusMd
                color: chosen ? Theme.alpha(Theme.accent, 0.22) : Theme.alpha(Theme.text, 0.05)
                border.width: chosen ? 2 : 1
                border.color: chosen ? Theme.alpha(Theme.accent, 0.85) : Theme.alpha(Theme.text, 0.18)
                Behavior on color { ColorAnimation { duration: Theme.fast } }
            }
        }
    }
}
