// Tests of shell/plansheet.js: the confirmation sheet's list of steps.
// Run with Node's test runner: `make test-js`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const ctx = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "..", "plansheet.js"), "utf8"), ctx);
const S = ctx;

test("Confirm stays disarmed until every step was shown", () => {
  // 20 rows of 30 px in a list 300 px high: 10 rows hidden at first.
  assert.equal(S.seenAll(false, 0, 300, 600), false);
  assert.equal(S.hiddenBelow(0, 300, 600, 20), 10);
  // Halfway: still not seen.
  assert.equal(S.seenAll(false, 150, 300, 600), false);
  assert.equal(S.hiddenBelow(150, 300, 600, 20), 5);
  // At the end: seen, nothing below; back to the top: still seen.
  assert.equal(S.seenAll(false, 300, 300, 600), true);
  assert.equal(S.hiddenBelow(300, 300, 600, 20), 0);
  assert.equal(S.seenAll(true, 0, 300, 600), true);
});

test("a list that fits is seen at once", () => {
  assert.equal(S.seenAll(false, 0, 300, 240), true);
  assert.equal(S.hiddenBelow(0, 300, 240, 8), 0);
  // Fractional sizes.
  assert.equal(S.atEnd(0, 299.6, 300), true);
});

test("keys scroll the list within its bounds", () => {
  assert.equal(S.scrollBy("down", 0, 300, 600, 30), 30);
  assert.equal(S.scrollBy("up", 0, 300, 600, 30), 0);
  assert.equal(S.scrollBy("pagedown", 0, 300, 600, 30), 270);
  assert.equal(S.scrollBy("end", 0, 300, 600, 30), 300);
  assert.equal(S.scrollBy("pagedown", 290, 300, 600, 30), 300);
  assert.equal(S.scrollBy("home", 200, 300, 600, 30), 0);
  // Pressing End reaches the end: the steps were seen.
  assert.equal(S.seenAll(false, S.scrollBy("end", 0, 300, 600, 30), 300, 600), true);
});

test("the rows below are counted from where they are, whatever their height", () => {
  // Rows of one and two lines.
  const rows = [{ y: 0, h: 30 }, { y: 34, h: 52 }, { y: 90, h: 30 }, { y: 124, h: 52 }, { y: 180, h: 30 }];
  assert.equal(S.hiddenRows(rows, 100), 3);
  assert.equal(S.hiddenRows(rows, 176), 1);
  assert.equal(S.hiddenRows(rows, 210), 0);
  assert.equal(S.hiddenRows([], 0), 0);
});
