// Tests of shell/shot.js: the screenshot tool's geometry across displays
// at different scales, the selection's handles, the drawings and the key
// names of the shortcuts. Run with Node's test runner: `make test-js` or
// `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const S = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "..", "shot.js"), "utf8"), S);
const plain = v => JSON.parse(JSON.stringify(v));

// The owner's desk, as the daemon's shot.begin describes it: a 2560x1600
// panel at 150% and a 2560x1080 monitor at 100% to its right.
const desk = [
  { name: "eDP-1", rect: { x: 0, y: 0, width: 1707, height: 1067 }, scale: 1.5, width: 2560, height: 1600 },
  { name: "DP-1", rect: { x: 1707, y: 0, width: 2560, height: 1080 }, scale: 1, width: 2560, height: 1080 },
];

test("the plan matches the daemon's (internal/shot TestPlan*)", () => {
  let p = S.plan(desk, { x: 10, y: 20, width: 100, height: 50 });
  assert.equal(p.width, 150); assert.equal(p.height, 75); assert.equal(p.ref, "eDP-1");
  p = S.plan(desk, { x: 2000, y: 20, width: 100, height: 50 });
  assert.equal(p.width, 100); assert.equal(p.ref, "DP-1");
  p = S.plan(desk, { x: 1600, y: 100, width: 300, height: 200 });
  assert.deepEqual([p.width, p.height, p.ref], [450, 300, "eDP-1"]);
  // Snapped to the panel's pixel grid.
  p = S.plan(desk, { x: 100.3, y: 50.2, width: 200, height: 100 });
  assert.equal(p.x0, 150 / 1.5);
  assert.equal(S.plan(desk, { x: 9000, y: 9000, width: 10, height: 10 }), null);
  // niri: 1171 pixels at 1.5 reported as 781 logical pixels.
  p = S.plan([{ name: "winit", rect: { x: 0, y: 0, width: 1277, height: 781 }, scale: 1.5, width: 1916, height: 1171 }], { x: 0, y: 0, width: 1277, height: 781 });
  assert.deepEqual([p.width, p.height], [1916, 1171]);
  assert.equal(S.plan(desk, { x: 5, y: 5, width: 0, height: 5 }), null);
});

test("handles and dragging keep the selection on the displays", () => {
  const sel = { x: 100, y: 100, width: 200, height: 100 };
  assert.equal(S.handleAt(sel, 100, 100, 6), "nw");
  assert.equal(S.handleAt(sel, 300, 150, 6), "e");
  assert.equal(S.handleAt(sel, 200, 199, 6), "s");
  assert.equal(S.handleAt(sel, 200, 150, 6), "inside");
  assert.equal(S.handleAt(sel, 50, 50, 6), "");
  const box = S.bounds(desk);
  assert.deepEqual(plain(box), { x: 0, y: 0, width: 4267, height: 1080 });
  // sway's rounding: 2560 pixels at 150% reported as 1706 logical pixels.
  assert.deepEqual(plain(S.extent({ rect: { x: 0, y: 0, width: 1706, height: 1066 }, scale: 1.5, width: 2560, height: 1599 })),
    { x: 0, y: 0, width: 2560 / 1.5, height: 1066 });
  assert.deepEqual(plain(S.dragSel(sel, "inside", -500, 0, box)), { x: 0, y: 100, width: 200, height: 100 });
  assert.deepEqual(plain(S.dragSel(sel, "se", 50, 20, box)), { x: 100, y: 100, width: 250, height: 120 });
  // Past the opposite edge: the rectangle flips, never negative.
  assert.deepEqual(plain(S.dragSel(sel, "w", 300, 0, box)), { x: 300, y: 100, width: 100, height: 100 });
  assert.deepEqual(plain(S.nudgeSel(sel, "Right", 10, false, box)), { x: 110, y: 100, width: 200, height: 100 });
  assert.deepEqual(plain(S.nudgeSel(sel, "Down", 1, true, box)), { x: 100, y: 100, width: 200, height: 101 });
});

test("a click selects the window under the pointer", () => {
  const spaces = [{ id: "1", visible: true }, { id: "2", visible: false }];
  const wins = [
    { rect: { x: 0, y: 0, width: 1000, height: 800 }, workspace: "1" },
    { rect: { x: 100, y: 100, width: 300, height: 200 }, workspace: "1" },
    { rect: { x: 0, y: 0, width: 50, height: 50 }, workspace: "2" },
    { rect: { x: 0, y: 0, width: 40, height: 40 }, workspace: "1", state: "minimized" },
  ];
  assert.deepEqual(plain(S.windowAt(wins, spaces, 150, 150)), { x: 100, y: 100, width: 300, height: 200 });
  assert.deepEqual(plain(S.windowAt(wins, spaces, 10, 10)), { x: 0, y: 0, width: 1000, height: 800 });
  wins[0].focused = true;
  assert.deepEqual(plain(S.windowAt(wins, spaces, 150, 150)), { x: 0, y: 0, width: 1000, height: 800 });
  assert.equal(S.windowAt(wins, spaces, 5000, 5000), null);
  assert.equal(S.outputAt(desk, 2000, 10).name, "DP-1");
});

test("markers count up, hidden areas go to the daemon, empty drawings are dropped", () => {
  const items = [
    { kind: "marker", n: 1, x1: 10, y1: 10 }, { kind: "marker", n: 2, x1: 20, y1: 20 },
    { kind: "blur", x1: 50, y1: 60, x2: 10, y2: 20 }, { kind: "arrow", x1: 0, y1: 0, x2: 30, y2: 30 },
  ];
  assert.equal(S.nextMarker(items), 3);
  assert.deepEqual(plain(S.hides(items)), [{ kind: "blur", rect: { x: 10, y: 20, width: 40, height: 40 } }]);
  assert.equal(S.drawn(items), 3);
  assert.equal(S.meaningful({ kind: "arrow", x1: 5, y1: 5, x2: 5.5, y2: 5 }), false);
  assert.equal(S.meaningful({ kind: "text", text: "  " }), false);
  assert.equal(S.meaningful({ kind: "pen", points: [[1, 1]] }), false);
  const pts = [[0, 0]];
  assert.equal(S.addPoint(pts, 0.5, 0.2), false);
  assert.equal(S.addPoint(pts, 3, 0), true);
});

test("painting: every kind draws, hidden areas and the edited text do not", () => {
  const calls = [];
  const ctx = new Proxy({}, {
    get: (o, k) => (k in o ? o[k] : (...a) => calls.push(k + "(" + a.map(v => typeof v === "number" ? Math.round(v) : v).join(",") + ")")),
    set: (o, k, v) => { o[k] = v; calls.push(k + "=" + v); return true; },
  });
  const edited = { kind: "text", text: "being edited", x1: 0, y1: 0, color: "#ffffff", size: 1 };
  const items = [
    { kind: "arrow", x1: 0, y1: 0, x2: 100, y2: 0, color: "#e5383b", size: 2 },
    { kind: "rect", x1: 10, y1: 10, x2: 60, y2: 40, color: "#3a86ff", size: 1 },
    { kind: "ellipse", x1: 10, y1: 10, x2: 60, y2: 40, color: "#3a86ff", size: 1 },
    { kind: "highlight", points: [[0, 0], [50, 0]], color: "#fcbf49", size: 0 },
    { kind: "text", text: "Olá\nmundo", x1: 5, y1: 5, color: "#111111", size: 2 },
    { kind: "marker", n: 3, x1: 30, y1: 30, color: "#e5383b", size: 1 },
    { kind: "pixelate", x1: 0, y1: 0, x2: 10, y2: 10 },
    edited,
  ];
  S.paint(ctx, items, { font: "Inter", skip: edited, draft: { kind: "line", x1: 0, y1: 0, x2: 9, y2: 9, color: "#111111", size: 0 } });
  const log = calls.join(" ");
  // Arrow: the shaft stops in the head (5 * 4.2 = 21 px), the head ends at the point.
  assert.match(log, /moveTo\(0,0\) lineTo\(79,0\) stroke\(\) beginPath\(\) moveTo\(100,0\)/);
  assert.match(log, /strokeRect\(10,10,50,30\)/);
  assert.match(log, /ellipse\(10,10,50,30\)/);
  assert.match(log, /globalAlpha=0.4/);
  assert.match(log, /fillText\(Olá,5,5\).*fillText\(mundo,5,35\)/);
  assert.match(log, /fillText\(3,30,31\)/);
  assert.match(log, /lineTo\(9,9\)/, "the draft is drawn");
  assert.doesNotMatch(log, /being edited/);
  assert.equal(calls.filter(c => c.startsWith("save")).length, 7, "one save per drawn item");
});

// ---- Numbered steps that point (pointerPath, aimMarker)

const near = (a, b, eps, msg) => assert.ok(Math.abs(a - b) <= (eps || 1e-9), `${msg || ""} ${a} != ${b}`);
const dot = (a, b) => a[0] * b[0] + a[1] * b[1];
const sub = (a, b) => [a[0] - b[0], a[1] - b[1]];
const len = v => Math.hypot(v[0], v[1]);
// A point of the side from p through c to the tip (quadratic curve).
const bez = (p, c, t, u) => [0, 1].map(i => (1 - u) * (1 - u) * p[i] + 2 * (1 - u) * u * c[i] + u * u * t[i]);
// The signed distance of a point from the line centre -> tip.
const across = (cx, cy, tx, ty, q) => ((tx - cx) * (q[1] - cy) - (ty - cy) * (q[0] - cx)) / Math.hypot(tx - cx, ty - cy);

test("a pointing step: the tail leaves the circle tangentially on both sides", () => {
  for (const [cx, cy, r, tx, ty] of [[100, 100, 14, 160, 130], [0, 0, 21, -400, 15], [50, 50, 11, 50, 66], [10, 20, 27, 10, -900]]) {
    const p = S.pointerPath(cx, cy, r, tx, ty);
    assert.ok(p, "a tail");
    assert.deepEqual(plain(p.tip), [tx, ty]);
    for (const [pt, c] of [[p.p1, p.c1], [p.p2, p.c2]]) {
      near(len(sub(pt, [cx, cy])), r, 1e-9, "on the circle");
      // Tangent: the side starts at right angles to the radius.
      near(dot(sub(c, pt), sub(pt, [cx, cy])) / (len(sub(c, pt)) * r), 0, 1e-9, "tangent");
    }
    // The arc goes around the back: more than half the circle, less than all of it.
    assert.ok(p.a2 - p.a1 > Math.PI && p.a2 - p.a1 < 2 * Math.PI);
    near(Math.cos(p.a1) * r + cx, p.p1[0], 1e-9); near(Math.sin(p.a2) * r + cy, p.p2[1], 1e-9);
  }
});

test("a pointing step: symmetric about its axis, the same at any angle", () => {
  const base = S.pointerPath(0, 0, 14, 70, 0);
  near(base.p1[0], base.p2[0]); near(base.p1[1], -base.p2[1]);
  near(base.c1[0], base.c2[0]); near(base.c1[1], -base.c2[1]);
  // Rotated by any angle about the centre: the same shape, rotated.
  for (const deg of [15, 45, 90, 135, 180, 225, 300, 359]) {
    const a = deg * Math.PI / 180, rot = q => [q[0] * Math.cos(a) - q[1] * Math.sin(a), q[0] * Math.sin(a) + q[1] * Math.cos(a)];
    const t = rot([70, 0]), p = S.pointerPath(0, 0, 14, t[0], t[1]);
    for (const k of ["p1", "c1", "p2", "c2"]) {
      near(p[k][0], rot(base[k])[0], 1e-9, `${k} at ${deg}`); near(p[k][1], rot(base[k])[1], 1e-9, `${k} at ${deg}`);
    }
    near(p.a2 - p.a1, base.a2 - base.a1, 1e-9);
  }
});

test("a pointing step: the sides narrow to the tip without crossing, short or long", () => {
  for (const k of [1.4, 1.6, 2, 4, 8, 30, 200]) {
    const r = 17, tx = r * k, p = S.pointerPath(0, 0, r, tx, 0);
    assert.ok(p, `a tail at ${k} radii`);
    let prev = Infinity;
    for (let i = 0; i <= 50; i++) {
      const u = i / 50, q = bez(p.p1, p.c1, [tx, 0], u);
      const h = across(0, 0, tx, 0, q);
      assert.ok(h >= -1e-9, `side 1 stays on its side (${k}, ${u})`);
      assert.ok(h <= prev + 1e-9, `and narrows (${k}, ${u})`);
      prev = h;
      // Slightly hollow: never outside the straight line from p1 to the tip.
      const chord = p.p1[1] * (tx - q[0]) / (tx - p.p1[0]);
      assert.ok(h <= chord + 1e-9, `hollow (${k}, ${u})`);
    }
    // The tail is never wider than the circle, and the tip is sharp.
    assert.ok(p.p1[1] - p.p2[1] <= 2 * r);
    const half = Math.atan2(p.c1[1], tx - p.c1[0]);
    assert.ok(half > 0 && half < Math.PI / 4, `tip half-angle ${half}`);
  }
});

test("a pointing step: a tip inside or near the circle gives the plain circle", () => {
  assert.equal(S.pointerPath(0, 0, 14, 0, 0), null, "on the centre");
  assert.equal(S.pointerPath(0, 0, 14, 5, 5), null, "inside");
  assert.equal(S.pointerPath(0, 0, 14, 14, 0), null, "on the circle");
  assert.equal(S.pointerPath(0, 0, 14, 14 * S.POINTER_MIN - 0.01, 0), null, "just short of the minimum");
  assert.ok(S.pointerPath(0, 0, 14, 14 * S.POINTER_MIN, 0), "at the minimum");
  assert.equal(S.pointerPath(0, 0, 14, NaN, 3), null);
  assert.equal(S.pointerPath(0, 0, 14, undefined, undefined), null);
  assert.equal(S.pointerPath(0, 0, 0, 50, 50), null, "no radius");
});

test("aiming a step: circle where pressed, tip at the pointer; Ctrl swaps; Shift snaps", () => {
  const r = S.markerRadius(1);
  assert.equal(r, 14);
  // A short drag stays a plain circle where the button went down.
  let it = S.aimMarker({ kind: "marker", n: 1, size: 1 }, 100, 100, 110, 104, false, false);
  assert.deepEqual(plain(it), { kind: "marker", n: 1, size: 1, x1: 100, y1: 100 });
  it = S.aimMarker(it, 100, 100, 200, 160, false, false);
  assert.deepEqual([it.x1, it.y1, it.x2, it.y2], [100, 100, 200, 160]);
  // Back near the circle: plain again (the tip is dropped).
  it = S.aimMarker(it, 100, 100, 105, 100, false, false);
  assert.equal(it.x2, undefined);
  // Ctrl: the tip where the button went down, the circle at the pointer.
  it = S.aimMarker({ kind: "marker", n: 2, size: 1 }, 100, 100, 200, 160, true, false);
  assert.deepEqual([it.x1, it.y1, it.x2, it.y2], [200, 160, 100, 100]);
  it = S.aimMarker({ kind: "marker", n: 2, size: 1 }, 100, 100, 104, 104, true, false);
  assert.deepEqual([it.x1, it.y1, it.x2], [100, 100, undefined]);
  // Shift: 15 degree steps, the same length (here 45 degrees).
  it = S.aimMarker({ kind: "marker", n: 3, size: 1 }, 0, 0, 100, 92, false, true);
  near(it.x2, it.y2, 1e-9); near(Math.hypot(it.x2, it.y2), Math.hypot(100, 92), 1e-9);
  const q = S.snap(0, 0, 100, 3);
  near(q[1], 0, 1e-9); near(q[0], Math.hypot(100, 3), 1e-9);
  // Pointing steps count with the plain ones.
  assert.equal(S.nextMarker([{ kind: "marker", n: 1, x1: 0, y1: 0 }, { kind: "marker", n: 2, x1: 0, y1: 0, x2: 90, y2: 0 }]), 3);
  assert.equal(S.meaningful({ kind: "marker", n: 1, x1: 0, y1: 0, x2: 90, y2: 0 }), true);
  // Its box holds the circle and the tip.
  assert.deepEqual(plain(S.itemRect({ kind: "marker", size: 1, x1: 50, y1: 50, x2: 150, y2: 20 })), { x: 36, y: 20, width: 114, height: 44 });
  assert.deepEqual(plain(S.itemRect({ kind: "marker", size: 1, x1: 50, y1: 50 })), { x: 36, y: 36, width: 28, height: 28 });
});

test("painting a pointing step: one filled shape, then the ring and the upright number", () => {
  const calls = [];
  const ctx = new Proxy({}, {
    get: (o, k) => (k in o ? o[k] : (...a) => calls.push(k + "(" + a.map(v => typeof v === "number" ? Math.round(v) : v).join(",") + ")")),
    set: (o, k, v) => { o[k] = v; calls.push(k + "=" + v); return true; },
  });
  S.paint(ctx, [{ kind: "marker", n: 1, x1: 100, y1: 100, x2: 160, y2: 160, color: "#e5383b", size: 1 }], { font: "Inter" });
  const log = calls.join(" ");
  assert.match(log, /beginPath\(\) moveTo\(160,160\) quadraticCurveTo\([^)]*\) arc\(100,100,14,[^)]*,false\) quadraticCurveTo\([^)]*,160,160\) closePath\(\) fill\(\) beginPath\(\) arc\(100,100,14,0,6,false\) [^]*stroke\(\)/);
  assert.match(log, /fillText\(1,100,101\)/);
  assert.doesNotMatch(log, /rotate/);
  // Without a tip: the plain circle, as before.
  calls.length = 0;
  S.paint(ctx, [{ kind: "marker", n: 2, x1: 100, y1: 100, color: "#e5383b", size: 1 }], { font: "Inter" });
  assert.doesNotMatch(calls.join(" "), /quadraticCurveTo/);
});

test("contrast picks a readable color", () => {
  assert.equal(S.contrast("#ffffff"), "#111111");
  assert.equal(S.contrast("#fcbf49"), "#111111");
  assert.equal(S.contrast("#e5383b"), "#ffffff");
  assert.equal(S.contrast("#111111"), "#ffffff");
});

test("tools by key", () => {
  assert.equal(S.toolByKey("a"), "arrow");
  assert.equal(S.toolByKey("X"), "pixelate");
  assert.equal(S.toolByKey("Z"), "");
  const keys = Array.from(S.TOOLS, t => t.key);
  assert.equal(new Set(keys).size, keys.length, "each tool has its own key");
});

test("key presses become shortcut names (internal/shortcuts)", () => {
  const Shift = 0x02000000, Ctrl = 0x04000000, Alt = 0x08000000, Meta = 0x10000000;
  assert.equal(S.comboFromKey(0x01000009, 0), "Print");
  assert.equal(S.comboFromKey(0x01000009, Shift), "Shift+Print");
  assert.equal(S.comboFromKey(0x0100000a, Alt), "Alt+Print", "Sys_Req is the Print key with Alt");
  assert.equal(S.comboFromKey(0x53, Meta | Shift), "Super+Shift+S");
  assert.equal(S.comboFromKey(0x34, Ctrl | Alt), "Ctrl+Alt+4");
  assert.equal(S.comboFromKey(0x24, Ctrl | Shift), "Ctrl+Shift+4", "Shift+4 arrives as $");
  assert.equal(S.comboFromKey(0x01000035, 0), "F6");
  assert.equal(S.comboFromKey(0x01000020, Shift), "", "a modifier alone");
  assert.equal(S.comboLabel("Ctrl+Page_Up"), "Ctrl+Page Up");
});

test("keypad keys keep their keypad names (the window grid binds them)", () => {
  const Ctrl = 0x04000000, Alt = 0x08000000, Meta = 0x10000000, Keypad = 0x20000000;
  assert.equal(S.comboFromKey(0x37, Meta | Keypad), "Super+KP_7", "Num Lock on");
  assert.equal(S.comboFromKey(0x01000010, Meta | Keypad), "Super+KP_Home", "Num Lock off");
  assert.equal(S.comboFromKey(0x01000016, Meta | Keypad), "Super+KP_Prior");
  assert.equal(S.comboFromKey(0x01000005, Meta | Keypad), "Super+KP_Enter");
  assert.equal(S.comboFromKey(0x2b, Meta | Keypad), "Super+KP_Add");
  assert.equal(S.comboFromKey(0x35, Ctrl | Alt | Keypad), "Ctrl+Alt+KP_5");
  assert.equal(S.comboFromKey(0x37, Meta), "Super+7", "the 7 above the letters");
  assert.equal(S.comboFromKey(0x01000010, Ctrl), "Ctrl+Home");
  assert.equal(S.comboLabel("Super+KP_7"), "Super+Keypad 7");
  assert.equal(S.comboLabel("Super+KP_Prior"), "Super+Keypad Page Up");
  assert.equal(S.comboLabel("Super+KP_Add"), "Super+Keypad +");
});

test("the saved screenshot's Open folder button is plain data (Notifs.qml)", () => {
  const a = S.folderActions("/home/p/Pictures/Screenshots", "Open folder");
  for (const x of a) for (const k of Object.keys(x)) assert.notEqual(typeof x[k], "function", k);
  assert.deepEqual(plain(a), [{ id: "folder", text: "Open folder", page: "", run: ["xdg-open", "/home/p/Pictures/Screenshots"] }]);
  assert.deepEqual(plain(S.folderActions("", "Open folder")), [], "copied only: no folder, no button");
});
