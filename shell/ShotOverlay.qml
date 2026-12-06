import QtQuick
import Quickshell
import Quickshell.Wayland
import "shot.js" as S

// One display's part of the screenshot tool (Shot.qml): its frozen frame
// drawn pixel for pixel (the frame is the display's native size, drawn at
// the display's scale), the selection and its handles, the drawings, the
// preview of hidden areas, and the toolbar when the selection ends on
// this display. Everything is in layout coordinates in Shot; this window
// only adds its display's origin.
PanelWindow {
    id: win
    required property var modelData
    screen: modelData
    readonly property string name: modelData ? modelData.name : ""
    readonly property var out: Shot.output(win.name)
    readonly property real ox: out ? out.rect.x : 0
    readonly property real oy: out ? out.rect.y : 0
    readonly property real k: out && out.scale > 0 ? out.scale : 1
    readonly property var localSel: Shot.sel ? { x: Shot.sel.x - ox, y: Shot.sel.y - oy, width: Shot.sel.width, height: Shot.sel.height } : null

    visible: Shot.active && out !== null && frameImg.status === Image.Ready
    anchors { top: true; bottom: true; left: true; right: true }
    color: "black"
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-screenshot"
    WlrLayershell.keyboardFocus: visible && Shot.kbdOutput === win.name ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    // The frozen frame, one native pixel to one screen pixel.
    Image {
        id: frameImg
        x: 0; y: 0
        source: win.out ? win.out.url : ""
        width: win.out ? win.out.width / win.k : 0
        height: win.out ? win.out.height / win.k : 0
        smooth: false
        cache: false
        fillMode: Image.Stretch
        onStatusChanged: win.note()
    }
    function note() { Shot.noteOverlay(win.name, { status: frameImg.status, visible: win.visible, width: win.width, height: win.height, url: frameImg.source.toString() !== "" }); }

    // The layer of drawings the daemon lays over the image, painted at
    // exactly its size (pixel for pixel) when this display holds the
    // keyboard. Under the frame: never seen.
    Canvas {
        id: exportCanvas
        z: -1
        readonly property var p: Shot.exportPlan
        readonly property bool mine: p !== null && Shot.kbdOutput === win.name
        // Canvas pixels are item units times the window's scale.
        width: mine ? Math.ceil(p.width / win.k) : 1
        height: mine ? Math.ceil(p.height / win.k) : 1
        renderStrategy: Canvas.Immediate
        renderTarget: Canvas.Image
        property bool pending: false
        onMineChanged: if (mine) { pending = true; Qt.callLater(requestPaint); }
        onPaint: {
            if (!mine) return;
            const ctx = getContext("2d");
            ctx.reset();
            ctx.clearRect(0, 0, width, height);
            ctx.save();
            ctx.scale(p.scale / win.k, p.scale_y / win.k);
            ctx.translate(-p.x0, -p.y0);
            S.paint(ctx, Shot.items, { font: Theme.fontFamily });
            ctx.restore();
        }
        onPainted: if (mine && pending) {
            pending = false;
            const url = toDataURL("image/png");
            Qt.callLater(() => Shot.layerReady(url));
        }
    }

    // Hidden areas, previewed from a much smaller copy of the frame:
    // blocks for pixelate, a soft blur for blur. The image itself is
    // hidden by the daemon, in the screen's own pixels.
    Repeater {
        model: {
            Shot.revision;
            const l = Shot.items.filter(i => S.hideKind(i.kind));
            if (Shot.draft && S.hideKind(Shot.draft.kind)) l.push(Shot.draft);
            return l;
        }
        delegate: Item {
            required property var modelData
            readonly property var r: S.rectFrom(modelData.x1, modelData.y1, modelData.x2, modelData.y2)
            x: r.x - win.ox; y: r.y - win.oy; width: r.width; height: r.height
            visible: win.out !== null && S.intersects(r, win.out.rect)
            clip: true
            Image {
                x: -parent.x; y: -parent.y
                width: frameImg.width; height: frameImg.height
                source: frameImg.source
                sourceSize.width: win.out ? Math.max(8, Math.round(win.out.width / (modelData.kind === "blur" ? 40 : 18))) : 8
                sourceSize.height: win.out ? Math.max(8, Math.round(win.out.height / (modelData.kind === "blur" ? 40 : 18))) : 8
                smooth: modelData.kind === "blur"
                cache: true
            }
        }
    }

    // The drawings.
    Canvas {
        id: drawCanvas
        anchors.fill: parent
        renderStrategy: Canvas.Immediate
        renderTarget: Canvas.Image
        readonly property int rev: Shot.revision
        onRevChanged: requestPaint()
        onPaint: {
            const ctx = getContext("2d");
            ctx.reset();
            ctx.clearRect(0, 0, width, height);
            ctx.save();
            ctx.translate(-win.ox, -win.oy);
            S.paint(ctx, Shot.items, { font: Theme.fontFamily, draft: Shot.draft });
            ctx.restore();
        }
    }

    // Dimmed outside the selection.
    readonly property color dim: Qt.rgba(0, 0, 0, 0.45)
    Rectangle { visible: !win.localSel; anchors.fill: parent; color: win.dim }
    Item {
        visible: win.localSel !== null
        anchors.fill: parent
        readonly property var s: win.localSel || { x: 0, y: 0, width: 0, height: 0 }
        Rectangle { x: 0; y: 0; width: parent.width; height: Math.max(0, parent.s.y); color: win.dim }
        Rectangle { x: 0; y: parent.s.y + parent.s.height; width: parent.width; height: Math.max(0, parent.height - parent.s.y - parent.s.height); color: win.dim }
        Rectangle { x: 0; y: Math.max(0, parent.s.y); width: Math.max(0, parent.s.x); height: Math.max(0, Math.min(parent.s.height, parent.height - parent.s.y)); color: win.dim }
        Rectangle { x: parent.s.x + parent.s.width; y: Math.max(0, parent.s.y); width: Math.max(0, parent.width - parent.s.x - parent.s.width); height: Math.max(0, Math.min(parent.s.height, parent.height - parent.s.y)); color: win.dim }
    }

    // The selection: a frame in the accent color, handles, the size.
    Rectangle {
        id: selFrame
        visible: win.localSel !== null
        x: win.localSel ? win.localSel.x - 1 : 0
        y: win.localSel ? win.localSel.y - 1 : 0
        width: win.localSel ? win.localSel.width + 2 : 0
        height: win.localSel ? win.localSel.height + 2 : 0
        color: "transparent"
        border.width: 1.5
        border.color: Theme.accentFg
    }
    Repeater {
        model: Shot.phase === "edit" && win.localSel ? ["nw", "n", "ne", "e", "se", "s", "sw", "w"] : []
        delegate: Rectangle {
            required property string modelData
            readonly property var s: win.localSel
            readonly property real hx: modelData.indexOf("w") >= 0 ? s.x : (modelData.indexOf("e") >= 0 ? s.x + s.width : s.x + s.width / 2)
            readonly property real hy: modelData.indexOf("n") >= 0 ? s.y : (modelData.indexOf("s") >= 0 ? s.y + s.height : s.y + s.height / 2)
            width: 9; height: 9; radius: 2
            x: hx - width / 2; y: hy - height / 2
            color: Theme.accentFg
            border.width: 1.5
            border.color: "white"
        }
    }
    Rectangle {
        visible: win.localSel !== null && Shot.sizeLabel !== "" && S.contains(win.out ? win.out.rect : null, Shot.sel.x + 1, Shot.sel.y + 1)
        x: win.localSel ? Math.max(4, win.localSel.x) : 0
        y: win.localSel ? (win.localSel.y > sizeText.implicitHeight + 12 ? win.localSel.y - sizeText.implicitHeight - 10 : win.localSel.y + 6) : 0
        width: sizeText.implicitWidth + Theme.s2 * 2
        height: sizeText.implicitHeight + Theme.s1 * 2
        radius: Theme.radiusSm
        color: Qt.rgba(0, 0, 0, 0.7)
        Txt { id: sizeText; anchors.centerIn: parent; text: Shot.sizeLabel; color: "white"; role: "small" }
    }

    // The text being typed: the overlay of its display holds the keyboard.
    TextEdit {
        id: textEdit
        readonly property var it: Shot.editing
        readonly property bool here: it !== null && win.out !== null && S.contains(win.out.rect, it.x1, it.y1)
        visible: here
        x: it ? it.x1 - win.ox : 0
        y: it ? it.y1 - win.oy : 0
        width: Math.max(40, implicitWidth + 8)
        color: it ? it.color : "white"
        font.family: Theme.fontFamily
        font.weight: Font.DemiBold
        font.pixelSize: it ? S.SIZES.text[it.size] : 18
        selectionColor: Theme.accent
        selectedTextColor: Theme.accentText
        Accessible.role: Accessible.EditableText
        Accessible.name: Tr.t("Text on the screenshot")
        onHereChanged: if (here) { text = ""; Qt.callLater(() => forceActiveFocus()); }
        onTextChanged: if (here && Shot.editing) Shot.editing.text = text
        Keys.onPressed: e => {
            if ((e.key === Qt.Key_Return || e.key === Qt.Key_Enter) && !(e.modifiers & Qt.ShiftModifier)) {
                Shot.editing.text = text; Shot.commitText(); root.forceActiveFocus(); e.accepted = true;
            } else if (e.key === Qt.Key_Escape) {
                Shot.editing = null; Shot.revision++; root.forceActiveFocus(); e.accepted = true;
            }
        }
        Rectangle {
            anchors.fill: parent; anchors.margins: -4
            color: "transparent"; border.width: 1; border.color: Qt.rgba(1, 1, 1, 0.6); radius: 3
            z: -1
        }
    }

    // Pointer: select, move and resize the selection, draw.
    Item {
        id: root
        anchors.fill: parent
        focus: true
        Keys.onPressed: e => Shot.handleKey(e)

        MouseArea {
            id: ma
            anchors.fill: parent
            hoverEnabled: true
            acceptedButtons: Qt.LeftButton | Qt.RightButton
            enabled: Shot.phase === "select" || Shot.phase === "edit"
            property string action: ""       // new, handle, draw
            property string handle: ""
            property var start: null
            property var selStart: null
            property var before: null
            property bool moved: false
            readonly property real tol: 8

            function g(m) { return { x: win.ox + m.x, y: win.oy + m.y }; }
            function shapeOf() {
                if (Shot.phase !== "edit" || !Shot.sel) return Qt.CrossCursor;
                const p = g({ x: mouseX, y: mouseY });
                const h = S.handleAt(Shot.sel, p.x, p.y, tol);
                if (h === "nw" || h === "se") return Qt.SizeFDiagCursor;
                if (h === "ne" || h === "sw") return Qt.SizeBDiagCursor;
                if (h === "n" || h === "s") return Qt.SizeVerCursor;
                if (h === "e" || h === "w") return Qt.SizeHorCursor;
                if (h === "inside" && Shot.tool === "select") return Qt.SizeAllCursor;
                if (Shot.tool === "text" && h === "inside") return Qt.IBeamCursor;
                return Qt.CrossCursor;
            }
            cursorShape: { Shot.revision; Shot.tool; mouseX; mouseY; return shapeOf(); }

            onPressed: m => {
                root.forceActiveFocus();
                Shot.kbdOutput = win.name;
                const p = g(m);
                start = p; moved = false; before = Shot.snapshot();
                if (m.button === Qt.RightButton) { action = ""; return; }
                if (Shot.editing) { Shot.commitText(); action = ""; return; }
                if (Shot.phase === "select") { action = "new"; return; }
                const h = S.handleAt(Shot.sel, p.x, p.y, tol);
                if (Shot.tool === "select") {
                    if (h === "") { action = "new"; return; }
                    action = "handle"; handle = h; selStart = Object.assign({}, Shot.sel); return;
                }
                if (h !== "" && h !== "inside") { action = "handle"; handle = h; selStart = Object.assign({}, Shot.sel); return; }
                action = "draw";
                const base = { kind: Shot.tool, color: Shot.color, size: Shot.size };
                switch (Shot.tool) {
                case "pen": case "highlight":
                    Shot.draft = Object.assign(base, { points: [[p.x, p.y]] }); break;
                case "text":
                    Shot.startText(p.x, p.y, win.name); action = ""; break;
                case "marker":
                    // A click drops the circle; a drag gives it a tail
                    // that points where the button is released.
                    Shot.draft = Object.assign(base, { n: S.nextMarker(Shot.items), x1: p.x, y1: p.y }); break;
                default:
                    Shot.draft = Object.assign(base, { x1: p.x, y1: p.y, x2: p.x, y2: p.y });
                }
                Shot.revision++;
            }
            onPositionChanged: m => {
                const p = g(m);
                Shot.pointer = p;
                if (!pressed || !start) return;
                if (Math.abs(p.x - start.x) > 3 || Math.abs(p.y - start.y) > 3) moved = true;
                const shift = (m.modifiers & Qt.ShiftModifier) !== 0;
                if (action === "new") {
                    if (!moved) return;
                    Shot.sel = S.rectFrom(start.x, start.y, Math.max(Shot.box.x, Math.min(p.x, Shot.box.x + Shot.box.width)),
                                          Math.max(Shot.box.y, Math.min(p.y, Shot.box.y + Shot.box.height)));
                } else if (action === "handle") {
                    Shot.sel = S.dragSel(selStart, handle, p.x - start.x, p.y - start.y, Shot.box);
                } else if (action === "draw" && Shot.draft) {
                    const d = Shot.draft;
                    if (d.points) {
                        if (!S.addPoint(d.points, p.x, p.y)) return;
                    } else if (d.kind === "marker") {
                        // Ctrl: the point stays where the button went
                        // down and the circle follows the pointer.
                        S.aimMarker(d, start.x, start.y, p.x, p.y, (m.modifiers & Qt.ControlModifier) !== 0, shift);
                    } else {
                        let x2 = p.x, y2 = p.y;
                        if (shift) {
                            const dx = x2 - d.x1, dy = y2 - d.y1;
                            if (d.kind === "line" || d.kind === "arrow") {
                                // Shift: in steps of 15 degrees.
                                const q = S.snap(d.x1, d.y1, x2, y2);
                                x2 = q[0]; y2 = q[1];
                            } else {
                                // Shift: a square or a circle.
                                const s = Math.max(Math.abs(dx), Math.abs(dy));
                                x2 = d.x1 + (dx < 0 ? -s : s); y2 = d.y1 + (dy < 0 ? -s : s);
                            }
                        }
                        d.x2 = x2; d.y2 = y2;
                    }
                }
                Shot.revision++;
            }
            onReleased: m => {
                const p = g(m);
                if (action === "new") {
                    if (!moved) {
                        // A click: the window under it, else its display.
                        const w = S.windowAt(Bus.desktop.windows, Bus.desktop.workspaces, p.x, p.y);
                        const o = S.outputAt(Shot.outputs, p.x, p.y);
                        if (w || o) { Shot.choose(w || S.extent(o)); }
                    } else if (Shot.sel && Shot.sel.width >= 2 && Shot.sel.height >= 2) {
                        if (before.sel) Shot.pushUndo(before);
                        Shot.phase = "edit";
                    } else if (Shot.phase === "select") {
                        Shot.sel = null;
                    } else {
                        Shot.sel = before.sel;
                    }
                } else if (action === "handle") {
                    if (moved) Shot.pushUndo(before);
                } else if (action === "draw" && Shot.draft) {
                    const d = Shot.draft;
                    Shot.draft = null;
                    Shot.commit(d);
                }
                action = ""; start = null;
                Shot.revision++;
            }
            onWheel: w => {
                if (Shot.phase !== "edit") return;
                Shot.setSize(Shot.size + (w.angleDelta.y > 0 ? 1 : -1));
            }
        }
    }

    // A hint before the selection, on the display with the keyboard.
    Rectangle {
        visible: Shot.phase === "select" && Shot.kbdOutput === win.name
        anchors.horizontalCenter: parent.horizontalCenter
        y: Theme.s6 * 2
        width: hint.implicitWidth + Theme.s4 * 2
        height: hint.implicitHeight + Theme.s2 * 2
        radius: Theme.radiusMd
        color: Theme.surfaceAlt
        border.width: 1; border.color: Theme.border
        Txt {
            id: hint
            anchors.centerIn: parent
            text: Tr.t("Drag to select an area, click a window, or press Space for the whole display. Escape cancels.")
        }
    }

    ShotToolbar {
        id: toolbar
        visible: Shot.phase === "edit" && Shot.toolbarOutput !== null && Shot.toolbarOutput.name === win.name
        readonly property var s: win.localSel || { x: 0, y: 0, width: 0, height: 0 }
        readonly property real gap: Theme.s2
        x: Math.max(Theme.s2, Math.min(win.width - width - Theme.s2, s.x + s.width / 2 - width / 2))
        y: {
            const below = s.y + s.height + gap;
            if (below + height <= win.height - Theme.s2) return below;
            const above = s.y - gap - height;
            if (above >= Theme.s2) return above;
            return Math.max(Theme.s2, Math.min(win.height - height - Theme.s2, s.y + s.height - height - gap));
        }
        onDone: root.forceActiveFocus()
    }

    // All the keys, with F1 or ?.
    ShotHelp {
        visible: Shot.help && Shot.phase !== "idle" && (Shot.toolbarOutput ? Shot.toolbarOutput.name === win.name : Shot.kbdOutput === win.name)
        anchors.horizontalCenter: parent.horizontalCenter
        y: Theme.s6 * 2
    }

    onVisibleChanged: {
        win.note();
        if (visible && Shot.kbdOutput === win.name) Qt.callLater(() => root.forceActiveFocus());
    }
    Connections {
        target: Shot
        function onKbdOutputChanged() { if (win.visible && Shot.kbdOutput === win.name && !textEdit.here) root.forceActiveFocus(); }
    }
}
