// Tests of shell/drivers.js: which part of Settings, Additional drivers
// shows for every state of the assistant's report, the steps of a change,
// and the Secure Boot step. Run with Node's test runner: `make test-js` or
// `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const shell = path.join(__dirname, "..");
const D = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(shell, "drivers.js"), "utf8"), D);

const report = (page, extra) => Object.assign({ recommendation: {}, state: {}, secure_boot: {}, page: page }, extra || {});

test("every page state of the assistant has its view", () => {
  for (const s of ["none", "unsupported", "unchecked", "unavailable", "ready", "restart", "trial", "active", "fallback"]) {
    assert.equal(D.view(report({ state: s }), "", ""), s);
  }
  assert.equal(D.view(null, "", ""), "loading");
  assert.equal(D.view({ coming_soon: true }, "", ""), "coming-soon");
  assert.equal(D.view(report({ state: "something new" }), "", ""), "unsupported");
});

test("a change applied from the page shows its steps, then the restart", () => {
  const ready = report({ state: "ready", can_install: true, mok: "not-needed" });
  assert.equal(D.view(ready, "install", ""), "applying");
  assert.equal(D.view(ready, "", "install"), "restart-install");
  assert.equal(D.view(report({ state: "active" }), "remove", ""), "applying");
  assert.equal(D.view(report({ state: "fallback" }), "", "rollback"), "restart-rollback");
  // Queuing the key or turning a channel on keeps the page where it is.
  assert.equal(D.view(ready, "mok", ""), "ready");
  assert.equal(D.view(report({ state: "unavailable", reason: "repo-not-published" }), "channel", ""), "unavailable");
});

test("no Install button for any reason the install cannot work", () => {
  for (const reason of ["no-definition", "repo-not-published", "repo-unreachable", "packages-missing", "no-module", "kernel-newer"]) {
    const pg = { state: "unavailable", reason: reason, can_install: false, mok: "not-needed" };
    assert.equal(D.view(report(pg), "", ""), "unavailable");
    assert.equal(D.installEnabled(pg, true, ""), false, reason);
  }
  const ready = { state: "ready", can_install: true, mok: "not-needed" };
  assert.equal(D.installEnabled(ready, false, ""), false, "license not accepted");
  assert.equal(D.installEnabled(ready, true, "install"), false, "already installing");
  assert.equal(D.installEnabled(ready, true, ""), true);
  assert.equal(D.installEnabled({ state: "ready", can_install: false, mok: "needed" }, true, ""), false, "the key first");
  assert.equal(D.installEnabled({ state: "ready", can_install: true, mok: "pending" }, true, ""), true, "one restart does both");
});

test("an assistant without the page block still maps", () => {
  const old = (rec, st, sb) => ({ recommendation: rec, state: st || {}, secure_boot: sb || {} });
  assert.equal(D.pageOf(old({ action: "unavailable" })).state, "unavailable");
  assert.equal(D.pageOf(old({ action: "unavailable" })).reason, "no-definition");
  assert.equal(D.pageOf(old({ action: "installed" }, { mode: "trial" })).state, "restart");
  assert.equal(D.pageOf(old({ action: "installed" }, { mode: "active" })).state, "active");
  assert.equal(D.pageOf(old({ action: "fallback" }, { reason: "x", snapshot: "4" })).remedies[0], "rollback");
  const ready = D.pageOf(old({ action: "install", blockers: ["enroll"] }, {}, { efi: true, enabled: true }));
  assert.equal(ready.state, "ready");
  assert.equal(ready.can_install, false);
  assert.equal(ready.mok, "needed");
  assert.equal(D.pageOf({ coming_soon: true }), null);
});

test("the steps of each change follow the running step", () => {
  assert.deepEqual(Array.from(D.stepsFor("install")), ["snapshot", "check", "definition", "channel", "packages", "arm", "checks"]);
  assert.deepEqual(Array.from(D.stepStates("install", "", false)), ["todo", "todo", "todo", "todo", "todo", "todo", "todo"]);
  assert.deepEqual(Array.from(D.stepStates("install", "packages", false)), ["done", "done", "done", "done", "now", "todo", "todo"]);
  assert.deepEqual(Array.from(D.stepStates("remove", "x", true)), ["done", "done", "done", "done"]);
  assert.deepEqual(Array.from(D.stepsFor("nothing")), []);
});

test("the Secure Boot step", () => {
  const pg = (mok) => ({ state: "ready", mok: mok });
  assert.equal(D.mokPhase(pg("not-needed"), null, "", false), "not-needed");
  assert.equal(D.mokPhase(pg("enrolled"), null, "", false), "not-needed");
  assert.equal(D.mokPhase(pg("needed"), null, "", false), "needed");
  assert.equal(D.mokPhase(pg("needed"), null, "48219037", false), "write-down");
  assert.equal(D.mokPhase(pg("pending"), null, "48219037", true), "restart");
  assert.equal(D.mokPhase(pg("pending"), null, "", false), "waiting");
  // After the restart: it worked, or it did not.
  assert.equal(D.mokPhase(pg("enrolled"), { result: "enrolled" }, "", false), "enrolled-now");
  assert.equal(D.mokPhase(pg("needed"), { result: "not-enrolled" }, "", false), "not-confirmed");
  assert.equal(D.mokPhase(pg("pending"), { result: "pending" }, "", false), "waiting");
  assert.equal(D.otpGroups("48219037"), "4821 9037");
  assert.equal(D.otpGroups(""), "");
});
