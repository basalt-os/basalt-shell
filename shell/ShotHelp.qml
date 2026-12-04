import QtQuick
import QtQuick.Layouts
import "shot.js" as S

// Every key of the screenshot tool (F1 or ? shows and hides it).
Surface {
    id: help
    color: Theme.surface
    width: Math.min(720, grid.implicitWidth + Theme.s4 * 2)
    height: col.implicitHeight + Theme.s4 * 2
    Accessible.role: Accessible.Dialog
    Accessible.name: Tr.t("Screenshot keys")

    readonly property var rows: [
        [Tr.t("Drag"), Tr.t("Select an area, across displays too")],
        [Tr.t("Click"), Tr.t("Select the window under the pointer")],
        [Tr.t("Space"), Tr.t("Select the whole display")],
        [Tr.t("Arrow keys"), Tr.t("Move the selection (Ctrl: by 10)")],
        [Tr.t("Shift+arrow keys"), Tr.t("Resize the selection")],
        ["S A L R E", Tr.t("Select, arrow, line, rectangle, ellipse")],
        ["P H T N", Tr.t("Pen, highlighter, text, numbered step")],
        ["B X", Tr.t("Blur, pixelate (hides what is under it)")],
        [Tr.t("N, then drag"), Tr.t("A step that points where you release (Ctrl: where you pressed)")],
        [Tr.t("Shift while drawing"), Tr.t("Straight angles, squares and circles")],
        [Tr.t("1 to 8"), Tr.t("Colors")],
        ["[ ]", Tr.t("Thinner, thicker (or the mouse wheel)")],
        ["Ctrl+Z, Ctrl+Shift+Z", Tr.t("Undo, redo")],
        [Tr.t("Return or Ctrl+C"), Tr.t("Copy to the clipboard")],
        ["Ctrl+S", Tr.t("Save to ~/Pictures/Screenshots")],
        [Tr.t("Shift+Return"), Tr.t("Copy and save")],
        ["Escape", Tr.t("Cancel")]
    ]

    ColumnLayout {
        id: col
        anchors.fill: parent
        anchors.margins: Theme.s4
        spacing: Theme.s3
        Txt { text: Tr.t("Screenshot keys"); role: "title" }
        GridLayout {
            id: grid
            columns: 2
            columnSpacing: Theme.s4
            rowSpacing: Theme.s1
            Repeater {
                model: help.rows.length * 2
                delegate: Txt {
                    required property int index
                    readonly property var r: help.rows[Math.floor(index / 2)]
                    text: r[index % 2]
                    role: index % 2 === 0 ? "mono" : "body"
                    color: index % 2 === 0 ? Theme.accentFg : Theme.text
                }
            }
        }
    }
}
