pragma Singleton

import QtQuick
import Quickshell
import Quickshell.Io
import "shot.js" as S

// The screenshot tool (docs/design.md, Screenshots): Print freezes every
// display, the person selects an area across them (or a window with a
// click, or the whole display with Space), draws on it in the same
// frozen picture, then copies it (Return), saves it (Ctrl+S) or both
// (Shift+Return); Escape cancels. Shift+Print starts on the whole display,
// Alt+Print on the focused window.
//
// The daemon freezes the displays (shot.begin: one capture per display
// at its native resolution, in its private runtime directory), composes
// the image and copies or saves it (shot.finish). This UI shows the
// frozen frames (ShotOverlay, one per display), keeps the selection and
// the drawings in layout coordinates, and paints the drawings for the
// daemon as a transparent layer of exactly the image's size. Areas to
// hide (blur, pixelate) are sent as rectangles: the daemon hides them in
// the screen's own pixels, so they never leave it readable.
//
// The tool never opens over the lock screen (the compositor runs no key
// binding then, and the daemon refuses) nor over the shell's password
// dialog or another of its dialogs: it says so and stays closed. When the
// screen locks or a dialog opens while it is open, it is cancelled and
// the frozen frames are removed.
Singleton {
    id: shot

    // idle, starting (asked the daemon), select (no area yet), edit
    // (area chosen, drawing), busy (composing).
    property string phase: "idle"
    readonly property bool active: phase === "select" || phase === "edit" || phase === "busy"
    // Tell the rest of the shell (Ui.shotActive): grid, dock and window
    // keys wait while the frozen frame is up.
    onActiveChanged: Ui.shotActive = shot.active
    property var frame: null
    readonly property var outputs: frame ? frame.outputs : []
    readonly property var box: S.bounds(outputs)
    property string mode: "region"
    property var sel: null
    // The drawing tool, its color and thickness (kept for the next time).
    property string tool: "arrow"
    property int colorIndex: 0
    readonly property string color: S.COLORS[colorIndex]
    property int size: 1
    // Drawings in layout coordinates ({kind, color, size, x1, y1, x2, y2}
    // or {kind, points} for strokes; text, n for markers).
    property var items: []
    property var undoStack: []
    property var redoStack: []
    property var draft: null
    property var editing: null          // the text being typed, or null
    property int revision: 0            // repaint the drawings
    property bool help: false
    // The display whose overlay holds the keyboard: the focused one, then
    // the one last clicked (text typed there goes to its field).
    property string kbdOutput: ""
    // The pointer, in layout coordinates (Space or Return picks the
    // display under it).
    property var pointer: null
    // Each display's overlay: whether its frame is drawn (the lab reads it).
    property var overlays: ({})
    function noteOverlay(name, info) { const o = Object.assign({}, shot.overlays); o[name] = info; shot.overlays = o; }
    // The finished image's plan while its drawings layer is painted
    // (ShotOverlay's export canvas), and what to do with the layer.
    property var exportPlan: null
    property var _send: null
    property var _laterMode: ""

    readonly property var plan: sel ? S.plan(outputs, sel) : null
    readonly property string sizeLabel: plan ? plan.width + " × " + plan.height : ""
    // Where the toolbar goes: the display under the bottom middle of the
    // selection (else under its middle).
    readonly property var toolbarOutput: {
        if (!sel) return null;
        const cx = sel.x + sel.width / 2;
        return S.outputAt(outputs, cx, Math.min(sel.y + sel.height, box.y + box.height - 1))
            || S.outputAt(outputs, cx, sel.y + sel.height / 2) || (outputs.length ? outputs[0] : null);
    }

    function output(name) { return outputs.find(o => o.name === name) || null; }

    // ---- Opening and closing

    function take(m) {
        // Settings, Shortcuts while it records a key: the press of a key
        // the compositor already binds to the tool is told to the page.
        if (Ui.keyRecorder) { Ui.keyRecorder(m); return; }
        if (shot.phase !== "idle") return;
        if (Ui.locked) return;
        if (Ui.polkitActive || Ui.secretActive) { shot.notice(Tr.t("Close the password dialog first: the screenshot tool does not open over it.")); return; }
        if (Ui.modal) { shot.notice(Tr.t("Answer the open dialog first, then take the screenshot.")); return; }
        shot.phase = "starting";
        shot.mode = m;
        Bus.call("shot.begin", { mode: m }, (ok, res) => {
            if (!ok) { shot.phase = "idle"; shot.notice(String(res)); return; }
            if (Ui.locked || Ui.modal || shot.phase !== "starting") {
                Bus.call("shot.cancel", { id: res.id });
                if (shot.phase === "starting") shot.phase = "idle";
                return;
            }
            shot.frame = res;
            shot.items = []; shot.undoStack = []; shot.redoStack = [];
            shot.draft = null; shot.editing = null; shot.help = false; shot.exportPlan = null;
            shot.kbdOutput = res.focused_output || (res.outputs.length ? res.outputs[0].name : "");
            const focused = shot.output(shot.kbdOutput) || res.outputs[0];
            let preset = null;
            if (m === "window" && res.focused_window) preset = shot.clip(res.focused_window);
            if (!preset && m !== "region" && focused) preset = S.extent(focused);
            shot.sel = preset;
            shot.phase = preset ? "edit" : "select";
            // Shell surfaces that were open are in the picture; they give
            // up the keyboard now.
            Ui.closeAll();
            Ui.focusVisible = false;
            shot.revision++;
        });
    }
    // From the launcher: after it closed, so it is not in the picture.
    function later(m) { shot._laterMode = m; laterTimer.restart(); }
    Timer { id: laterTimer; interval: 450; onTriggered: shot.take(shot._laterMode) }

    function clip(r) {
        const b = shot.box;
        const x0 = Math.max(r.x, b.x), y0 = Math.max(r.y, b.y);
        const x1 = Math.min(r.x + r.width, b.x + b.width), y1 = Math.min(r.y + r.height, b.y + b.height);
        return x1 - x0 >= 1 && y1 - y0 >= 1 ? { x: x0, y: y0, width: x1 - x0, height: y1 - y0 } : null;
    }

    function reset() {
        shot.phase = "idle";
        shot.frame = null; shot.sel = null; shot.items = []; shot.undoStack = []; shot.redoStack = [];
        shot.draft = null; shot.editing = null; shot.help = false; shot.exportPlan = null; shot._send = null;
    }
    function cancel() {
        if (shot.phase === "idle") return;
        if (shot.frame) Bus.call("shot.cancel", { id: shot.frame.id });
        shot.reset();
    }

    function notice(text) {
        Notifs._push({ appName: Tr.t("Screenshot"), appIcon: "", image: "", summary: text, body: "", urgency: "normal",
                       actions: [], agent: false });
    }

    // ---- Finishing: copy (Return), save (Ctrl+S) or both (Shift+Return)

    function finish(copy, save) {
        if (shot.phase !== "edit" || !shot.sel || !shot.frame) return;
        shot.commitText();
        shot.draft = null;
        const id = shot.frame.id, selection = Object.assign({}, shot.sel), kind = shot.mode;
        const hidden = S.hides(shot.items);
        const drawings = S.drawn(shot.items);
        shot.phase = "busy";
        const send = layer => {
            shot.exportPlan = null;
            shot._send = null;
            // The picture goes away at once; the daemon finishes the file.
            shot.phase = "idle";
            Bus.call("shot.finish", { id: id, selection: selection, hides: hidden, layer: layer, copy: copy, save: save, kind: kind },
                     (ok, res) => shot.done(ok, res, copy, save));
            shot.frame = null; shot.sel = null; shot.items = []; shot.undoStack = []; shot.redoStack = []; shot.editing = null;
        };
        if (drawings === 0) { send(""); return; }
        Bus.call("shot.plan", { id: id, selection: selection }, (ok, p) => {
            if (!ok) { shot.phase = "edit"; shot.notice(String(p)); return; }
            shot._send = send;
            shot.exportPlan = p;      // the export canvas paints, then layerReady
        });
    }
    function layerReady(dataUrl) {
        if (shot._send) shot._send(dataUrl);
    }
    function done(ok, res, copy, save) {
        if (!ok) {
            Notifs._push({ appName: Tr.t("Screenshot"), appIcon: "", image: "", summary: Tr.t("The screenshot could not be finished"),
                           body: String(res), urgency: "normal", actions: [], agent: false });
            return;
        }
        const path = res.path || "";
        const folder = res.folder || "";
        let summary = Tr.t("Screenshot copied");
        if (path && res.copied) summary = Tr.t("Screenshot copied and saved");
        else if (path) summary = Tr.t("Screenshot saved");
        let body = path ? path : Tr.t("Paste it with Ctrl+V.");
        if (res.error) body = body + "\n" + res.error;
        // Plain data only (Notifs.qml): the button runs xdg-open.
        const acts = S.folderActions(folder, Tr.t("Open folder"));
        Notifs._push({ appName: Tr.t("Screenshot"), appIcon: "", image: path ? "file://" + path : "", summary: summary, body: body,
                       urgency: "normal", actions: acts, agent: false });
    }

    // ---- Drawings and history

    function snapshot() { return { items: shot.items.slice(), sel: shot.sel ? Object.assign({}, shot.sel) : null }; }
    function pushUndo(snap) {
        shot.undoStack = shot.undoStack.concat([snap || shot.snapshot()]).slice(-200);
        shot.redoStack = [];
    }
    function commit(it) {
        if (!S.meaningful(it)) return;
        shot.pushUndo();
        shot.items = shot.items.concat([it]);
        shot.revision++;
    }
    function undo() {
        if (shot.editing) { shot.editing = null; shot.revision++; return; }
        if (shot.undoStack.length === 0) return;
        const prev = shot.undoStack[shot.undoStack.length - 1];
        shot.redoStack = shot.redoStack.concat([shot.snapshot()]);
        shot.undoStack = shot.undoStack.slice(0, -1);
        shot.items = prev.items; shot.sel = prev.sel;
        shot.revision++;
    }
    function redo() {
        if (shot.redoStack.length === 0) return;
        const next = shot.redoStack[shot.redoStack.length - 1];
        shot.undoStack = shot.undoStack.concat([shot.snapshot()]);
        shot.redoStack = shot.redoStack.slice(0, -1);
        shot.items = next.items; shot.sel = next.sel;
        shot.revision++;
    }
    function startText(x, y, outName) {
        shot.commitText();
        shot.editing = { kind: "text", x1: x, y1: y, color: shot.color, size: shot.size, text: "" };
        shot.kbdOutput = outName;
        shot.revision++;
    }
    function commitText() {
        if (!shot.editing) return;
        const it = shot.editing;
        shot.editing = null;
        shot.commit(it);
        shot.revision++;
    }
    function setTool(t) {
        shot.commitText();
        shot.tool = t;
    }
    function setSize(s) {
        shot.size = Math.max(0, Math.min(4, s));
        if (shot.editing) { shot.editing = Object.assign({}, shot.editing, { size: shot.size }); shot.revision++; }
    }
    function setColor(i) {
        shot.colorIndex = i;
        if (shot.editing) { shot.editing = Object.assign({}, shot.editing, { color: shot.color }); shot.revision++; }
    }
    // The selection becomes a display or a window.
    function choose(r) {
        const c = shot.clip(r);
        if (!c) return;
        if (shot.sel) shot.pushUndo();
        shot.sel = c;
        shot.phase = "edit";
        shot.revision++;
    }

    // ---- Keys (from the overlay that holds the keyboard)

    function handleKey(e) {
        const ctrl = (e.modifiers & Qt.ControlModifier) !== 0;
        const shift = (e.modifiers & Qt.ShiftModifier) !== 0;
        const alt = (e.modifiers & (Qt.AltModifier | Qt.MetaModifier)) !== 0;
        if (shot.phase === "busy" || shot.phase === "starting") { e.accepted = true; return; }
        switch (e.key) {
        case Qt.Key_Escape:
            if (shot.help) shot.help = false;
            else if (shot.draft) { shot.draft = null; shot.revision++; }
            else shot.cancel();
            e.accepted = true; return;
        case Qt.Key_F1:
            shot.help = !shot.help; e.accepted = true; return;
        case Qt.Key_Return:
        case Qt.Key_Enter:
            if (shot.phase === "select") { shot.chooseDisplay(); e.accepted = true; return; }
            shot.finish(true, shift); e.accepted = true; return;
        case Qt.Key_Space:
            if (shot.phase === "select") { shot.chooseDisplay(); e.accepted = true; return; }
            break;
        case Qt.Key_Left: case Qt.Key_Right: case Qt.Key_Up: case Qt.Key_Down:
            if (shot.phase === "edit" && shot.sel && !alt) {
                const name = e.key === Qt.Key_Left ? "Left" : (e.key === Qt.Key_Right ? "Right" : (e.key === Qt.Key_Up ? "Up" : "Down"));
                shot.pushUndo();
                shot.sel = S.nudgeSel(shot.sel, name, ctrl ? 10 : 1, shift, shot.box);
                shot.revision++;
                e.accepted = true; return;
            }
            break;
        }
        if (ctrl && !alt) {
            switch (e.key) {
            case Qt.Key_Z: if (shift) shot.redo(); else shot.undo(); e.accepted = true; return;
            case Qt.Key_Y: shot.redo(); e.accepted = true; return;
            case Qt.Key_C: shot.finish(true, false); e.accepted = true; return;
            case Qt.Key_S: if (shift) shot.finish(true, true); else shot.finish(false, true); e.accepted = true; return;
            }
            return;
        }
        if (alt) return;
        if (e.text === "?") { shot.help = !shot.help; e.accepted = true; return; }
        if (e.text === "[" || e.text === "-") { shot.setSize(shot.size - 1); e.accepted = true; return; }
        if (e.text === "]" || e.text === "+" || e.text === "=") { shot.setSize(shot.size + 1); e.accepted = true; return; }
        if (e.key >= Qt.Key_1 && e.key <= Qt.Key_8 && !shift) { shot.setColor(e.key - Qt.Key_1); e.accepted = true; return; }
        const t = e.text.length === 1 && !shift ? S.toolByKey(e.text) : "";
        if (t) { shot.setTool(t); e.accepted = true; return; }
    }
    // Space or Return before any selection: the display under the
    // pointer, else the focused one.
    function chooseDisplay() {
        const p = shot.pointer;
        const o = (p ? S.outputAt(shot.outputs, p.x, p.y) : null) || shot.output(shot.kbdOutput) || shot.outputs[0];
        if (o) shot.choose(S.extent(o));
    }

    // The screen locks, or a dialog takes over: the frozen picture goes.
    Connections {
        target: Ui
        function onLockedChanged() { if (Ui.locked) shot.cancel(); }
        function onModalChanged() { if (Ui.modal) shot.cancel(); }
    }

    IpcHandler {
        target: "screenshot"
        // Key bindings (Settings, Keyboard, Shortcuts): region, display,
        // window.
        function take(m: string): void { shot.take(m); }
        // The launcher's entry: once the launcher has closed.
        function later(m: string): void { shot.later(m); }
        // For the lab (lab/screenshot): the phase, the selection, the
        // drawings and the size of the image.
        function state(): string {
            return JSON.stringify({ phase: shot.phase, tool: shot.tool, sel: shot.sel, items: shot.items.length,
                                    kinds: shot.items.map(i => i.kind), editing: shot.editing !== null,
                                    steps: shot.items.filter(i => i.kind === "marker").map(i => ({ n: i.n, x1: i.x1, y1: i.y1, x2: i.x2, y2: i.y2 })),
                                    plan: shot.plan, kbd: shot.kbdOutput, help: shot.help, overlays: shot.overlays });
        }
    }
}
