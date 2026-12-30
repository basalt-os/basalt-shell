import QtQuick
import Quickshell
import Quickshell.Io

// Settings, Date and time (DateTimeSettings.qml), offscreen: the page with
// the daemon's state as it sends it (automatic time on, then off; the
// hardware clock in local time, then in UTC), the time zone picker and its
// search, drawn with the desktop in English and then in Brazilian
// Portuguese (the real catalog, locale/pt_BR.json). Fails on any shown
// text of the other language where the catalog has a translation. Run by
// scripts/qml-test.sh.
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
        DateTimeSettings { id: page; width: 900; visible: true }
    }

    readonly property var zones: [
        { id: "America/New_York", offset: -300 }, { id: "America/Sao_Paulo", offset: -180 },
        { id: "Asia/Kolkata", offset: 330 }, { id: "Europe/Lisbon", offset: 0 }, { id: "UTC", offset: 0 }]
    // The clock just before the page filled its fields by hand.
    property var before: null
    function state(ntp, localRtc) {
        page.st = { available: true, timezone: "America/Sao_Paulo", offset: -180, local_rtc: localRtc, can_ntp: true, ntp: ntp,
                    synchronized: ntp, time_usec: 0 };
    }

    readonly property var script: [
        [0, () => {
            check(Object.keys(root.pt).length > 1000, "the pt_BR catalog is loaded");
            Bus.uiCatalog = ({});
            Ui.settings = true;
            state(true, true);
        }],
        [200, () => {
            const bad = wrongLanguage(false);
            check(bad.length === 0, "English desktop: no Portuguese on the page" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            check(has("America/Sao Paulo (UTC-03:00)"), "the time zone with its offset");
            check(has("On: synchronized with a time server over the network."), "automatic time on and synchronized");
            check(has("Turn automatic time off to set the date and time by hand.") && e2e("datetime-set") === null,
                  "automatic time on: no fields by hand, and why");
            check(has("keeps local time") && has("Local time is normal on computers that also start Windows."),
                  "the hardware clock's mode, read only, with the note on Windows");
            const t = e2e("datetime-ntp");
            check(t !== null && t.checked === true, "the automatic time switch is on");
            root.before = new Date();
            state(false, false);
        }],
        [200, () => {
            check(e2e("datetime-set") !== null && e2e("datetime-time") !== null, "automatic time off: the fields by hand");
            const d = e2e("datetime-day"), y = e2e("datetime-year");
            // The page read the clock between the two readings here: at
            // midnight (or New Year) they differ, and either is right.
            const at = [root.before, new Date()];
            check(d !== null && y !== null && at.some(n => d.text === String(n.getDate()) && y.text === String(n.getFullYear())),
                  "the fields start from the clock now");
            check(has("keeps UTC"), "the hardware clock in UTC");
            check(e2e("datetime-ntp").checked === false, "the automatic time switch is off");
            page.zones = root.zones;
            page.openPicker();
        }],
        [200, () => {
            check(e2e("datetime-zone-search") !== null && e2e("datetime-zone-pick-4") !== null, "the picker lists the zones");
            check(e2e("datetime-zone-pick-0").accessibleName.indexOf("America/Sao Paulo") === 0, "the current zone first");
            page.query = "lisbon";
        }],
        [200, () => {
            check(e2e("datetime-zone-pick-0") !== null && e2e("datetime-zone-pick-1") === null
                  && e2e("datetime-zone-pick-0").accessibleName.indexOf("Europe/Lisbon") === 0, "the search finds Lisbon");
            page.query = "+5:30";
        }],
        [200, () => {
            check(e2e("datetime-zone-pick-0") !== null && e2e("datetime-zone-pick-0").accessibleName.indexOf("Asia/Kolkata") === 0, "the search by offset");
            page.closePicker(false);
            Bus.uiCatalog = root.pt;
            state(true, true);
        }],
        [200, () => {
            const bad = wrongLanguage(true);
            check(bad.length === 0, "Portuguese desktop: no English with a translation on the page" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            check(has("Data e hora") && has("Acertar a hora automaticamente") && has("guarda a hora local"), "the page in Portuguese");
            state(false, false);
            page.zones = root.zones;
            page.openPicker();
        }],
        [200, () => {
            const bad = wrongLanguage(true);
            check(bad.length === 0, "Portuguese desktop, the picker and the fields: no English with a translation" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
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
