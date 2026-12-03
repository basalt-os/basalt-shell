// Pure functions of the "Basalt shell was updated" notice (Bus.qml,
// UpdateNotice.qml). The shell UI and the daemon come from one package;
// after an upgrade under a running session they may differ. No QML or
// Quickshell types here, so the same file runs in the shell and in the
// unit tests (shell/tests, Node).

// dev: a development build (never asks for a restart).
function dev(v) {
    v = String(v || "").trim();
    return v === "" || v === "dev" || v.endsWith("-dev");
}

// unknownOp: the daemon's answer to an operation it does not have (an
// older daemon than this UI): "unknown op \"dock.set\"".
function unknownOp(err) {
    return typeof err === "string" && /^unknown op\b/.test(err);
}

// pending: does the session need a restart? ui is this UI's version,
// daemon the daemon's (state.version), report the daemon's own check
// (update.state: { pending }) or null for a daemon without it, unknown
// whether the daemon answered an operation with unknown op.
function pending(ui, daemon, report, unknown) {
    if (unknown) return true;
    if (report && report.pending) return true;
    if (!dev(ui) && !dev(daemon) && String(ui).trim() !== String(daemon).trim()) return true;
    return false;
}
