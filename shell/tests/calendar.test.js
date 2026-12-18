// Tests of shell/calendar.js: the panel's calendar (month grid in the
// locale's week, keys) and the date and time page's helpers (zone names,
// offsets, search, the time field). Run with Node's test runner:
// `make test-js` or `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const shell = path.join(__dirname, "..");
const C = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(shell, "calendar.js"), "utf8"), C);

const SUN = 0, MON = 1, SAT = 6;

test("a day number goes and comes back", () => {
  const n = C.dayNum(2026, 11, 18);
  assert.equal(n, 20805);
  const p = C.fromNum(n);
  assert.deepEqual([p.y, p.m, p.d, p.wd], [2026, 11, 18, 5]); // a Friday
  assert.equal(C.isoDate(n), "2026-12-18");
  assert.equal(C.isoDate(C.dayNum(2024, 1, 29)), "2024-02-29");
  // The local wall clock's day, whatever the hour.
  assert.equal(C.today(new Date(2026, 11, 18, 0, 0, 1)), n);
  assert.equal(C.today(new Date(2026, 11, 18, 23, 59, 59)), n);
  assert.equal(C.today(C.toLocal(n)), n);
});

test("the month grid starts on the locale's first day of the week", () => {
  // December 2026 starts on a Tuesday.
  const sun = C.monthGrid(2026, 11, SUN);
  assert.equal(sun.length, 42);
  assert.equal(C.isoDate(sun[0].n), "2026-11-29"); // Sunday before
  assert.equal(sun[2].d, 1);
  assert.equal(sun[2].inMonth, true);
  assert.equal(sun[1].inMonth, false);
  const mon = C.monthGrid(2026, 11, MON);
  assert.equal(C.isoDate(mon[0].n), "2026-11-30"); // Monday before
  assert.equal(mon[1].d, 1);
  const sat = C.monthGrid(2026, 11, SAT);
  assert.equal(C.isoDate(sat[0].n), "2026-11-28");
  // Each grid: the whole month, in order, starting on the right weekday.
  for (const [y, m] of [[2026, 1], [2027, 1], [2028, 1], [2026, 10], [2030, 5]]) {
    for (const f of [SUN, MON, SAT]) {
      const g = C.monthGrid(y, m, f);
      assert.equal(g[0].wd, f);
      for (let i = 1; i < 42; i++) assert.equal(g[i].n, g[i - 1].n + 1);
      assert.equal(g.filter(c => c.inMonth).length, C.daysIn(y, m));
    }
  }
  // A month that starts on the first day of the week starts the grid.
  const feb = C.monthGrid(2026, 1, SUN); // February 1, 2026 is a Sunday
  assert.equal(feb[0].d, 1);
  assert.equal(feb[0].inMonth, true);
});

test("the weekday header follows the first day", () => {
  assert.deepEqual(Array.from(C.weekdays(SUN)), [0, 1, 2, 3, 4, 5, 6]);
  assert.deepEqual(Array.from(C.weekdays(MON)), [1, 2, 3, 4, 5, 6, 0]);
  assert.deepEqual(Array.from(C.weekdays(SAT)), [6, 0, 1, 2, 3, 4, 5]);
  assert.deepEqual(Array.from(C.weekdays(7)), [0, 1, 2, 3, 4, 5, 6]);
});

test("months keep the day, or the month's last one", () => {
  const jan31 = C.dayNum(2026, 0, 31);
  assert.equal(C.isoDate(C.addMonths(jan31, 1)), "2026-02-28");
  assert.equal(C.isoDate(C.addMonths(C.dayNum(2028, 0, 31), 1)), "2028-02-29");
  assert.equal(C.isoDate(C.addMonths(C.dayNum(2026, 11, 18), 1)), "2027-01-18");
  assert.equal(C.isoDate(C.addMonths(C.dayNum(2026, 0, 18), -1)), "2025-12-18");
  assert.equal(C.isoDate(C.addMonths(C.dayNum(2028, 1, 29), 12)), "2029-02-28");
  assert.equal(C.isoDate(C.addMonths(C.dayNum(2026, 4, 31), -3)), "2026-02-28");
});

test("keys move the selection by day, week, month and year", () => {
  const n = C.dayNum(2026, 11, 18); // a Friday
  const k = (key, f, rtl, shift) => C.isoDate(C.keyMove(n, key, f, rtl, shift));
  assert.equal(k("Left", MON), "2026-12-17");
  assert.equal(k("Right", MON), "2026-12-19");
  assert.equal(k("Left", MON, true), "2026-12-19");
  assert.equal(k("Up", MON), "2026-12-11");
  assert.equal(k("Down", MON), "2026-12-25");
  assert.equal(k("Home", MON), "2026-12-14");
  assert.equal(k("End", MON), "2026-12-20");
  assert.equal(k("Home", SUN), "2026-12-13");
  assert.equal(k("End", SUN), "2026-12-19");
  assert.equal(k("PageUp", MON), "2026-11-18");
  assert.equal(k("PageDown", MON), "2027-01-18");
  assert.equal(k("PageDown", MON, false, true), "2027-12-18");
  assert.equal(k("PageUp", MON, false, true), "2025-12-18");
  assert.equal(C.keyMove(n, "Escape", MON, false, false), null);
  // Across the year.
  assert.equal(C.isoDate(C.keyMove(C.dayNum(2026, 11, 31), "Right", MON)), "2027-01-01");
});

test("zones and offsets for people", () => {
  assert.equal(C.offsetText(-180), "UTC-03:00");
  assert.equal(C.offsetText(330), "UTC+05:30");
  assert.equal(C.offsetText(0), "UTC+00:00");
  assert.equal(C.offsetText(-570), "UTC-09:30");
  assert.equal(C.zoneCity("America/Argentina/Buenos_Aires"), "Buenos Aires");
  assert.equal(C.zoneRegion("America/Argentina/Buenos_Aires"), "America / Argentina");
  assert.equal(C.zoneCity("UTC"), "UTC");
  assert.equal(C.zoneRegion("UTC"), "");
});

test("the zone search", () => {
  const zones = [
    { id: "America/New_York", offset: -300 },
    { id: "America/Sao_Paulo", offset: -180 },
    { id: "Asia/Kolkata", offset: 330 },
    { id: "Europe/Lisbon", offset: 0 },
    { id: "UTC", offset: 0 },
  ];
  const ids = (q, cur) => Array.from(C.matchZones(zones, q, cur)).map(z => z.id);
  assert.deepEqual(ids(""), zones.map(z => z.id));
  // The current zone first.
  assert.deepEqual(ids("", "Europe/Lisbon")[0], "Europe/Lisbon");
  assert.deepEqual(ids("são paulo"), ["America/Sao_Paulo"]);
  assert.deepEqual(ids("SAO_PAULO"), ["America/Sao_Paulo"]);
  assert.deepEqual(ids("new york"), ["America/New_York"]);
  assert.deepEqual(ids("america sao"), ["America/Sao_Paulo"]);
  assert.deepEqual(ids("utc-3"), ["America/Sao_Paulo"]);
  assert.deepEqual(ids("-03:00"), ["America/Sao_Paulo"]);
  assert.deepEqual(ids("+5:30"), ["Asia/Kolkata"]);
  assert.deepEqual(ids("nowhere"), []);
  assert.equal(C.matchZones(zones, "", "", 2).length, 2);
  assert.equal(C.matchZones(null, "x").length, 0);
});

test("the time field", () => {
  assert.equal(C.parseTime("14:30"), "14:30");
  assert.equal(C.parseTime(" 9:05 "), "09:05");
  assert.equal(C.parseTime("0930"), "09:30");
  assert.equal(C.parseTime("24:00"), "");
  assert.equal(C.parseTime("12:60"), "");
  assert.equal(C.parseTime("noon"), "");
  assert.equal(C.parseTime(""), "");
  assert.equal(C.timeText(new Date(2026, 0, 1, 7, 4)), "07:04");
});
