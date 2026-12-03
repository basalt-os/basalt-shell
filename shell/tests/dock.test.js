// Tests of shell/dock.js: the dock's displays, sizes, place on the
// screen, auto hide and drag and drop. Run with Node's test runner:
// `make test-js` or `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const D = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "..", "dock.js"), "utf8"), D);
const plain = v => JSON.parse(JSON.stringify(v));

test("every display, the chosen one, or the first when it is gone", () => {
  assert.deepEqual(plain(D.showOn(["eDP-1", "DP-2"], "")), ["eDP-1", "DP-2"]);
  assert.deepEqual(plain(D.showOn(["eDP-1", "DP-2"], "DP-2")), ["DP-2"]);
  assert.deepEqual(plain(D.showOn(["eDP-1"], "DP-2")), ["eDP-1"]);
  assert.deepEqual(plain(D.showOn([], "DP-2")), []);
});

test("icons keep their size when they fit and shrink when they do not", () => {
  const f = D.fit(6, 48, 1700);
  assert.equal(f.icon, 48);
  assert.equal(f.cell, 48 + 2 * 8);
  assert.equal(f.length, 6 * 64 + 8);
  // 30 apps on a 1080 px tall side: smaller icons, inside the space.
  const g = D.fit(30, 64, 1000);
  assert.ok(g.icon < 64 && g.icon >= 20, `icon ${g.icon}`);
  assert.ok(g.length <= 1000, `length ${g.length}`);
  // Never under 20 px, even when nothing fits.
  assert.equal(D.fit(200, 48, 300).icon, 20);
});

test("the strip's place: centered on its edge, inside what the panel leaves", () => {
  // A 1707x1067 laptop panel at 150 % beside a 2560x1080 monitor at 100 %.
  const laptop = { x: 0, y: 0, width: 1707, height: 1067 };
  const wide = { x: 1707, y: 0, width: 2560, height: 1080 };
  assert.deepEqual(plain(D.rect("bottom", laptop, 400, 72, 8, { top: 40, bottom: 0 })), { x: 653.5, y: 987, width: 400, height: 72 });
  assert.deepEqual(plain(D.rect("bottom", wide, 400, 72, 8, { top: 0, bottom: 40 })), { x: 1707 + 1080, y: 960, width: 400, height: 72 });
  assert.deepEqual(plain(D.rect("left", wide, 300, 72, 8, { top: 40, bottom: 0 })), { x: 1715, y: 40 + (1040 - 300) / 2, width: 72, height: 300 });
  assert.deepEqual(plain(D.rect("right", laptop, 300, 72, 8, null)), { x: 1707 - 8 - 72, y: (1067 - 300) / 2, width: 72, height: 300 });
});

test("a window overlaps the dock only when shown on its workspace and touching it", () => {
  const r = { x: 600, y: 990, width: 400, height: 72 };
  const wins = [
    { id: "1", workspace: "5", rect: { x: 0, y: 0, width: 800, height: 600 } },
    { id: "2", workspace: "6", rect: { x: 500, y: 900, width: 800, height: 600 } },
    { id: "3", workspace: "5", state: "minimized", rect: { x: 500, y: 900, width: 800, height: 600 } },
    { id: "4", workspace: "5", rect: { x: 0, y: 0, width: 0, height: 0 } },
  ];
  assert.equal(D.overlaps(r, wins, ["5"]), false);
  assert.equal(D.overlaps(r, wins, ["5", "6"]), true);
  assert.equal(D.overlaps(r, wins.concat([{ id: "5", workspace: "5", rect: { x: 999, y: 1000, width: 10, height: 10 } }]), ["5"]), true);
  // Touching edges do not overlap.
  assert.equal(D.overlaps(r, [{ id: "6", workspace: "5", rect: { x: 0, y: 0, width: 1000, height: 990 } }], ["5"]), false);
});

test("auto hide: hides only with a window over it and nobody using it", () => {
  assert.equal(D.hidden("always", { overlap: true }), false);
  assert.equal(D.hidden("off", { overlap: true }), false);
  assert.equal(D.hidden("autohide", { overlap: false }), false);
  assert.equal(D.hidden("autohide", { overlap: true }), true);
  for (const k of ["hovered", "menu", "keyboard", "dragging"]) {
    assert.equal(D.hidden("autohide", { overlap: true, [k]: true }), false, k);
  }
});

test("a dragged pin lands where it is dropped", () => {
  assert.equal(D.dropIndex(0, 130, 64, 4), 2);
  assert.equal(D.dropIndex(3, -64 * 2 - 10, 64, 4), 1);
  assert.equal(D.dropIndex(1, 20, 64, 4), 1);
  assert.equal(D.dropIndex(1, 999, 64, 4), 3);
  assert.equal(D.dropIndex(1, -999, 64, 4), 0);
});

test("indicators and the two groups", () => {
  assert.equal(D.dots(0), 0);
  assert.equal(D.dots(2), 2);
  assert.equal(D.dots(9), 3);
  const s = D.split([{ id: "a", pinned: true }, { id: "b" }, { id: "c", pinned: true }]);
  assert.deepEqual(plain(s.pinned.map(i => i.id)), ["a", "c"]);
  assert.deepEqual(plain(s.running.map(i => i.id)), ["b"]);
});
