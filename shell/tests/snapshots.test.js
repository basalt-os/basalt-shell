// Tests of shell/snapshots.js: which part of Settings, Snapshots shows,
// what may be selected and rolled back to, what a selection deletes, and
// the description check. Run with `make test-js` or `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const S = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "..", "snapshots.js"), "utf8"), S);
const plain = v => JSON.parse(JSON.stringify(v));

const page = () => ({
  version: 1, available: true, busy: false, rollback_pending: false,
  space: { state: "measured", total_bytes: 600 },
  cleanup: { snapshots: [2, 3], entries: 1, frees_bytes: 100 },
  entries: [
    { number: 9, numbers: [9], kind: "manual", running: true, exclusive_bytes: 10, keep: "running" },
    { number: 7, post: 8, numbers: [7, 8], kind: "packages", "default": false, exclusive_bytes: 300, keep: "newest",
      summary: { installed: 2, updated: 5, removed: 1, names: ["foo", "bar"] } },
    { number: 5, numbers: [5], kind: "manual", keep: "manual", exclusive_bytes: 200 },
    { number: 2, post: 3, numbers: [2, 3], kind: "packages", keep: "", exclusive_bytes: 100 },
    { number: 1, numbers: [1], kind: "initial", keep: "initial", exclusive_bytes: -1 },
  ],
});

test("the page's views", () => {
  assert.equal(S.view(null), "loading");
  assert.equal(S.view({ coming_soon: true }), "coming-soon");
  assert.equal(S.view({ available: false, reason: "no_btrfs" }), "unavailable");
  assert.equal(S.reason({ available: false, reason: "no_snapper" }), "no_snapper");
  assert.equal(S.reason({ available: false }), "unreadable");
  assert.equal(S.view(page()), "list");
  assert.equal(S.labView(page(), true, ""), "list entries=5 space=measured pending=no busy=no cleanup=2 refreshing=yes mode=- readonly=no unsupported=no free=no measured=no notices=0");
  assert.equal(S.labView({ available: false, reason: "no_btrfs" }, false, ""), "unavailable no_btrfs");
});

test("never the running, the next start's or a running transaction's snapshot", () => {
  const p = page();
  assert.equal(S.selectable(p, p.entries[0]), false, "running");
  assert.equal(S.selectable(p, p.entries[1]), true);
  assert.equal(S.selectable(p, Object.assign({}, p.entries[1], { "default": true })), false, "next start");
  assert.equal(S.selectable(p, Object.assign({}, p.entries[1], { booted: true })), false, "boot menu");
  assert.equal(S.selectable(p, Object.assign({}, p.entries[1], { keep: "running-transaction" })), false);
  p.busy = true;
  assert.equal(S.selectable(p, p.entries[1]), false, "nothing while a transaction runs");
  assert.equal(S.rollbackable(p, p.entries[1]), false);
});

test("rolling back: not to the next start's snapshot nor an unfinished transaction", () => {
  const p = page();
  assert.equal(S.rollbackable(p, p.entries[3]), true);
  assert.equal(S.rollbackable(p, Object.assign({}, p.entries[3], { "default": true })), false);
  assert.equal(S.rollbackable(p, Object.assign({}, p.entries[3], { unfinished: true })), false);
});

test("a selection deletes both snapshots of a pair, and never the running one", () => {
  const p = page();
  assert.deepEqual(plain(S.selectionNumbers(p, { 9: true, 7: true, 2: true })), [2, 3, 7, 8]);
  assert.equal(S.selectionBytes(p, { 7: true, 2: true }), 400);
  assert.equal(S.selectionBytes(p, { 1: true }), -1, "a size not measured");
  assert.deepEqual(plain(S.selectionNumbers(p, {})), []);
});

test("the cleanup's entries are the assistant's plan", () => {
  assert.deepEqual(plain(S.cleanupEntries(page()).map(e => e.number)), [2]);
  assert.deepEqual(plain(S.cleanupEntries({ entries: [] })), []);
});

test("the description rule", () => {
  for (const ok of ["before trying things", "Antes da configuração", "v2.1 (test): ok!", "x"]) assert.equal(S.descriptionError(ok), "", ok);
  assert.equal(S.descriptionError(""), "empty");
  assert.equal(S.descriptionError(" x"), "spaces");
  assert.equal(S.descriptionError("x".repeat(81)), "long");
  assert.equal(S.descriptionError("-rf"), "dash");
  for (const bad of ["a;b`", "$(id)", "tab\there", "a\nb", "quote\"", "back\\slash", "a\u0085b"]) assert.equal(S.descriptionError(bad), "char", bad);
});

test("the summary of a package transaction", () => {
  assert.deepEqual(plain(S.summaryParts(page().entries[1])), { installed: 2, updated: 5, removed: 1, names: ["foo", "bar"] });
  assert.equal(S.summaryParts({ summary: { error: "rpm" } }), null);
  assert.equal(S.summaryParts({}), null);
});

test("the undo's and the driver's snapshots, and an unfinished change, are deleted alone", () => {
  const p = page();
  p.entries[3].role = "undo";
  assert.equal(S.selectableWith(p, {}, p.entries[3]), true, "alone, it may be picked");
  assert.equal(S.selectableWith(p, { 7: true }, p.entries[3]), false, "not with another");
  assert.equal(S.selectableWith(p, { 2: true }, p.entries[1]), false, "nothing joins it");
  const q = page();
  q.entries[1].unfinished = true;
  assert.equal(S.selectableWith(q, { 2: true }, q.entries[1]), false);
  assert.equal(S.selectableWith(page(), { 2: true }, page().entries[1]), true, "ordinary entries mix");
});

test("a read-only start, an unsupported layout, a package change running: no rollback offered", () => {
  for (const extra of [{ read_only: true, booted_number: 7 }, { unsupported: "/boot is part of the root" }, { busy: true }]) {
    const p = Object.assign(page(), extra);
    assert.equal(S.rollbackable(p, p.entries[3]), false, JSON.stringify(extra));
    assert.equal(S.changesOffered(p), false);
  }
  const ro = Object.assign(page(), { read_only: true, booted_number: 7 });
  assert.equal(S.selectable(ro, ro.entries[3]), false, "nothing deleted on a read-only start");
  assert.match(S.labView(ro, false, ""), /readonly=7/);
});

test("without quotas: free space, the last measure and the system's notices are shown", () => {
  const p = page();
  p.space = { state: "quota_off", total_bytes: 0, free_bytes: 3e9, size_bytes: 48e9, measured: { time: "2026-12-04T12:00:00Z", bytes: { 1: 7e9 } } };
  p.notices = [{ time: "2026-12-04T12:00:00Z", text: "kernel 6.19.10 is the default now" }];
  assert.match(S.labView(p, false, ""), /free=yes measured=yes notices=1/);
});
