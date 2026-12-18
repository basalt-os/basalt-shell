// Pure functions of the panel's calendar (CalendarPopover.qml) and of
// Settings, Date and time (DateTimeSettings.qml). No QML or Quickshell
// types here, so the same file runs in the shell (imported as a
// JavaScript resource) and in the unit tests (shell/tests, Node).
//
// A day is a whole number: days since 1970-01-01, counted in UTC, so
// moving a day or a week never trips over a daylight saving change (a
// local midnight that does not exist, a day of 23 or 25 hours).

// dayNum: the day of year y, month m (0 to 11) and day d (1 to 31).
// Out of range months and days roll over, as Date does.
function dayNum(y, m, d) {
    return Math.floor(Date.UTC(y, m, d) / 86400000);
}

// fromNum: { y, m (0 to 11), d, wd (0 Sunday to 6 Saturday) } of a day.
function fromNum(n) {
    const t = new Date(n * 86400000);
    return { y: t.getUTCFullYear(), m: t.getUTCMonth(), d: t.getUTCDate(), wd: t.getUTCDay() };
}

// today: the day of a local Date (the wall clock of the session's zone).
function today(date) {
    return dayNum(date.getFullYear(), date.getMonth(), date.getDate());
}

// toLocal: a local Date at noon of the day, for the locale's formatting
// (noon: never a time a daylight saving change skips).
function toLocal(n) {
    const p = fromNum(n);
    return new Date(p.y, p.m, p.d, 12, 0, 0);
}

function daysIn(y, m) {
    return fromNum(dayNum(y, m + 1, 1) - 1).d;
}

// weekdays: the seven days of a week in the locale's order, as Date's
// day numbers (0 Sunday to 6 Saturday), from firstDay (the same numbers:
// Qt's Locale.firstDayOfWeek in QML).
function weekdays(firstDay) {
    const f = ((Number(firstDay) % 7) + 7) % 7;
    const out = [];
    for (let i = 0; i < 7; i++) out.push((f + i) % 7);
    return out;
}

// monthGrid: the 42 days (six weeks) shown for month m of year y, each
// { n, y, m, d, wd, inMonth }. The first row starts on the locale's first
// day of the week; six rows always, so the card keeps its height.
function monthGrid(y, m, firstDay) {
    const first = dayNum(y, m, 1);
    const f = ((Number(firstDay) % 7) + 7) % 7;
    const lead = (fromNum(first).wd - f + 7) % 7;
    const start = first - lead;
    const out = [];
    for (let i = 0; i < 42; i++) {
        const p = fromNum(start + i);
        out.push({ n: start + i, y: p.y, m: p.m, d: p.d, wd: p.wd, inMonth: p.y === y && p.m === m });
    }
    return out;
}

// addMonths: the same day k months later (or earlier), on the last day
// of the month when that month is shorter (January 31 + 1: February 28).
function addMonths(n, k) {
    const p = fromNum(n);
    const total = p.y * 12 + p.m + k;
    const y = Math.floor(total / 12), m = total - y * 12;
    return dayNum(y, m, Math.min(p.d, daysIn(y, m)));
}

// weekStart and weekEnd: the first and last day of n's week.
function weekStart(n, firstDay) {
    const f = ((Number(firstDay) % 7) + 7) % 7;
    return n - (fromNum(n).wd - f + 7) % 7;
}
function weekEnd(n, firstDay) {
    return weekStart(n, firstDay) + 6;
}

// keyMove: the day a key moves the selection to, or null when the key is
// not one of the calendar's. Left and Right swap in right to left layouts.
// keys: "Left", "Right", "Up", "Down", "Home", "End", "PageUp",
// "PageDown"; shift: Page Up and Page Down move a year.
function keyMove(n, key, firstDay, rtl, shift) {
    switch (key) {
    case "Left": return n + (rtl ? 1 : -1);
    case "Right": return n + (rtl ? -1 : 1);
    case "Up": return n - 7;
    case "Down": return n + 7;
    case "Home": return weekStart(n, firstDay);
    case "End": return weekEnd(n, firstDay);
    case "PageUp": return addMonths(n, shift ? -12 : -1);
    case "PageDown": return addMonths(n, shift ? 12 : 1);
    }
    return null;
}

function pad2(v) {
    return (v < 10 ? "0" : "") + v;
}

// isoDate: "2026-12-18".
function isoDate(n) {
    const p = fromNum(n);
    return String(p.y) + "-" + pad2(p.m + 1) + "-" + pad2(p.d);
}

// offsetText: an offset from UTC in minutes as "UTC-03:00", "UTC+05:30",
// "UTC+00:00" (ASCII signs: the same in every language and font).
function offsetText(min) {
    const v = Math.round(Number(min) || 0);
    const a = Math.abs(v);
    return "UTC" + (v < 0 ? "-" : "+") + pad2(Math.floor(a / 60)) + ":" + pad2(a % 60);
}

// zoneCity and zoneRegion: a time zone name for people.
// "America/Argentina/Buenos_Aires": "Buenos Aires", "America / Argentina".
function zoneCity(id) {
    const parts = String(id || "").split("/");
    return parts[parts.length - 1].replace(/_/g, " ");
}
function zoneRegion(id) {
    const parts = String(id || "").split("/");
    return parts.slice(0, -1).join(" / ").replace(/_/g, " ");
}

// fold: lower case without accents, for searching.
function fold(s) {
    let t = String(s || "").toLowerCase();
    try { t = t.normalize("NFD").replace(/[̀-ͯ]/g, ""); } catch (e) {}
    return t;
}

// matchZones: the zones (each { id, offset }) with every word of the
// query in the name (its parts, with spaces or underscores) or in its
// offset ("utc-3", "-03:00", "+5:30"), at most limit of them; the
// current zone first when it matches.
function matchZones(zones, query, current, limit) {
    const words = fold(query).split(/\s+/).filter(w => w !== "");
    const out = [];
    const max = limit || 400;
    const list = Array.isArray(zones) ? zones : [];
    const hay = z => {
        const off = offsetText(z.offset);
        const short = off.replace(/([+-])0(\d)/, "$1$2").replace(/:00$/, "");
        return fold(z.id + " " + z.id.replace(/[_/]/g, " ") + " " + off + " " + short + " " + off.slice(3) + " " + short.slice(3));
    };
    const ordered = list.filter(z => z && z.id === current).concat(list.filter(z => z && z.id !== current));
    for (let i = 0; i < ordered.length && out.length < max; i++) {
        const h = hay(ordered[i]);
        if (words.every(w => h.indexOf(w) >= 0)) out.push(ordered[i]);
    }
    return out;
}

// timeText: "HH:MM" of a Date (24 hours: the field the person types in).
function timeText(date) {
    return pad2(date.getHours()) + ":" + pad2(date.getMinutes());
}

// parseTime: "14:30", "9:05", "1430" as "HH:MM", or "" when it is not a
// time of day.
function parseTime(s) {
    const t = String(s || "").trim();
    let m = /^(\d{1,2}):(\d{2})$/.exec(t) || /^(\d{2})(\d{2})$/.exec(t);
    if (!m) return "";
    const h = Number(m[1]), mi = Number(m[2]);
    if (h > 23 || mi > 59) return "";
    return pad2(h) + ":" + pad2(mi);
}
