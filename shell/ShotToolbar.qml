import QtQuick
import QtQuick.Layouts
import "shot.js" as S

// The screenshot tool's toolbar, next to the selection: the drawing
// tools, colors and thickness, undo and redo, and the way out (copy,
// save, both, cancel), each with its key, and a line of the main keys.
// Tab reaches every control; any other key goes on to the tool
// (Shot.handleKey), so A still picks the arrow while a button has the
// focus.
Surface {
    id: bar
    signal done()
    color: Theme.surface
    radius: Theme.radiusLg
    implicitWidth: col.implicitWidth + Theme.s3 * 2
    implicitHeight: col.implicitHeight + Theme.s3 * 2
    width: implicitWidth
    height: implicitHeight
    Accessible.role: Accessible.ToolBar
    Accessible.name: Tr.t("Screenshot tools")

    Keys.onPressed: e => Shot.handleKey(e)

    readonly property var toolNames: ({
        select: Tr.t("Select and move"), arrow: Tr.t("Arrow"), line: Tr.t("Line"), rect: Tr.t("Rectangle"),
        ellipse: Tr.t("Ellipse"), pen: Tr.t("Pen"), highlight: Tr.t("Highlighter"), text: Tr.t("Text"),
        marker: Tr.t("Numbered step"), blur: Tr.t("Blur"), pixelate: Tr.t("Pixelate")
    })

    component ToolBtn: Pressable {
        id: tb
        property string icon: ""
        property string keyHint: ""
        property string label: ""
        property bool primary: false
        implicitWidth: row.implicitWidth + (label !== "" ? Theme.s3 * 2 : Theme.s2 * 2)
        implicitHeight: Math.round(Theme.fontSize * 2.9)
        radius: Theme.radiusSm
        accessibleName: label !== "" ? label : text
        color: primary ? (pressed ? Qt.darker(Theme.accent, 1.15) : (hovered ? Qt.lighter(Theme.accent, 1.08) : Theme.accent))
             : (active ? Theme.accentSoft : (pressed ? Theme.pressed : (hovered ? Theme.hover : "transparent")))
        readonly property color fg: primary ? Theme.accentText : (active ? Theme.accentFg : Theme.text)
        // After a click the keyboard goes back to the tool, so Return
        // copies; after Return or Space on the button it stays there.
        Connections { target: tb; function onClicked() { if (!Ui.focusVisible) bar.done(); } }
        Row {
            id: row
            anchors.centerIn: parent
            spacing: Theme.s1
            ShotIcon { name: tb.icon; color: tb.fg; size: Theme.fontSize * 1.6; anchors.verticalCenter: parent.verticalCenter }
            Txt { visible: tb.label !== ""; text: tb.label; color: tb.fg; font.weight: Font.Medium; anchors.verticalCenter: parent.verticalCenter }
        }
        // The key that does the same, in the corner.
        Txt {
            visible: tb.keyHint !== "" && tb.label === ""
            text: tb.keyHint
            role: "small"
            font.pointSize: Theme.fontSmall * 0.8
            color: tb.primary ? Theme.accentText : Theme.textMuted
            anchors.right: parent.right; anchors.bottom: parent.bottom
            anchors.rightMargin: 2; anchors.bottomMargin: 0
        }
    }

    ColumnLayout {
        id: col
        anchors.centerIn: parent
        spacing: Theme.s2

        RowLayout {
            spacing: Theme.s1
            NavRow {
                spacing: Theme.s1
                Repeater {
                    model: S.TOOLS
                    delegate: ToolBtn {
                        required property var modelData
                        icon: modelData.icon
                        keyHint: modelData.key
                        // The step's gesture is not obvious: its tooltip says it.
                        text: modelData.id === "marker" ? Tr.t("Numbered step (%1): click to place it, drag to point at something").arg(modelData.key)
                                                        : bar.toolNames[modelData.id] + " (" + modelData.key + ")"
                        e2e: "shot-tool-" + modelData.id
                        checkable: true
                        active: Shot.tool === modelData.id
                        onClicked: Shot.setTool(modelData.id)
                    }
                }
            }
            Rectangle { width: 1; Layout.fillHeight: true; Layout.margins: Theme.s1; color: Theme.border }
            ToolBtn { icon: "undo"; text: Tr.t("Undo (Ctrl+Z)"); e2e: "shot-undo"; enabled: Shot.undoStack.length > 0 || Shot.editing !== null; opacity: enabled ? 1 : 0.4; onClicked: Shot.undo() }
            ToolBtn { icon: "redo"; text: Tr.t("Redo (Ctrl+Shift+Z)"); e2e: "shot-redo"; enabled: Shot.redoStack.length > 0; opacity: enabled ? 1 : 0.4; onClicked: Shot.redo() }
        }

        RowLayout {
            spacing: Theme.s2
            NavRow {
                spacing: Theme.s1
                Repeater {
                    model: S.COLORS
                    delegate: Pressable {
                        required property string modelData
                        required property int index
                        implicitWidth: Math.round(Theme.fontSize * 2.2)
                        implicitHeight: implicitWidth
                        radius: width / 2
                        color: "transparent"
                        border.width: Shot.colorIndex === index ? 2 : 0
                        border.color: Theme.text
                        text: Tr.t("Color %1").arg(index + 1)
                        e2e: "shot-color-" + index
                        checkable: true
                        active: Shot.colorIndex === index
                        onClicked: { Shot.setColor(index); if (!Ui.focusVisible) bar.done(); }
                        Rectangle {
                            anchors.centerIn: parent
                            width: parent.width - 8; height: width; radius: width / 2
                            color: parent.modelData
                            border.width: 1; border.color: Theme.alpha(Theme.text, 0.35)
                        }
                    }
                }
            }
            Rectangle { width: 1; Layout.fillHeight: true; color: Theme.border }
            ToolBtn { icon: "minus"; text: Tr.t("Thinner ([)"); e2e: "shot-thinner"; onClicked: Shot.setSize(Shot.size - 1) }
            Item {
                implicitWidth: Theme.fontSize * 2.4; implicitHeight: Theme.fontSize * 2.4
                Accessible.role: Accessible.StaticText
                Accessible.name: Tr.t("Thickness %1 of 5").arg(Shot.size + 1)
                Rectangle {
                    anchors.centerIn: parent
                    width: [3, 5, 8, 12, 17][Shot.size]; height: width; radius: width / 2
                    color: Shot.color
                    border.width: 1; border.color: Theme.alpha(Theme.text, 0.35)
                }
            }
            ToolBtn { icon: "plus"; text: Tr.t("Thicker (])"); e2e: "shot-thicker"; onClicked: Shot.setSize(Shot.size + 1) }
            Rectangle { width: 1; Layout.fillHeight: true; color: Theme.border }
            ToolBtn { icon: "help"; text: Tr.t("Keys (F1)"); e2e: "shot-help"; checkable: true; active: Shot.help; onClicked: Shot.help = !Shot.help }
            Item { Layout.fillWidth: true }
            ToolBtn { icon: "close"; text: Tr.t("Cancel (Escape)"); e2e: "shot-cancel"; onClicked: Shot.cancel() }
            ToolBtn { icon: "save"; label: Tr.t("Save"); text: Tr.t("Save (Ctrl+S)"); e2e: "shot-save"; onClicked: Shot.finish(false, true) }
            ToolBtn { icon: "both"; label: Tr.t("Both"); text: Tr.t("Copy and save (Shift+Return)"); e2e: "shot-both"; onClicked: Shot.finish(true, true) }
            ToolBtn { icon: "copy"; label: Tr.t("Copy"); text: Tr.t("Copy (Return)"); e2e: "shot-copy"; primary: true; onClicked: Shot.finish(true, false) }
        }

        Txt {
            Layout.fillWidth: true
            role: "small"
            color: Theme.textMuted
            horizontalAlignment: Text.AlignHCenter
            text: Tr.t("Return copies, Ctrl+S saves, Shift+Return does both, Escape cancels. F1: all keys.")
        }
    }
}
