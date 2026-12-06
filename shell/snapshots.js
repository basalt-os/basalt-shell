// Pure functions of Settings, Snapshots (SnapshotsSettings.qml): which
// part of the page shows, which entries may be selected, what a selection
// deletes, the description check. Everything comes from the system
// assistant's page report (basalt snapshots page --json --cached); the
// keep rules, the cleanup list and the running and default snapshots are
// the assistant's, never decided here. No QML or Quickshell types, so the
// same file runs in the shell and in the unit tests (shell/tests, Node).

// view: loading, coming-soon (an assistant older than the page),
// unavailable (no btrfs, no snapper, the list could not be read), list.
function view(info) {
    if (info === null || info === undefined) return "loading";
    if (info.coming_soon === true) return "coming-soon";
    if (info.available !== true) return "unavailable";
    return "list";
}

// reason: why the page cannot work here (no_btrfs, no_snapper,
// unreadable), "-" when it can.
function reason(info) {
    if (!info || info.coming_soon === true || info.available === true) return "-";
    return info.reason || "unreadable";
}

function entries(info) {
    return info && Array.isArray(info.entries) ? info.entries : [];
}

// sizesMeasured: the report has sizes (btrfs quotas on).
function sizesMeasured(info) {
    const s = info && info.space ? info.space.state : "";
    return s === "measured" || s === "inconsistent";
}

// selectable: an entry the person may select for deletion. Never the
// snapshot the system runs from, the one the next start uses, the one
// started from the boot menu, or a transaction still running; nothing
// while a package transaction runs.
function selectable(info, e) {
    if (!info || !e || info.busy === true || info.read_only === true) return false;
    return !e.running && !e["default"] && !e.booted && e.keep !== "running-transaction";
}

// alone: an entry deleted only on its own (its own proposal, the sheet
// says what it is for): the snapshot "Undo the last update" or the NVIDIA
// driver's rollback needs, and a change that never finished.
function alone(e) {
    return !!e && (e.role === "undo" || e.role === "driver" || e.unfinished === true);
}

// selectableWith: selectable, given what is selected already (an entry
// that goes alone is never mixed with others).
function selectableWith(info, selected, e) {
    if (!selectable(info, e)) return false;
    const picked = entries(info).filter(x => selected && selected[x.number] && x.number !== e.number);
    if (picked.length === 0) return true;
    if (alone(e)) return false;
    return !picked.some(alone);
}

// changesOffered: rollbacks and new snapshots are offered (not on a
// read-only start from the boot menu, not on a layout rollbacks cannot
// work on, not while a package change runs).
function changesOffered(info) {
    return !!info && info.read_only !== true && !info.unsupported && info.busy !== true;
}

// rollbackable: an entry the system may go back to. Not the one the next
// start already uses, not while a transaction runs.
function rollbackable(info, e) {
    if (!changesOffered(info) || !e) return false;
    if (e["default"] === true || e.unfinished === true) return false;
    return true;
}

// selectionNumbers: every snapshot of the selected entries (a pair's
// both), sorted, only of entries still selectable.
function selectionNumbers(info, selected) {
    const out = [];
    for (const e of entries(info)) {
        if (!selected || !selected[e.number] || !selectable(info, e)) continue;
        for (const n of e.numbers || [e.number]) if (out.indexOf(n) < 0) out.push(n);
    }
    out.sort((a, b) => a - b);
    return out;
}

// selectionBytes: what deleting the selection frees at least (-1: not
// measured for every entry).
function selectionBytes(info, selected) {
    let sum = 0;
    for (const e of entries(info)) {
        if (!selected || !selected[e.number] || !selectable(info, e)) continue;
        if (typeof e.exclusive_bytes !== "number" || e.exclusive_bytes < 0) return -1;
        sum += e.exclusive_bytes;
    }
    return sum;
}

// cleanupEntries: the entries the assistant's cleanup plan deletes.
function cleanupEntries(info) {
    const plan = info && info.cleanup ? info.cleanup.snapshots || [] : [];
    return entries(info).filter(e => (e.numbers || [e.number]).some(n => plan.indexOf(n) >= 0));
}

// descriptionError: why a description cannot be used ("" when it can);
// the assistant checks the same rule.
function descriptionError(d) {
    if (typeof d !== "string" || d.length === 0) return "empty";
    if (d.trim() !== d) return "spaces";
    if (Array.from(d).length > 80) return "long";
    if (d.charAt(0) === "-") return "dash";
    for (const ch of d) {
        const c = ch.codePointAt(0);
        if (c < 128) {
            if (/[A-Za-z0-9 ]/.test(ch) || ".,:;()'!?-_/+#&@".indexOf(ch) >= 0) continue;
            return "char";
        }
        // Letters and digits of other scripts: the assistant has the last
        // word (Unicode letter and digit classes); control characters and
        // other spaces never pass.
        if (c <= 0x9f || /\s/.test(ch)) return "char";
    }
    return "";
}

// summaryParts: the counts of a package transaction, for the entry line.
function summaryParts(e) {
    const s = e && e.summary;
    if (!s || s.error) return null;
    return { installed: s.installed || 0, updated: s.updated || 0, removed: s.removed || 0, names: s.names || [] };
}

// labView: what the page shows, one line for the lab (Ui.snapshotsView).
function labView(info, refreshing, mode) {
    const v = view(info);
    if (v !== "list") return [v, reason(info)].join(" ");
    const e = entries(info);
    return [v, "entries=" + e.length, "space=" + (info.space ? info.space.state : "-"),
            "pending=" + (info.rollback_pending ? "yes" : "no"), "busy=" + (info.busy ? "yes" : "no"),
            "cleanup=" + (info.cleanup && info.cleanup.snapshots ? info.cleanup.snapshots.length : 0),
            "refreshing=" + (refreshing ? "yes" : "no"), "mode=" + (mode || "-"),
            "readonly=" + (info.read_only ? info.booted_number : "no"), "unsupported=" + (info.unsupported ? "yes" : "no"),
            "free=" + (info.space && info.space.size_bytes > 0 ? "yes" : "no"), "measured=" + (info.space && info.space.measured ? "yes" : "no"),
            "notices=" + (info.notices ? info.notices.length : 0)].join(" ");
}
