// The screenshot tool's logic: geometry of the selection across displays,
// hit tests for its handles, the drawings and how they are painted, and
// key names for the shortcuts. No QML or Quickshell types here, so the
// same file runs in the shell (imported as a JavaScript resource) and in
// the unit tests (shell/tests, Node). Coordinates are the global layout's
// logical pixels, as the compositor reports them.

// The tools, in toolbar order, with the key that picks each one.
var TOOLS = [
    { id: "select", key: "S", icon: "select" },
    { id: "arrow", key: "A", icon: "arrow" },
    { id: "line", key: "L", icon: "line" },
    { id: "rect", key: "R", icon: "rect" },
    { id: "ellipse", key: "E", icon: "ellipse" },
    { id: "pen", key: "P", icon: "pen" },
    { id: "highlight", key: "H", icon: "highlight" },
    { id: "text", key: "T", icon: "text" },
    { id: "marker", key: "N", icon: "marker" },
    { id: "blur", key: "B", icon: "blur" },
    { id: "pixelate", key: "X", icon: "pixelate" }
];

// Colors of the drawings (content, not the shell's look): strong ones
// that read on light and dark screens, then black and white.
var COLORS = ["#e5383b", "#f77f00", "#fcbf49", "#2a9d8f", "#3a86ff", "#8338ec", "#111111", "#ffffff"];

// Five thicknesses, in logical pixels, for each kind of drawing.
var SIZES = {
    stroke: [2, 3, 5, 8, 12],
    highlight: [10, 14, 20, 28, 38],
    text: [14, 18, 24, 32, 44],
    marker: [11, 14, 17, 21, 27]
};

function clamp(v, lo, hi) { return v < lo ? lo : (v > hi ? hi : v); }

function toolByKey(letter) {
    var l = String(letter || "").toUpperCase();
    for (var i = 0; i < TOOLS.length; i++) if (TOOLS[i].key === l) return TOOLS[i].id;
    return "";
}

// A rectangle from two corners, any order.
function rectFrom(x0, y0, x1, y1) {
    return { x: Math.min(x0, x1), y: Math.min(y0, y1), width: Math.abs(x1 - x0), height: Math.abs(y1 - y0) };
}

function contains(r, x, y) {
    return !!r && x >= r.x && x < r.x + r.width && y >= r.y && y < r.y + r.height;
}

function intersects(a, b) {
    return a.x < b.x + b.width && a.x + a.width > b.x && a.y < b.y + b.height && a.y + a.height > b.y;
}

// A display's whole area in the layout: its frame may reach a little
// past the logical size the compositor reports (2560 pixels at 150% are
// 1706.67 logical pixels, reported as 1706).
function extent(o) {
    var f = factor(o), r = o.rect;
    if (!o.width || !o.height) return { x: r.x, y: r.y, width: r.width, height: r.height };
    return { x: r.x, y: r.y, width: Math.max(r.width, o.width / f), height: Math.max(r.height, o.height / f) };
}

// The bounding box of all displays.
function bounds(outputs) {
    var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (var i = 0; i < outputs.length; i++) {
        var r = extent(outputs[i]);
        x0 = Math.min(x0, r.x); y0 = Math.min(y0, r.y);
        x1 = Math.max(x1, r.x + r.width); y1 = Math.max(y1, r.y + r.height);
    }
    return outputs.length ? { x: x0, y: y0, width: x1 - x0, height: y1 - y0 } : { x: 0, y: 0, width: 0, height: 0 };
}

// Native pixels per logical pixel of a display: its scale when the frame
// agrees with it (as internal/shot does), else measured from the frame.
function factor(o) {
    var r = o.rect;
    if (!r.width || !r.height) return 1;
    var s = o.scale || 0;
    var agrees = function (px, logical) { return Math.abs(px - logical * s) <= s + 0.5; };
    if (s > 0 && agrees(o.width, r.width) && agrees(o.height, r.height)) return s;
    return o.width / r.width;
}

// The image a selection gives, as the daemon computes it (internal/shot
// PlanFor): the density of the densest display it touches, on that
// display's pixel grid. Shown next to the selection.
function plan(outputs, sel) {
    if (!sel || sel.width < 1 || sel.height < 1) return null;
    var ref = null, k = 0, touched = 0;
    for (var i = 0; i < outputs.length; i++) {
        var o = outputs[i];
        if (!o.width || !intersects(sel, o.rect)) continue;
        touched++;
        var f = factor(o);
        if (!ref || f > k + 1e-9) { ref = o; k = f; }
    }
    if (!ref) return null;
    var px0 = Math.round((sel.x - ref.rect.x) * k), px1 = Math.round((sel.x + sel.width - ref.rect.x) * k);
    var py0 = Math.round((sel.y - ref.rect.y) * k), py1 = Math.round((sel.y + sel.height - ref.rect.y) * k);
    if (touched === 1) {
        px0 = Math.max(px0, 0); px1 = Math.min(px1, ref.width);
        py0 = Math.max(py0, 0); py1 = Math.min(py1, ref.height);
    }
    return { width: Math.max(1, px1 - px0), height: Math.max(1, py1 - py0), scale: k, scale_y: k,
             x0: ref.rect.x + px0 / k, y0: ref.rect.y + py0 / k, ref: ref.name };
}

// The handle of the selection under a point: nw, n, ne, e, se, s, sw, w,
// "inside", or "" (tol: how far from an edge still counts).
function handleAt(sel, x, y, tol) {
    if (!sel) return "";
    var l = sel.x, t = sel.y, r = sel.x + sel.width, b = sel.y + sel.height;
    if (x < l - tol || x > r + tol || y < t - tol || y > b + tol) return "";
    var nearL = Math.abs(x - l) <= tol, nearR = Math.abs(x - r) <= tol;
    var nearT = Math.abs(y - t) <= tol, nearB = Math.abs(y - b) <= tol;
    if (nearT && nearL) return "nw";
    if (nearT && nearR) return "ne";
    if (nearB && nearL) return "sw";
    if (nearB && nearR) return "se";
    if (nearT) return "n";
    if (nearB) return "s";
    if (nearL) return "w";
    if (nearR) return "e";
    return contains(sel, x, y) ? "inside" : "";
}

// The selection after dragging a handle by dx, dy (from the selection at
// the start of the drag); "inside" moves it. Kept within the displays'
// bounding box and at least 1 by 1.
function dragSel(start, handle, dx, dy, box) {
    var l = start.x, t = start.y, r = start.x + start.width, b = start.y + start.height;
    if (handle === "inside") {
        var nx = clamp(l + dx, box.x, box.x + box.width - start.width);
        var ny = clamp(t + dy, box.y, box.y + box.height - start.height);
        return { x: nx, y: ny, width: start.width, height: start.height };
    }
    if (handle.indexOf("w") >= 0) l += dx;
    if (handle.indexOf("e") >= 0) r += dx;
    if (handle.indexOf("n") >= 0) t += dy;
    if (handle.indexOf("s") >= 0) b += dy;
    l = clamp(l, box.x, box.x + box.width); r = clamp(r, box.x, box.x + box.width);
    t = clamp(t, box.y, box.y + box.height); b = clamp(b, box.y, box.y + box.height);
    var n = rectFrom(l, t, r, b);
    n.width = Math.max(1, n.width); n.height = Math.max(1, n.height);
    return n;
}

// Arrow keys: move by step, or with Shift grow the right and bottom edges.
function nudgeSel(sel, key, step, grow, box) {
    var dx = key === "Left" ? -step : (key === "Right" ? step : 0);
    var dy = key === "Up" ? -step : (key === "Down" ? step : 0);
    return dragSel(sel, grow ? "se" : "inside", dx, dy, box);
}

// The window under a point, for a click without a drag: the focused one
// when it is there, else the smallest one there, on a visible workspace.
function windowAt(windows, workspaces, x, y) {
    var visible = {};
    for (var i = 0; i < (workspaces || []).length; i++) if (workspaces[i].visible) visible[workspaces[i].id] = true;
    var best = null;
    for (var j = 0; j < (windows || []).length; j++) {
        var w = windows[j];
        if (w.state === "minimized" || !w.rect || !w.rect.width || !contains(w.rect, x, y)) continue;
        if (w.workspace && Object.keys(visible).length && !visible[w.workspace]) continue;
        if (w.focused) return w.rect;
        if (!best || w.rect.width * w.rect.height < best.width * best.height) best = w.rect;
    }
    return best;
}

// The display under a point.
function outputAt(outputs, x, y) {
    for (var i = 0; i < outputs.length; i++) if (contains(outputs[i].rect, x, y)) return outputs[i];
    return null;
}

function hideKind(kind) { return kind === "blur" || kind === "pixelate"; }

// The next number for a step marker.
function nextMarker(items) {
    var n = 0;
    for (var i = 0; i < items.length; i++) if (items[i].kind === "marker") n = Math.max(n, items[i].n || 0);
    return n + 1;
}

// ---- Numbered steps that point

// A step marker's radius, in logical pixels, for a thickness 0 to 4.
function markerRadius(size) { return SIZES.marker[clamp(size || 0, 0, 4)]; }

// How far the tip must be from the circle's centre, in radii, for the
// marker to get a tail; closer, it stays the plain circle (a drag that
// short is taken as a click).
var POINTER_MIN = 1.4;

// pointerPath is the outline of a step marker that points: the circle
// (centre cx, cy, radius r) and a tail that leaves it tangentially on
// both sides and narrows to a sharp tip at tx, ty, its sides slightly
// hollow, like a comet. null when the tip is closer than POINTER_MIN
// radii (or not a number): the plain circle.
//
// The tail meets the circle at p1 and p2, at the angle theta on each side
// of the line from the centre to the tip. A straight side from the tip
// would touch the circle at alpha = acos(r / d); the sides start a little
// further forward (theta = 0.85 alpha), along the circle's tangent there,
// and go to the tip as quadratic curves through c1 and c2, which lie on
// those tangents: each side bends in a little and the tail is narrower
// than a cone, at any length. Painted as: move to the tip, curve through
// c1 to p1, the circle's arc from a1 to a2 (increasing angle: around the
// back), curve through c2 to the tip.
function pointerPath(cx, cy, r, tx, ty) {
    var dx = tx - cx, dy = ty - cy, d = Math.sqrt(dx * dx + dy * dy);
    if (!(r > 0) || !(d >= r * POINTER_MIN)) return null;
    var phi = Math.atan2(dy, dx);
    var theta = 0.85 * Math.acos(r / d);
    // The tangent at p1 (or p2) crosses the axis at r / cos(theta) from
    // the centre, before the tip; the control point is about a third of
    // the way there (further gives a thinner, more hollow tail).
    var reach = r / Math.cos(theta);
    var ax = cx + Math.cos(phi) * reach, ay = cy + Math.sin(phi) * reach;
    var side = function (sign) {
        var a = phi + sign * theta;
        var px = cx + Math.cos(a) * r, py = cy + Math.sin(a) * r;
        return { p: [px, py], c: [px + (ax - px) * 0.35, py + (ay - py) * 0.35], a: a };
    };
    var s1 = side(1), s2 = side(-1);
    return { tip: [tx, ty], p1: s1.p, c1: s1.c, p2: s2.p, c2: s2.c, a1: s1.a, a2: s2.a + Math.PI * 2 };
}

// The direction from one point to another in steps of 15 degrees (Shift
// while drawing a line, an arrow or a pointing step), the same length.
function snap(x1, y1, x2, y2) {
    var dx = x2 - x1, dy = y2 - y1, len = Math.sqrt(dx * dx + dy * dy);
    var a = Math.round(Math.atan2(dy, dx) / (Math.PI / 12)) * (Math.PI / 12);
    return [x1 + Math.cos(a) * len, y1 + Math.sin(a) * len];
}

// aimMarker places a step marker while it is dragged: the circle stays
// where the button went down (x0, y0) and the tip follows the pointer;
// with reverse (Ctrl), the tip stays there and the circle follows the
// pointer. snapped (Shift): the direction in steps of 15 degrees. A tip
// too close for a tail leaves the plain circle where the button went
// down. Changes it and returns it.
function aimMarker(it, x0, y0, x, y, reverse, snapped) {
    if (snapped) { var s = snap(x0, y0, x, y); x = s[0]; y = s[1]; }
    var c = reverse ? [x, y] : [x0, y0], t = reverse ? [x0, y0] : [x, y];
    if (!pointerPath(c[0], c[1], markerRadius(it.size), t[0], t[1])) {
        it.x1 = x0; it.y1 = y0;
        delete it.x2; delete it.y2;
        return it;
    }
    it.x1 = c[0]; it.y1 = c[1]; it.x2 = t[0]; it.y2 = t[1];
    return it;
}

// A drawing's bounding box (for the hidden areas and hit tests).
function itemRect(it) {
    if (it.kind === "marker") {
        var mr = markerRadius(it.size), b = { x: it.x1 - mr, y: it.y1 - mr, width: 2 * mr, height: 2 * mr };
        if (it.x2 === undefined) return b;
        var bx0 = Math.min(b.x, it.x2), by0 = Math.min(b.y, it.y2);
        return { x: bx0, y: by0, width: Math.max(b.x + b.width, it.x2) - bx0, height: Math.max(b.y + b.height, it.y2) - by0 };
    }
    if (it.kind === "pen" || it.kind === "highlight") {
        var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
        for (var i = 0; i < it.points.length; i++) {
            x0 = Math.min(x0, it.points[i][0]); y0 = Math.min(y0, it.points[i][1]);
            x1 = Math.max(x1, it.points[i][0]); y1 = Math.max(y1, it.points[i][1]);
        }
        return { x: x0, y: y0, width: x1 - x0, height: y1 - y0 };
    }
    return rectFrom(it.x1, it.y1, it.x2, it.y2);
}

// Adds a point to a freehand stroke unless it is too close to the last.
function addPoint(points, x, y) {
    var last = points[points.length - 1];
    if (last && Math.abs(last[0] - x) < 1 && Math.abs(last[1] - y) < 1) return false;
    points.push([x, y]);
    return true;
}

// A drawing is worth keeping: a shape with some size, a stroke with two
// points, text that is not blank.
function meaningful(it) {
    switch (it.kind) {
    case "text": return String(it.text || "").trim() !== "";
    case "marker": return true;
    case "pen": case "highlight": return it.points.length >= 2;
    default: return Math.abs(it.x2 - it.x1) >= 2 || Math.abs(it.y2 - it.y1) >= 2;
    }
}

// The hidden areas for the daemon (internal/shot Hide).
function hides(items) {
    var out = [];
    for (var i = 0; i < items.length; i++) {
        var it = items[i];
        if (!hideKind(it.kind)) continue;
        var r = rectFrom(it.x1, it.y1, it.x2, it.y2);
        out.push({ kind: it.kind, rect: r });
    }
    return out;
}

function drawn(items) {
    var n = 0;
    for (var i = 0; i < items.length; i++) if (!hideKind(items[i].kind)) n++;
    return n;
}

// The color that reads on top of c (a #rrggbb): black on light colors.
function contrast(c) {
    var s = String(c).replace("#", "");
    if (s.length < 6) return "#ffffff";
    var r = parseInt(s.substr(s.length - 6, 2), 16), g = parseInt(s.substr(s.length - 4, 2), 16), b = parseInt(s.substr(s.length - 2, 2), 16);
    return (0.299 * r + 0.587 * g + 0.114 * b) > 160 ? "#111111" : "#ffffff";
}

// The arrow's head: a triangle at (x2, y2) pointing away from (x1, y1).
function arrowHead(x1, y1, x2, y2, w) {
    var len = Math.max(10, w * 4.2), half = Math.max(5, w * 2.2);
    var dx = x2 - x1, dy = y2 - y1, d = Math.sqrt(dx * dx + dy * dy) || 1;
    var ux = dx / d, uy = dy / d;
    var bx = x2 - ux * len, by = y2 - uy * len;
    return [[x2, y2], [bx - uy * half, by + ux * half], [bx + uy * half, by - ux * half]];
}

function textLines(t) { return String(t || "").split("\n"); }

// paint draws the drawings (not the hidden areas: the shell shows those
// from the frozen frame, the daemon hides them in the image) on a 2D
// context whose coordinates are the layout's logical pixels.
// opts: { font: family name, draft: a drawing in progress or null,
// skip: an item not to draw (the text being edited) }.
function paint(ctx, items, opts) {
    opts = opts || {};
    var list = items.slice();
    if (opts.draft) list.push(opts.draft);
    for (var i = 0; i < list.length; i++) {
        var it = list[i];
        if (it === opts.skip || hideKind(it.kind)) continue;
        paintItem(ctx, it, opts.font || "sans-serif");
    }
}

function paintItem(ctx, it, family) {
    var w = SIZES.stroke[clamp(it.size || 0, 0, 4)];
    ctx.save();
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.strokeStyle = it.color;
    ctx.fillStyle = it.color;
    ctx.lineWidth = w;
    switch (it.kind) {
    case "line":
    case "arrow": {
        var head = it.kind === "arrow" ? arrowHead(it.x1, it.y1, it.x2, it.y2, w) : null;
        ctx.beginPath();
        ctx.moveTo(it.x1, it.y1);
        if (head) {
            // The shaft stops inside the head, so its round cap does not
            // show past the point.
            ctx.lineTo((head[1][0] + head[2][0]) / 2, (head[1][1] + head[2][1]) / 2);
        } else {
            ctx.lineTo(it.x2, it.y2);
        }
        ctx.stroke();
        if (head) {
            ctx.beginPath();
            ctx.moveTo(head[0][0], head[0][1]);
            ctx.lineTo(head[1][0], head[1][1]);
            ctx.lineTo(head[2][0], head[2][1]);
            ctx.closePath();
            ctx.fill();
        }
        break;
    }
    case "rect": {
        var r = rectFrom(it.x1, it.y1, it.x2, it.y2);
        ctx.strokeRect(r.x, r.y, r.width, r.height);
        break;
    }
    case "ellipse": {
        var e = rectFrom(it.x1, it.y1, it.x2, it.y2);
        ctx.beginPath();
        ctx.ellipse(e.x, e.y, Math.max(1, e.width), Math.max(1, e.height));
        ctx.stroke();
        break;
    }
    case "pen":
    case "highlight": {
        if (it.kind === "highlight") {
            ctx.globalAlpha = 0.4;
            ctx.lineWidth = SIZES.highlight[clamp(it.size || 0, 0, 4)];
            ctx.lineCap = "square";
        }
        var p = it.points;
        ctx.beginPath();
        ctx.moveTo(p[0][0], p[0][1]);
        if (p.length === 1) ctx.lineTo(p[0][0] + 0.1, p[0][1]);
        for (var i = 1; i < p.length; i++) ctx.lineTo(p[i][0], p[i][1]);
        ctx.stroke();
        break;
    }
    case "text": {
        var px = SIZES.text[clamp(it.size || 0, 0, 4)];
        ctx.font = "600 " + px + "px \"" + family + "\"";
        ctx.textBaseline = "top";
        ctx.textAlign = "left";
        var lines = textLines(it.text);
        ctx.lineWidth = Math.max(2, px / 7);
        ctx.strokeStyle = contrast(it.color);
        for (var j = 0; j < lines.length; j++) {
            var y = it.y1 + j * px * 1.25;
            ctx.globalAlpha = 0.85;
            ctx.strokeText(lines[j], it.x1, y);
            ctx.globalAlpha = 1;
            ctx.fillText(lines[j], it.x1, y);
        }
        break;
    }
    case "marker": {
        var rad = markerRadius(it.size);
        // The circle and its tail are one filled shape; the ring and the
        // number go on top, the number never turned.
        var tail = it.x2 !== undefined ? pointerPath(it.x1, it.y1, rad, it.x2, it.y2) : null;
        ctx.beginPath();
        if (tail) {
            ctx.moveTo(tail.tip[0], tail.tip[1]);
            ctx.quadraticCurveTo(tail.c1[0], tail.c1[1], tail.p1[0], tail.p1[1]);
            ctx.arc(it.x1, it.y1, rad, tail.a1, tail.a2, false);
            ctx.quadraticCurveTo(tail.c2[0], tail.c2[1], tail.tip[0], tail.tip[1]);
            ctx.closePath();
        } else {
            ctx.arc(it.x1, it.y1, rad, 0, Math.PI * 2, false);
        }
        ctx.fill();
        ctx.beginPath();
        ctx.arc(it.x1, it.y1, rad, 0, Math.PI * 2, false);
        ctx.lineWidth = Math.max(1.5, rad / 8);
        ctx.strokeStyle = contrast(it.color);
        ctx.stroke();
        ctx.fillStyle = contrast(it.color);
        ctx.font = "700 " + Math.round(rad * (it.n >= 10 ? 1.05 : 1.25)) + "px \"" + family + "\"";
        ctx.textAlign = "center";
        ctx.textBaseline = "middle";
        ctx.fillText(String(it.n), it.x1, it.y1 + rad * 0.05);
        break;
    }
    }
    ctx.restore();
}

// ---- Key names for the shortcuts (internal/shortcuts reads the same).

// Qt key codes and modifier flags (Qt::Key, Qt::KeyboardModifier).
var QT = {
    Shift: 0x02000000, Ctrl: 0x04000000, Alt: 0x08000000, Meta: 0x10000000, Keypad: 0x20000000,
    keys: {
        0x01000009: "Print", 0x0100000a: "Print", 0x01000008: "Pause", 0x01000026: "Scroll_Lock",
        0x01000006: "Insert", 0x01000007: "Delete", 0x01000010: "Home", 0x01000011: "End",
        0x01000016: "Page_Up", 0x01000017: "Page_Down", 0x20: "Space", 0x01000004: "Return",
        0x01000005: "Return", 0x01000001: "Tab", 0x01000003: "BackSpace", 0x01000000: "Escape",
        0x01000012: "Left", 0x01000013: "Up", 0x01000014: "Right", 0x01000015: "Down",
        0x2c: "comma", 0x2e: "period", 0x2f: "slash", 0x2d: "minus", 0x3d: "equal", 0x3b: "semicolon",
        0x27: "apostrophe", 0x60: "grave", 0x5b: "bracketleft", 0x5d: "bracketright", 0x5c: "backslash"
    },
    // With Shift held a digit arrives as its symbol (US and ABNT2 keymaps).
    shifted: { 0x21: "1", 0x40: "2", 0x23: "3", 0x24: "4", 0x25: "5", 0x5e: "6", 0xa8: "6", 0x26: "7", 0x2a: "8", 0x28: "9", 0x29: "0" },
    // A keypad key comes as the plain key with Qt's keypad modifier; XKB
    // and the compositors name it KP_ (the window grid binds both names
    // of each key: KP_7 with Num Lock on, KP_Home with it off).
    keypad: {
        0x30: "KP_0", 0x31: "KP_1", 0x32: "KP_2", 0x33: "KP_3", 0x34: "KP_4",
        0x35: "KP_5", 0x36: "KP_6", 0x37: "KP_7", 0x38: "KP_8", 0x39: "KP_9",
        0x01000006: "KP_Insert", 0x01000011: "KP_End", 0x01000015: "KP_Down", 0x01000017: "KP_Next",
        0x01000012: "KP_Left", 0x0100000b: "KP_Begin", 0x01000014: "KP_Right", 0x01000010: "KP_Home",
        0x01000013: "KP_Up", 0x01000016: "KP_Prior", 0x01000007: "KP_Delete", 0x01000005: "KP_Enter",
        0x01000004: "KP_Enter", 0x2b: "KP_Add", 0x2d: "KP_Subtract", 0x2a: "KP_Multiply", 0x2f: "KP_Divide",
        0x2e: "KP_Decimal", 0x2c: "KP_Separator"
    },
    modifierKeys: [0x01000020, 0x01000021, 0x01000022, 0x01000023, 0x01000053, 0x01000054, 0x01001103, 0x01000024]
};

// comboFromKey turns a key press into "Super+Shift+S"; "" for a
// modifier pressed alone or a key a shortcut cannot use.
function comboFromKey(key, modifiers) {
    if (QT.modifierKeys.indexOf(key) >= 0) return "";
    var name = "";
    if ((modifiers & QT.Keypad) && QT.keypad[key]) name = QT.keypad[key];
    else if (key >= 0x41 && key <= 0x5a) name = String.fromCharCode(key);
    else if (key >= 0x30 && key <= 0x39) name = String.fromCharCode(key);
    else if (key >= 0x01000030 && key <= 0x01000047) name = "F" + (key - 0x01000030 + 1);
    else if (QT.keys[key]) name = QT.keys[key];
    else if ((modifiers & QT.Shift) && QT.shifted[key]) name = QT.shifted[key];
    if (!name) return "";
    var mods = [];
    if (modifiers & QT.Meta) mods.push("Super");
    if (modifiers & QT.Ctrl) mods.push("Ctrl");
    if (modifiers & QT.Alt) mods.push("Alt");
    if (modifiers & QT.Shift) mods.push("Shift");
    return mods.concat([name]).join("+");
}

// How people read a combination: the same words, Print as on the key.
function comboLabel(keys) {
    return String(keys || "").replace(/KP_Prior/g, "Keypad Page Up").replace(/KP_Next/g, "Keypad Page Down")
        .replace(/KP_Add/g, "Keypad +").replace(/KP_Subtract/g, "Keypad -").replace(/KP_Multiply/g, "Keypad *")
        .replace(/KP_Divide/g, "Keypad /").replace(/KP_/g, "Keypad ").replace(/Page_Up/g, "Page Up").replace(/Page_Down/g, "Page Down").replace(/Scroll_Lock/g, "Scroll Lock");
}

// folderActions is the saved screenshot's notification button: plain
// data (Notifs.qml keeps no functions or objects in its models), run by
// Notifs.invoke as a program and its arguments.
function folderActions(folder, label) {
    if (!folder) return [];
    return [{ id: "folder", text: String(label), page: "", run: ["xdg-open", String(folder)] }];
}
