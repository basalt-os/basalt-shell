// Tests of shell/updates.js: which channels can be turned on here, and
// the one line a person reads when a change did not work. Run with
// Node's test runner: `make test-js` or `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const shell = path.join(__dirname, "..");
const U = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(shell, "updates.js"), "utf8"), U);

test("a driver channel is not available until basalt-nonfree-release is published", () => {
  const testing = { id: "basalt-nonfree-testing", defined: false, enabled: false, toggle: true, testing: true, published: true };
  // The owner's VM (shell 0.9.1): the package was not in any repository.
  assert.equal(U.channelAvailable(testing, {}, { state: { release_package: false, nonfree_available: false } }), false);
  // No drivers report (not read yet, or an older assistant): not available.
  assert.equal(U.channelAvailable(testing, {}, null), false);
  assert.equal(U.channelAvailable(testing, {}, { coming_soon: true }), false);
  // Offered by the repositories (dnf's cached metadata), or installed.
  assert.equal(U.channelAvailable(testing, {}, { state: { nonfree_available: true } }), true);
  assert.equal(U.channelAvailable(testing, {}, { state: { release_package: true } }), true);
  // Already defined: available; already on: always (it can be turned off).
  assert.equal(U.channelAvailable(Object.assign({}, testing, { defined: true }), {}, null), true);
  assert.equal(U.channelAvailable(Object.assign({}, testing, { enabled: true }), {}, null), true);
  // Channels defined by basalt-release are always available.
  assert.equal(U.channelAvailable({ id: "basalt-testing", defined: true }, {}, null), true);
  assert.equal(U.channelAvailable({ id: "basalt-tools", defined: false }, {}, null), true);
});

test("a driver channel is not available until its own repository is published", () => {
  // The owner's VM (shell 0.10.0): basalt-nonfree-release 1-3 installed
  // from basalt-testing, so basalt-nonfree-testing is defined, but nothing
  // is published at its URL (repomd.xml answers 404).
  const defined = { id: "basalt-nonfree-testing", defined: true, enabled: false, toggle: true, testing: true };
  const drv = { state: { release_package: true, nonfree_available: true } };
  assert.equal(U.channelAvailable(Object.assign({}, defined, { published: false }), {}, drv), false);
  // A daemon without the check (no published field): not available.
  assert.equal(U.channelAvailable(defined, {}, drv), false);
  // Published: available.
  assert.equal(U.channelAvailable(Object.assign({}, defined, { published: true }), {}, drv), true);
  // Not defined and not published: not available, whatever the drivers report says.
  assert.equal(U.channelAvailable({ id: "basalt-nonfree-testing", defined: false, published: false }, {}, drv), false);
  // On but unpublished: it can still be turned off.
  assert.equal(U.channelAvailable(Object.assign({}, defined, { enabled: true, published: false }), {}, null), true);
});

test("a failed change gets a one line reason, never the raw dnf text", () => {
  const report = [
    "Turn on basalt-nonfree-testing",
    "$ dnf -y install basalt-nonfree-release",
    "Updating and loading repositories:",
    "Repositories loaded.",
    "Failed to resolve the transaction:",
    "No match for argument: basalt-nonfree-release",
    "That command failed (exit code 1), so the remaining ones were not run.",
  ].join("\n");
  assert.equal(U.failureKind(report), "unpublished");
  assert.equal(U.failureKind("Curl error (6): Could not resolve host: obpkg.org"), "network");
  assert.equal(U.failureKind("Failed to download metadata for repo 'basalt'"), "network");
  assert.equal(U.failureKind("GPG check FAILED"), "signature");
  assert.equal(U.failureKind("Error: No space left on device"), "space");
  assert.equal(U.failureKind("Error executing command as another user: Request dismissed"), "refused");
  assert.equal(U.failureKind("something else entirely"), "");
  assert.equal(U.failureKind(null), "");
});

test("an error's first line, cut at a word", () => {
  assert.equal(U.firstLine("\n  first line  \nsecond"), "first line");
  const long = "word ".repeat(60);
  const s = U.firstLine(long, 40);
  assert.ok(s.length <= 40 && !s.endsWith(" ") && s.startsWith("word"), s);
  assert.equal(U.firstLine(""), "");
});

// The check for updates, per repository (assistant 0.14): the page never
// says "up to date" when a repository could not be checked.
const NOW_MS = Date.parse("2026-12-29T20:00:00Z");
const view = (upd) => U.checkView(upd, NOW_MS);
const repo = (id, extra) => Object.assign({ id, ok: false, basalt: id.indexOf("basalt") === 0 }, extra);
const report = (check, updates) => ({ checked: "2026-12-28T10:00:00Z", updates: updates || [], check });

test("up to date only when every repository was checked", () => {
  const ok = view(report({ state: "ok", at: "2026-12-29T19:30:00Z", repos: [{ id: "basalt", ok: true }], clock: { synced: true } }));
  assert.equal(ok.state, "ok");
  assert.equal(ok.upToDate, true);
  assert.equal(ok.failed.length, 0);
  const waiting = view(report({ state: "ok", repos: [] }, [{ name: "x" }]));
  assert.equal(waiting.upToDate, false);
  for (const st of ["failed", "offline", "never", "something new"]) {
    const v = view(report({ state: st, repos: [repo("basalt", { cause: "signature_expired" }), { id: "fedora", ok: true }] }));
    assert.equal(v.upToDate, false, st);
  }
});

test("failed repositories, the clock and the outage limit", () => {
  const v = view(report({ state: "failed", notice: true, at: "2026-12-29T19:30:00Z", offline_limit_hours: 168,
    clock: { synced: false, suspect: "behind" },
    repos: [repo("basalt", { cause: "signature_not_yet_valid", clock: "behind" }), { id: "fedora", ok: true }] }));
  assert.equal(v.state, "failed");
  assert.equal(v.notice, true);
  assert.equal(v.clock, "behind");
  assert.equal(v.offlineDays, 7);
  assert.deepEqual(v.failed.map(r => r.id), ["basalt"]);
  assert.equal(v.lastOk, "2026-12-28T10:00:00Z");
  const off = view(report({ state: "offline", notice: false, repos: [repo("basalt", { cause: "unreachable" })], clock: {} }));
  assert.equal(off.state, "offline");
  assert.equal(off.notice, false);
  assert.equal(off.clock, "");
});

test("an older assistant: its errors still mean not checked", () => {
  assert.equal(view({ checked: "2026-12-28T10:00:00Z", updates: [], errors: ["dnf makecache: ..."] }).upToDate, false);
  assert.equal(view({ checked: "2026-12-28T10:00:00Z", updates: [], errors: ["x"] }).state, "failed");
  assert.equal(view({ checked: "2026-12-28T10:00:00Z", updates: [] }).upToDate, true);
  assert.equal(view({ updates: [] }).state, "never");
  assert.equal(view({ updates: [] }).upToDate, false);
  assert.equal(view(null).upToDate, false);
});

test("each cause has its sentence", () => {
  const k = (cause, clock) => U.causeKind({ cause, clock });
  assert.equal(k("signature_expired"), "expired");
  assert.equal(k("signature_expired", "ahead"), "expired-clock");
  assert.equal(k("signature_not_yet_valid", "behind"), "behind");
  assert.equal(k("clock", "behind"), "behind");
  assert.equal(k("clock", "ahead"), "ahead");
  assert.equal(k("clock"), "certificate");
  assert.equal(k("signature_mismatch"), "mismatch");
  assert.equal(k("unreachable"), "unreachable");
  assert.equal(k("other"), "other");
  assert.equal(k(undefined), "other");
  const now = Date.parse("2027-01-04T12:00:00Z");
  assert.equal(U.daysSince("2026-12-27T10:00:00Z", now), 8);
  assert.equal(U.daysSince("", now), 0);
});

test("a check older than 48 hours is not up to date", () => {
  const ok = { state: "ok", at: "2026-12-26T10:00:00Z", repos: [{ id: "basalt", ok: true }], clock: { synced: true } };
  const v = U.checkView({ checked: "2026-12-26T10:00:00Z", updates: [], check: ok }, NOW_MS);
  assert.equal(v.state, "ok");
  assert.equal(v.stale, true);
  assert.equal(v.upToDate, false);
  assert.equal(v.ageDays, 3);
  // A day old: fine.
  const fresh = U.checkView({ checked: "2026-12-28T21:00:00Z", updates: [], check: ok }, NOW_MS);
  assert.equal(fresh.upToDate, true);
  assert.equal(fresh.stale, false);
  // An older assistant without the per repository check: the same rule.
  assert.equal(U.checkView({ checked: "2026-12-20T10:00:00Z", updates: [] }, NOW_MS).upToDate, false);
});

test("a running or unfinished check is never up to date", () => {
  for (const st of ["running", "incomplete"]) {
    const v = view({ checked: "2026-12-29T19:00:00Z", updates: [], check: { state: st, at: "2026-12-29T19:59:00Z", repos: [{ id: "basalt", ok: true }] } });
    assert.equal(v.state, st);
    assert.equal(v.upToDate, false);
  }
});

test("the outage counts from the first failed check, not from the last good one", () => {
  const r = repo("basalt", { cause: "unreachable", last_ok: "2026-12-21T10:00:00Z", failing_since: "2026-12-29T08:00:00Z" });
  assert.equal(U.outageDays(r, NOW_MS), 0);
  assert.equal(U.outageDays(repo("basalt", { cause: "unreachable", failing_since: "2026-12-21T08:00:00Z" }), NOW_MS), 8);
});

test("passing causes, config, and whose repository it is", () => {
  assert.equal(U.causeKind({ cause: "timeout" }), "timeout");
  assert.equal(U.causeKind({ cause: "transport" }), "transport");
  assert.equal(U.causeKind({ cause: "config" }), "config");
  assert.equal(U.systemRepo({ id: "basalt", basalt: true }), true);
  assert.equal(U.systemRepo({ id: "updates", fedora: true }), true);
  assert.equal(U.systemRepo({ id: "*" }), true);
  assert.equal(U.systemRepo({ id: "vendor" }), false);
  const v = view({ checked: "2026-12-29T19:00:00Z", updates: [], check: { state: "offline", transport_limit_hours: 48, skipped: 2, list_error: "x", repos: [] } });
  assert.equal(v.transportHours, 48);
  assert.equal(v.skipped, 2);
  assert.equal(v.listError, true);
});
