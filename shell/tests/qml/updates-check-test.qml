import QtQuick
import Quickshell
import Quickshell.Io

// Settings, Updates and channels (UpdatesSettings.qml) and the check for
// updates per repository, offscreen: the page never says "Basalt OS is up
// to date" when a repository could not be checked; it names the
// repository, the cause, the last good check and what to do (Date and
// time when the clock looks wrong); a short outage is said quietly; the
// state goes away when a check works. Then the daemon's tagged
// notification is withdrawn (Notifs.qml). In English and in Brazilian
// Portuguese (the real catalog). Run by scripts/qml-test.sh.
ShellRoot {
    id: root
    property int fails: 0

    function check(ok, what) {
        console.warn((ok ? "PASS " : "FAIL ") + what);
        if (!ok) fails++;
    }
    function all(item, out) {
        out = out || [];
        for (let i = 0; i < item.children.length; i++) {
            out.push(item.children[i]);
            all(item.children[i], out);
        }
        return out;
    }
    function shown(item) {
        for (let p = item; p; p = p.parent) if (!p.visible) return false;
        return true;
    }
    function texts() { return all(page).filter(x => x.text !== undefined && typeof x.text === "string" && x.text !== "" && shown(x)).map(x => x.text); }
    function has(s) { return texts().some(x => x.indexOf(s) >= 0); }
    function e2e(name) { return all(page).find(x => x.objectName === "e2e:" + name && shown(x)) || null; }

    FileView { id: ptFile; path: (Quickshell.env("BASALT_TEST_LOCALE_DIR") || "/nonexistent") + "/pt_BR.json"; blockLoading: true; printErrors: false }
    readonly property var pt: { try { return JSON.parse(ptFile.text() || "{}"); } catch (e) { return {}; } }

    Item {
        width: 900; height: 4000
        UpdatesSettings { id: page; width: 900; visible: true }
    }

    // Times relative to the clock the page reads (a check older than 48
    // hours is never "up to date").
    function ago(hours) { return new Date(Date.now() - hours * 3600000).toISOString().replace(/\.\d+Z$/, "Z"); }
    function report(check, checked) {
        return { checked: checked || ago(1), updates: [], counts: {}, restart: { needed: false }, history: [], check: check };
    }
    readonly property var good: ({ id: "fedora", ok: true, last_ok: "2026-12-29T19:30:00Z" })
    function failed(repo, clock) {
        return report({ at: "2026-12-29T19:30:00Z", state: "failed", notice: true, offline_limit_hours: 168,
                        clock: { now: "2026-12-29T19:30:00Z", synced: !clock, suspect: clock || "" }, repos: [repo, root.good] });
    }

    readonly property var script: [
        [0, () => {
            check(Object.keys(root.pt).length > 1000, "the pt_BR catalog is loaded");
            // The notification singleton exists before the daemon's events.
            check(Notifs.list !== undefined, "the notification list is there");
            Bus.uiCatalog = ({});
            page.upd = failed({ id: "basalt", basalt: true, ok: false, cause: "signature_expired", expired_at: "2026-12-19T19:25:05Z", last_ok: "2026-12-28T10:00:00Z" });
        }],
        [200, () => {
            check(!has("Basalt OS is up to date"), "expired signature: never \"up to date\"");
            check(has("Updates could not be fully checked") && has("Some software sources could not be checked"), "the state is said");
            check(has("Basalt OS") && has("The signature of its package list expired on"), "the repository and the cause");
            check(has("Last successful check:"), "when it last worked");
            check(has("Updates from the other sources still arrive."), "the other sources still work");
            check(has("look for news at basalt-os.org") && e2e("updates-open-datetime") === null && e2e("updates-check-again") !== null,
                  "what to do: try again, news; no clock button");
            page.upd = failed({ id: "basalt", basalt: true, ok: false, cause: "signature_not_yet_valid", clock: "behind", signed_at: "2027-01-18T19:25:06Z" }, "behind");
        }],
        [200, () => {
            check(has("The clock is probably behind") && e2e("updates-open-datetime") !== null, "clock behind: the Date and time button");
            check(has("No successful check on this computer yet."), "never worked here");
            page.upd = failed({ id: "basalt", basalt: true, ok: false, cause: "signature_mismatch", last_ok: "2026-12-28T10:00:00Z" });
        }],
        [200, () => {
            check(has("does not match the signing key") && has("damaged download") && e2e("updates-open-datetime") === null, "a list that does not match its key");
            page.upd = report({ at: "2026-12-29T19:30:00Z", state: "offline", notice: false, offline_limit_hours: 168, clock: { synced: true },
                                repos: [{ id: "basalt", basalt: true, ok: false, cause: "unreachable", last_ok: "2026-12-28T10:00:00Z" }] });
        }],
        [200, () => {
            check(has("Not fully checked") && has("That is normal for a while"), "a short outage: said quietly");
            check(!has("Some software sources could not be checked") && !has("Basalt OS is up to date"), "no alarm, and not \"up to date\"");
            page.upd = report({ at: "2026-12-29T20:00:00Z", state: "ok", notice: false, clock: { synced: true }, repos: [{ id: "basalt", ok: true }, root.good] });
        }],
        [200, () => {
            check(has("Basalt OS is up to date") && !has("Some software sources could not be checked"), "a check that worked: up to date again");
            page.upd = report({ at: ago(72), state: "ok", notice: false, clock: { synced: true }, repos: [{ id: "basalt", ok: true }] }, ago(72));
        }],
        [200, () => {
            check(!has("Basalt OS is up to date") && has("Not checked for 3 days") && has("Check now to be sure"), "a check three days old: not \"up to date\"");
            page.upd = report({ at: ago(0.01), state: "running", clock: { synced: true }, repos: [] });
        }],
        [200, () => {
            check(has("Checking for updates now") && !has("Basalt OS is up to date"), "a running check");
            page.upd = report({ at: ago(1), state: "incomplete", clock: { synced: true }, repos: [] });
        }],
        [200, () => {
            check(has("The last check did not finish") && has("nothing counts as checked") && !has("Basalt OS is up to date"), "a check that did not finish");
            page.upd = report({ at: ago(1), state: "failed", notice: true, clock: { synced: true }, transport_limit_hours: 48,
                                repos: [{ id: "basalt", basalt: true, ok: false, cause: "transport", lasting: true, failing_since: ago(60) },
                                        { id: "vendor", ok: false, cause: "signature_mismatch", lasting: true }, root.good] });
        }],
        [200, () => {
            check(has("network sign-in page") && has("vendor (a source you added)"), "a lasting transport problem, and a source the person added");
            page.upd = report({ at: ago(1), state: "failed", notice: false, clock: { synced: true },
                                repos: [{ id: "*", ok: false, cause: "config", detail: "Error in configuration file \"/etc/yum.repos.d/broken.repo\"" }] });
        }],
        [200, () => {
            check(has("could not be read") && has("broken.repo") && has("Correct or remove the repository file") && !has("look for news"), "a repository file that cannot be read: what to do");
            page.upd = report({ at: ago(0.5), state: "ok", notice: false, clock: { synced: true }, repos: [{ id: "basalt", ok: true }, root.good] }, ago(0.5));
        }],
        [200, () => {
            check(has("Basalt OS is up to date"), "up to date again");
            Bus.uiCatalog = root.pt;
            page.upd = failed({ id: "basalt", basalt: true, ok: false, cause: "clock", clock: "ahead", last_ok: "2026-12-28T10:00:00Z" }, "ahead");
        }],
        [200, () => {
            check(has("Algumas fontes de software não puderam ser verificadas") && has("O relógio provavelmente está adiantado") && has("Abrir Data e hora"),
                  "the same in Portuguese");
            check(!has("Some software sources could not be checked") && !has("The clock is probably ahead"), "no English left");
            Bus.uiCatalog = ({});
            Bus.notify({ summary: "Updates could not be checked", body: "basalt", page: "updates", tag: "update-check", app: "Updates and channels" });
            Bus.notify({ summary: "Other", body: "", app: "x" });
        }],
        [100, () => {
            check(Notifs.list.filter(e => e.tag === "update-check").length === 1, "the tagged notification is shown");
            Bus.notify({ summary: "Updates could not be checked", body: "basalt again", page: "updates", tag: "update-check", app: "Updates and channels" });
        }],
        [100, () => {
            check(Notifs.list.filter(e => e.tag === "update-check").length === 1, "a new one with the same tag replaces it");
            Bus.event("notify-clear", { tag: "update-check" });
        }],
        [100, () => {
            check(Notifs.list.filter(e => e.tag === "update-check").length === 0 && Notifs.list.some(e => e.summary === "Other"),
                  "notify-clear withdraws it, and only it");
        }],
    ]
    property int step: 0
    Timer {
        interval: 50
        running: true
        onTriggered: {
            if (root.step >= root.script.length) {
                console.warn(root.fails === 0 ? "DONE ok" : "DONE failed");
                Qt.quit();
                return;
            }
            const s = root.script[root.step];
            root.step++;
            interval = Math.max(1, s[0]);
            s[1]();
            start();
        }
    }
}
