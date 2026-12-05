import QtQuick
import Quickshell

// The confirmation sheet's content (ConfirmContent.qml), offscreen:
// Confirm takes no input until the request was shown for a moment and
// every step was shown, measured after the list of that request was laid
// out. Run by scripts/qml-test.sh (a copy next to the shell's QML).
ShellRoot {
    id: root
    property int fails: 0
    property int approvals: 0
    property int step: 0

    function check(ok, what) {
        console.warn((ok ? "PASS " : "FAIL ") + what);
        if (!ok) fails++;
    }
    function plan(id, n) {
        const steps = [];
        for (let i = 0; i < n; i++) steps.push("Switch to workspace " + (i % 3 + 1) + " (step " + (i + 1) + ")");
        return { id: id, plan: true, plan_hash: "h-" + id, origin: "mcp", from: "test", steps: steps,
                 calls: steps.map(_ => ({ action: "workspace.switch" })), step_info: [] };
    }
    function show(p) { c.begin(p); c.shown = p; }
    function overflows() { return c.list.contentHeight > c.list.height + 1; }
    function toEnd() { c.list.contentY = c.list.contentHeight - c.list.height; }
    // Confirm as a click or Return on the button would, and as the sheet's
    // own decide (Escape and the buttons go through it).
    function tryConfirm() { const before = approvals; c.confirmButton.clicked(); if (approvals === before) c.decide(true); }

    // [delay before, action]: run in order.
    readonly property var script: [
        // The first sheet of the session: 20 steps, sizes never measured before.
        [0, () => { c.maxHeight = 620; show(plan("a", 20)); tryConfirm(); check(approvals === 0, "nothing confirms right away") }],
        [1000, () => { check(overflows(), "20 steps overflow the list (" + Math.round(c.list.contentHeight) + " in " + Math.round(c.list.height) + ")");
                       check(c.armed && !c.seenAll && !c.canConfirm, "first sheet, 20 steps: armed but not seen, Confirm off");
                       tryConfirm(); check(approvals === 0, "Confirm and Enter do nothing before the steps were seen") }],
        [0, () => toEnd()],
        [300, () => { check(c.seenAll && c.canConfirm, "scrolled to the end: Confirm on"); tryConfirm(); check(approvals > 0, "then it confirms"); approvals = 0 }],
        // A short request, then a long one.
        [0, () => show(plan("b", 1))],
        [1000, () => check(c.canConfirm, "a short request that fits: Confirm on")],
        [0, () => show(plan("c", 20))],
        [1000, () => { check(!c.seenAll && !c.canConfirm, "a long request after a short one: not seen"); tryConfirm(); check(approvals === 0, "and it does not confirm") }],
        // A long request after a long one that was seen.
        [0, () => toEnd()],
        [300, () => check(c.seenAll, "the long one seen")],
        [0, () => show(plan("d", 20))],
        [1000, () => check(!c.seenAll && !c.canConfirm, "a long request after a long one that was seen: not seen")],
        // The same request updated (another object, same id and hash): what
        // was seen stays.
        [0, () => toEnd()],
        [300, () => { check(c.seenAll, "seen"); const p = plan("d", 20); show(p) }],
        [300, () => check(c.seenAll, "the same request updated keeps what was seen")],
        // A list that fits.
        [0, () => show(plan("e", 3))],
        [1000, () => check(c.seenAll && c.canConfirm, "a list that fits: Confirm on")],
        // The sheet resized while shown.
        [0, () => show(plan("f", 20))],
        [1000, () => check(!c.seenAll, "20 steps, not seen")],
        [0, () => { c.maxHeight = 600 }],
        [400, () => check(!c.seenAll, "made smaller: still not seen")],
        [0, () => { c.maxHeight = 3000 }],
        [400, () => check(!overflows() && c.seenAll, "made large enough for every step: seen")],
        [0, () => { c.maxHeight = 620 }],
        [400, () => check(c.seenAll, "smaller again: what was seen stays")],
        // Armed only after 0.7 s, even when everything fits.
        [0, () => { show(plan("g", 2)); tryConfirm() }],
        [200, () => { tryConfirm(); check(approvals === 0, "Confirm does nothing in its first 0.7 s") }],
        [800, () => { tryConfirm(); check(approvals === 1, "then it confirms") }],
        [0, () => { console.warn("DONE " + (fails === 0 ? "ok" : "failed")); Qt.exit(fails === 0 ? 0 : 1) }],
    ]
    Timer {
        id: runner
        interval: 1
        running: true
        onTriggered: {
            const s = root.script[root.step];
            s[1]();
            root.step++;
            if (root.step < root.script.length) {
                runner.interval = Math.max(1, root.script[root.step][0]);
                runner.start();
            }
        }
    }

    FloatingWindow {
        id: w
        implicitWidth: 680
        implicitHeight: 900
        visible: true
        ConfirmContent {
            id: c
            x: 20; y: 20
            width: 600
            height: implicitHeight
            onDecided: approve => { if (approve) root.approvals++; }
        }
    }
}
