// Pure functions of Settings, Updates and channels (UpdatesSettings.qml):
// whether a channel can be turned on here, and the one line a person
// reads when a change did not work. No QML or Quickshell types here, so
// the same file runs in the shell (imported as a JavaScript resource) and
// in the unit tests (shell/tests, Node).

// The channels the basalt-nonfree-release package defines.
const nonfreeChannels = ["basalt-nonfree", "basalt-nonfree-testing"];

// channelAvailable: can this channel be turned on here? Channels defined
// by basalt-release always can. A channel defined by basalt-nonfree-release
// needs two things:
// - its own repository published: the daemon fetched its repomd.xml
//   (c.published, from channels.state). basalt-nonfree-release can be
//   installed long before a driver build is published, and a channel
//   turned on before that leaves dnf failing on a 404;
// - the definition: defined here already, or basalt-nonfree-release
//   installed or offered by the enabled repositories according to dnf's
//   cached metadata (the assistant's drivers report,
//   state.nonfree_available and state.release_package).
// Until then the page shows it as not available yet. Anything unknown (a
// report not read yet, an assistant or daemon without the field) counts as
// not available. A channel that is on can always be turned off.
function channelAvailable(c, chan, drv) {
    if (!c) return false;
    if (nonfreeChannels.indexOf(c.id) < 0) return true;
    if (c.enabled) return true;
    if (c.published !== true) return false;
    if (c.defined) return true;
    const st = drv && drv.state ? drv.state : null;
    if (!st) return false;
    return st.release_package === true || st.nonfree_available === true;
}

// failureKind reads the assistant's report of a change that did not work
// (or an error from storing the proposal) and names what went wrong, for
// a one line message; the report itself stays under Details.
//   unpublished: a package the change needs is not in any repository
//   network:     the repositories could not be reached
//   signature:   a package or the repository metadata failed its signature check
//   space:       the disk is full
//   refused:     the approval (password) was not given
//   "":          anything else
function failureKind(text) {
    const t = String(text || "");
    if (/No match for argument|Unable to find a match|No package [^\n]* available|is not published yet/i.test(t)) return "unpublished";
    if (/Curl error|Cannot download|Failed to download metadata|Could not resolve host|Cannot prepare internal mirrorlist|Network is unreachable|Connection timed out/i.test(t)) return "network";
    if (/GPG check FAILED|signature[^\n]*(not ok|invalid|bad)|not signed|Public key for [^\n]* is not installed|repomd\.xml[^\n]*signature/i.test(t)) return "signature";
    if (/No space left on device|Not enough free space|need[^\n]* more space/i.test(t)) return "space";
    if (/Request dismissed|Not authorized|Authentication failed|Error executing command as another user/i.test(t)) return "refused";
    return "";
}

// firstLine: the first non-empty line of an error, cut at a word to at
// most max characters, for a status line (the rest goes under Details).
function firstLine(text, max) {
    const lines = String(text || "").split("\n").map(l => l.trim()).filter(l => l !== "");
    let s = lines.length > 0 ? lines[0] : "";
    const n = max || 160;
    if (s.length > n) {
        s = s.slice(0, n);
        const sp = s.lastIndexOf(" ");
        if (sp > n / 2) s = s.slice(0, sp);
    }
    return s;
}

// freshHours: a check older than this no longer counts as "up to date".
// The assistant checks once a day (basalt-updates-check.timer, randomized
// by up to two hours and caught up after a start), so a computer that is
// on and connected always has a check younger than about 26 hours; 48
// hours lets one missed day (the computer was off) pass without a word,
// and after that the page says how old the last check is instead of "up
// to date".
const freshHours = 48;

// checkView reads how the last check for updates went (the assistant's
// report, field check: one entry per repository) for the page:
//   state:    "ok", "offline" (some could not be checked for a passing
//             reason: no connection, a server error, a network sign-in
//             page; said quietly), "failed" (a lasting reason), "running",
//             "incomplete" (a check did not finish: nothing counts as
//             checked), "never", or "unknown" (an assistant that does not
//             say)
//   upToDate: true only when every repository was checked by a check
//             younger than freshHours and nothing is waiting
//   stale:    the last check that worked is older than freshHours
//   ageDays:  whole days since the last check that worked
//   failed:   the repositories that could not be checked, Basalt's first
//   clock:    "behind" or "ahead" when the dates say the clock is wrong
//   lastOk:   the last check in which every repository worked
//   notice:   worth telling now (the assistant decides)
function checkView(upd, now) {
    const t = now || Date.now();
    const v = { state: "unknown", upToDate: false, stale: false, ageDays: 0, failed: [], clock: "", lastOk: "", at: "", notice: false,
                offlineDays: 7, transportHours: 48, skipped: 0, listError: false };
    if (!upd) return v;
    const n = upd.updates ? upd.updates.length : 0;
    const c = upd.check || null;
    v.lastOk = String(upd.checked || "");
    const last = Date.parse(v.lastOk);
    if (!isNaN(last)) {
        v.ageDays = Math.max(0, Math.floor((t - last) / 86400000));
        v.stale = (t - last) > freshHours * 3600000;
    }
    if (!c) {
        // An assistant older than the per repository check: its errors
        // still mean "not checked".
        const errs = upd.errors || [];
        v.state = errs.length > 0 ? "failed" : (v.lastOk ? "unknown" : "never");
        v.upToDate = n === 0 && errs.length === 0 && v.lastOk !== "" && !v.stale;
        return v;
    }
    const known = ["ok", "offline", "failed", "never", "running", "incomplete"];
    v.state = known.indexOf(c.state) >= 0 ? c.state : "failed";
    v.at = String(c.at || "");
    v.notice = c.notice === true;
    v.clock = c.clock && (c.clock.suspect === "behind" || c.clock.suspect === "ahead") ? c.clock.suspect : "";
    if (c.offline_limit_hours > 0) v.offlineDays = Math.round(c.offline_limit_hours / 24);
    if (c.transport_limit_hours > 0) v.transportHours = c.transport_limit_hours;
    v.skipped = c.skipped || 0;
    v.listError = !!c.list_error;
    v.failed = (c.repos || []).filter(r => r && r.ok !== true);
    v.upToDate = v.state === "ok" && n === 0 && !v.stale && v.lastOk !== "";
    return v;
}

// causeKind names the sentence for one repository that could not be
// checked: expired, expired-clock (it may be the clock), behind, ahead,
// certificate, mismatch, unreachable, timeout, transport, config, other.
function causeKind(r) {
    switch (r && r.cause) {
    case "signature_expired": return r.clock === "ahead" ? "expired-clock" : "expired";
    case "signature_not_yet_valid": return "behind";
    case "clock": return r.clock === "behind" ? "behind" : (r.clock === "ahead" ? "ahead" : "certificate");
    case "signature_mismatch": return "mismatch";
    case "unreachable": return "unreachable";
    case "timeout": return "timeout";
    case "transport": return "transport";
    case "config": return "config";
    }
    return "other";
}

// outageDays: whole days since the first failed check of the current run
// of failures (never since the repository last worked: a computer that was
// switched off was not failing).
function outageDays(r, now) {
    return daysSince(r ? r.failing_since : "", now);
}

// systemRepo: one of the system's own repositories (Basalt's or
// Fedora's), as opposed to a source the person added.
function systemRepo(r) {
    return !!r && (r.basalt === true || r.fedora === true || r.id === "*");
}

// daysSince: whole days from an RFC 3339 time to now (ms), 0 when unknown.
function daysSince(iso, now) {
    const t = Date.parse(iso || "");
    if (isNaN(t)) return 0;
    return Math.max(0, Math.floor((now - t) / 86400000));
}
