import QtQuick
import Quickshell
import Quickshell.Io

// Settings, Screen lock (ScreenLockSettings.qml), offscreen: the page with
// the daemon's state as it sends it (the default times; a computer policy
// with a maximum; never; a nested session), drawn with the desktop in
// English and then in Brazilian Portuguese (the real catalog,
// locale/pt_BR.json). Fails on any shown text of the other language where
// the catalog has a translation. Run by scripts/qml-test.sh.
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
    function e2e(name) { return all(page).find(x => x.objectName === "e2e:" + name && shown(x)) || null; }

    FileView { id: ptFile; path: (Quickshell.env("BASALT_TEST_LOCALE_DIR") || "/nonexistent") + "/pt_BR.json"; blockLoading: true; printErrors: false }
    readonly property var pt: { try { return JSON.parse(ptFile.text() || "{}"); } catch (e) { return {}; } }

    function pattern(msg) {
        const parts = msg.split(/%(?:\d+|[sdvqf])/);
        const fixed = parts.join("").replace(/[^A-Za-zÀ-ÿ]/g, "").length;
        if (parts.length === 1) return msg.split(/\s+/).length >= 3 ? { contains: msg } : (msg.split(/\s+/).length >= 2 ? { equals: msg } : null);
        if (fixed < 12) return null;
        const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        return { re: new RegExp("^" + parts.map(esc).join("[\\s\\S]*") + "$") };
    }
    function wrongLanguage(ptDesktop) {
        const bad = [];
        const shownTexts = texts();
        for (const id in root.pt) {
            const tr = root.pt[id];
            if (!tr || !tr[0] || tr[0] === id) continue;
            const p = pattern(ptDesktop ? id : tr[0]);
            if (!p) continue;
            for (const s of shownTexts) {
                if ((p.contains && s.indexOf(p.contains) >= 0) || (p.equals && s === p.equals) || (p.re && p.re.test(s))) bad.push(s + "  <-  " + id);
            }
        }
        return bad;
    }
    function has(s) { return texts().some(x => x.indexOf(s) >= 0); }

    Item {
        width: 900; height: 3000
        ScreenLockSettings { id: page; width: 900; visible: true }
    }

    function choices(max, never, current) {
        const out = [];
        const set = [1, 2, 3, 5, 10, 15, 30];
        if (max > 0 && set.indexOf(max) < 0) set.push(max);
        set.sort((a, b) => a - b);
        for (const m of set) out.push({ minutes: m, allowed: max === 0 || m <= max });
        out.push({ minutes: 0, allowed: never });
        return out;
    }
    function state(lock, off, max, session) {
        const policy = max > 0 ? { present: true, max_lock_minutes: max, never_allowed: false } : { present: false, max_lock_minutes: 0, never_allowed: true };
        page.st = { session: session, settings: { lock_minutes: lock, screen_off_minutes: off }, policy: policy,
                    lock_choices: choices(max, max === 0, lock), screen_off_choices: choices(0, true, off),
                    lock_before_sleep: true, running: session, pid: session ? 4242 : 0, matches: session,
                    effective: session ? { lock_seconds: lock * 60, screen_off_seconds: off * 60, lock_before_sleep: true, lock_on_request: true, waits_for_lock: true } : null };
    }

    readonly property var script: [
        [0, () => {
            check(Object.keys(root.pt).length > 1000, "the pt_BR catalog is loaded");
            Bus.uiCatalog = ({});
            Ui.settings = true;
            state(15, 0, 0, true);
        }],
        [200, () => {
            const bad = wrongLanguage(false);
            check(bad.length === 0, "English desktop: no Portuguese on the page" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            const l15 = e2e("screenlock-lock-15"), never = e2e("screenlock-lock-never"), offNever = e2e("screenlock-off-never");
            check(l15 !== null && l15.active && l15.enabled, "15 minutes chosen");
            check(never !== null && never.enabled && !never.active, "Never offered without a policy");
            check(offNever !== null && offNever.active, "the screen is not turned off by default");
            check(has("In effect now: the session locks after 15 minutes, does not turn the screen off, and locks before sleep."), "what runs now");
            check(has("Lock the screen before the computer sleeps") && has("Always on") && has("This cannot be turned off."), "the lock before sleep, read only");
            check(has("No computer policy applies."), "no policy");
            state(5, 10, 10, true);
        }],
        [200, () => {
            const l30 = e2e("screenlock-lock-30"), l10 = e2e("screenlock-lock-10"), never = e2e("screenlock-lock-never");
            check(l30 !== null && !l30.enabled && l30.accessibleName.indexOf("limited by this computer's policy") > 0, "over the policy: not allowed, and why");
            check(l10 !== null && l10.enabled, "the maximum is allowed");
            check(never !== null && !never.enabled, "Never not allowed under a maximum");
            check(has("Longer times and Never are limited by this computer's policy (at most 10 minutes)."), "the policy's limit shown");
            check(has("This computer's policy applies (/etc/basalt/screen-lock.conf)."), "the policy file named");
            check(has("locks after 5 minutes, turns the screen off after 10 minutes"), "lock 5, screen off 10");
            state(0, 1, 0, true);
        }],
        [200, () => {
            check(has("does not lock on idle") && has("turns the screen off after 1 minute") && has("locks before sleep"), "never: still locks before sleep");
            check(e2e("screenlock-lock-never").active, "Never chosen");
            state(15, 0, 0, false);
        }],
        [200, () => {
            check(has("This session has no idle lock"), "a nested session says so");
            state(0, 0, 0, true);
            const st = Object.assign({}, page.st);
            st.others = [{ pid: 777, effective: { lock_seconds: 900, screen_off_seconds: 0, lock_before_sleep: true, lock_on_request: true } }];
            st.effective = { lock_seconds: 900, screen_off_seconds: 0, lock_before_sleep: true, lock_on_request: true, waits_for_lock: true };
            st.matches = false;
            st.problems = ["Another idle process runs outside Basalt's idle lock (swayidle, process 777), for example one started before an update. The screen locks at the earliest time of the two. Log out and in to end it."];
            page.st = st;
        }],
        [200, () => {
            const p = e2e("screenlock-problem-0");
            check(p !== null && p.text.indexOf("process 777") > 0, "a process outside the unit: the problem line");
            check(has("In effect now: the session locks after 15 minutes"), "what the session does, the other process included");
            check(!has("The idle lock does not use the saved times yet."), "no second warning for the same cause");
            page.st = null;
            page.loadError = "Basalt shell was updated. Restart the shell to finish.";
        }],
        [200, () => {
            const e = e2e("screenlock-load-error");
            check(e !== null && e.text.indexOf("Restart the shell") >= 0 && e2e("screenlock-lock-15") === null, "an older daemon: the restart message, no choices");
            check(!has("Lock the screen after") && !has("In effect"), "an older daemon: no empty sections");
            page.loadError = "";
            Bus.uiCatalog = root.pt;
            state(5, 10, 10, true);
        }],
        [200, () => {
            const bad = wrongLanguage(true);
            check(bad.length === 0, "Portuguese desktop: no English with a translation on the page" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            check(has("Bloqueio de tela") && has("Bloquear a tela após") && has("Sempre ligado") && has("5 minutos"), "the page in Portuguese");
            check(e2e("screenlock-lock-30").accessibleName.indexOf("limitado pela política deste computador") > 0, "the policy's limit in Portuguese");
            state(0, 0, 0, false);
        }],
        [200, () => {
            const bad = wrongLanguage(true);
            check(bad.length === 0, "Portuguese desktop, never and a nested session: no English with a translation" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            Bus.uiCatalog = ({});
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
