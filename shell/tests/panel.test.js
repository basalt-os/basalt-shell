// Tests of shell/panel.js and shell/shellupdate.js: the panel's displays
// and the update notice. Run with Node's test runner: `make test-js`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const load = f => {
  const ctx = vm.createContext({});
  vm.runInContext(fs.readFileSync(path.join(__dirname, "..", f), "utf8"), ctx);
  return ctx;
};
const P = load("panel.js");
const U = load("shellupdate.js");
const B = load("build.js");
const plain = v => JSON.parse(JSON.stringify(v));

test("the panel on every display, the chosen one, never on none", () => {
  const screens = ["eDP-1", "HDMI-A-1"];
  assert.deepEqual(plain(P.showOn(screens, ["eDP-1", "HDMI-A-1"])), screens);
  assert.deepEqual(plain(P.showOn(screens, ["HDMI-A-1"])), ["HDMI-A-1"]);
  // The daemon said nothing (an older daemon, not connected yet).
  assert.deepEqual(plain(P.showOn(screens, [])), screens);
  assert.deepEqual(plain(P.showOn(screens, undefined)), screens);
  // The chosen display left before the daemon's next state.
  assert.deepEqual(plain(P.showOn(["eDP-1"], ["HDMI-A-1"])), ["eDP-1"]);
  assert.deepEqual(plain(P.showOn([], ["HDMI-A-1"])), []);
});

test("surfaces open on the focused display, or under a panel", () => {
  const screens = ["eDP-1", "HDMI-A-1"];
  const ws = [{ output: "eDP-1", focused: false }, { output: "HDMI-A-1", focused: true }];
  assert.equal(P.focusedScreen(screens, ws), "HDMI-A-1");
  assert.equal(P.focusedScreen(screens, []), "eDP-1");
  assert.equal(P.focusedScreen(screens, [{ output: "DP-9", focused: true }]), "eDP-1");
  // The focused display has a panel: there.
  assert.equal(P.panelScreen(screens, screens, "HDMI-A-1"), "HDMI-A-1");
  // It has none: under the panel of the other display.
  assert.equal(P.panelScreen(screens, ["eDP-1"], "HDMI-A-1"), "eDP-1");
  assert.equal(P.panelScreen(screens, [], "HDMI-A-1"), "HDMI-A-1");
  assert.equal(P.panelScreen(screens, [], ""), "eDP-1");
});

test("an older daemon, other versions, or the daemon's own check ask for a restart", () => {
  assert.equal(U.unknownOp('unknown op "dock.set"'), true);
  assert.equal(U.unknownOp("display DP-9 is not connected"), false);
  assert.equal(U.unknownOp(undefined), false);
  assert.equal(U.pending("0.10.7", "0.10.7", { pending: false }, false), false);
  assert.equal(U.pending("0.10.7", "0.10.6", null, false), true);
  assert.equal(U.pending("0.10.7", "0.10.7", { pending: true }, false), true);
  assert.equal(U.pending("0.10.7", "0.10.7", null, true), true);
  // Development builds never ask on versions alone.
  assert.equal(U.pending("dev", "0.10.6", null, false), false);
  assert.equal(U.pending("0.10.7", "0.2.0-dev", null, false), false);
});

test("the source tree's UI is a development build", () => {
  assert.equal(B.version, "dev");
});
