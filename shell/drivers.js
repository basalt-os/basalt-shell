// Pure functions of Settings, Additional drivers (DriversSettings.qml):
// which part of the page shows, the steps of a change being applied, and
// where the Secure Boot step is. Everything comes from the system
// assistant's report (basalt drivers --json, its "page" block) and from
// what the page itself is doing; nothing here decides whether an install
// can work. No QML or Quickshell types here, so the same file runs in the
// shell (imported as a JavaScript resource) and in the unit tests
// (shell/tests, Node).

// pageOf: the assistant's page block, or one made from the older report
// fields (an assistant from before the page block: install, unavailable,
// installed, fallback and nothing more; such an assistant cannot install
// from this page).
function pageOf(info) {
    if (!info || info.coming_soon === true) return null;
    if (info.page && info.page.state) return info.page;
    const rec = info.recommendation || {};
    const st = info.state || {};
    const sb = info.secure_boot || {};
    const mok = !sb.efi || !sb.enabled ? "not-needed" : (sb.ca_enrolled ? "enrolled" : (sb.ca_pending ? "pending" : "needed"));
    const pg = { mok: mok, remedies: [], can_install: false, kernel: rec.kernel || "", channel: rec.channel || "" };
    switch (rec.action) {
    case "none": pg.state = "none"; break;
    case "guided": case "unsupported": case "unknown": pg.state = "unsupported"; break;
    case "unavailable":
        pg.state = "unavailable"; pg.reason = rec.reason || "no-definition";
        pg.remedies = ["wait-publish"];
        break;
    case "fallback":
        pg.state = "fallback"; pg.fallback_kind = "other"; pg.fallback_detail = st.reason || "";
        pg.snapshot = st.snapshot || ""; pg.remedies = st.snapshot ? ["rollback", "retry"] : ["retry"];
        break;
    case "installed":
        pg.state = st.mode === "trial" ? "restart" : "active"; pg.snapshot = st.snapshot || "";
        break;
    case "install":
        // The page installs through commands that came with the page
        // block (the license's checksum, the key, the steps); an
        // assistant without it would refuse them with its own usage
        // text. Say so plainly, with no Install button.
        pg.state = "unavailable"; pg.reason = "assistant-old"; pg.can_install = false;
        pg.remedies = ["update-assistant"];
        break;
    default: pg.state = "unsupported";
    }
    return pg;
}

// view: the main part of the page. busy says a change is being applied
// from this page (kind: install, remove, rollback, mok, channel); done
// says one finished in this session and waits for the restart.
function view(info, busy, done) {
    if (info === null || info === undefined) return "loading";
    if (info.coming_soon === true) return "coming-soon";
    const pg = pageOf(info);
    if (!pg) return "coming-soon";
    if (busy && busy !== "mok" && busy !== "channel") return "applying";
    if (done === "install" || done === "remove" || done === "rollback") return "restart-" + done;
    switch (pg.state) {
    case "none": case "unsupported": case "unchecked": case "unavailable": case "ready":
    case "restart": case "trial": case "active": case "fallback":
        return pg.state;
    }
    return "unsupported";
}

// The steps of each change, in the order the assistant runs them: its
// own snapshot first (not for a rollback or a key), each command (keys of
// basalt drivers progress), its checks last.
const stepKeys = {
    install: ["snapshot", "check", "definition", "channel", "packages", "arm", "checks"],
    remove: ["snapshot", "packages", "channels-off", "checks"],
    rollback: ["rollback", "checks"],
    mok: ["queue", "checks"],
    channel: ["definition", "channel", "checks"],
};

function stepsFor(kind) {
    return (stepKeys[kind] || []).slice();
}

// stepStates: for each step of kind, "done", "now" or "todo", from the
// running step's key (basalt drivers progress). Before the first step
// (waiting for the password) everything is "todo"; ok marks the end.
function stepStates(kind, key, ok) {
    const steps = stepsFor(kind);
    if (ok) return steps.map(() => "done");
    const i = steps.indexOf(key);
    return steps.map((s, j) => i < 0 ? "todo" : (j < i ? "done" : (j === i ? "now" : "todo")));
}

// otpGroups: the one-time password as it is read aloud and written down
// (4821 9037); it is typed without the space.
function otpGroups(otp) {
    const s = String(otp || "");
    return s.length === 8 ? s.substring(0, 4) + " " + s.substring(4) : s;
}

// mokPhase: where the Secure Boot step is.
//   "not-needed"   Secure Boot off, or the key is enrolled (nothing to show)
//   "enrolled-now" enrolled at this start, after the page asked for it
//   "needed"       not enrolled, nothing asked yet
//   "write-down"   a one-time password is shown; the person writes it down,
//                  then applies the request
//   "restart"      the request is queued: restart and confirm on the blue
//                  screen (the password is still on the page)
//   "waiting"      a request waits for the next start, but this page has
//                  no password for it (asked earlier, or in a terminal)
//   "not-confirmed" restarted, and the key was not enrolled
// pg: the page block; attempt: the daemon's mok_attempt; otp: the
// password shown now (memory only); queued: the request was applied from
// this page now.
function mokPhase(pg, attempt, otp, queued) {
    if (!pg) return "not-needed";
    const res = attempt ? attempt.result : "";
    if (pg.mok === "enrolled") return res === "enrolled" ? "enrolled-now" : "not-needed";
    if (pg.mok === "not-needed") return "not-needed";
    if (otp && queued) return "restart";
    if (otp) return "write-down";
    if (pg.mok === "pending") return "waiting";
    if (res === "not-enrolled") return "not-confirmed";
    return "needed";
}

// installEnabled: the Install button works only when the assistant says
// an install can work, the license is accepted, and nothing else is going
// on. The key may still wait for its confirmation (one restart does both).
function installEnabled(pg, accepted, busy) {
    return !!pg && pg.state === "ready" && pg.can_install === true && accepted === true && !busy;
}

// changeKind: the page's name for a driver change the assistant reports
// as running (basalt drivers progress: the action's kind), so the page
// picks up a change still being applied after the shell restarted (an
// update notice's Restart, basalt-shell-ui restart, a crash). "" for
// anything else.
function changeKind(actionKind) {
    switch (String(actionKind || "")) {
    case "driver.install": return "install";
    case "driver.remove": return "remove";
    case "snapshot.rollback": return "rollback";
    case "mok.enroll": return "mok";
    case "repo.enable": return "channel";
    }
    return "";
}
