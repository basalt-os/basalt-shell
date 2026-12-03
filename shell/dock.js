// Pure functions of the dock (shell/Dock.qml): which displays show it,
// how big its icons are, where it is on the screen, whether a window
// overlaps it (auto hide), and where a dragged pin lands. No QML or
// Quickshell types here, so the same file runs in the shell (imported as
// a JavaScript resource) and in the unit tests (shell/tests, Node).

// showOn: the screens (connector names) that get a dock. display is the
// one the person chose ("" for every display); when it is not connected
// the first screen gets the dock, so it is never lost.
function showOn(screens, display) {
    const list = Array.from(screens || []);
    if (!display) return list;
    if (list.indexOf(display) >= 0) return [display];
    return list.length > 0 ? [list[0]] : [];
}

// fit: the size of the icons and cells for count cells (the icons and
// the applications button) along avail logical pixels. The person's icon
// size, smaller when they do not fit, never under 20 px. pad is the room
// around an icon (its running indicator lives there).
function fit(count, iconSize, avail) {
    const want = Math.max(20, Math.round(iconSize || 48));
    const padOf = icon => Math.max(4, Math.round(icon * 0.16));
    const strip = 4; // padding of the strip itself, at each end
    const need = icon => count * (icon + 2 * padOf(icon)) + 2 * strip;
    let icon = want;
    if (count > 0 && avail > 0 && need(icon) > avail) {
        // cell = icon * 1.32 (pad 0.16 on each side): solve for the icon.
        icon = Math.max(20, Math.floor(((avail - 2 * strip) / count) / 1.32));
        while (icon > 20 && need(icon) > avail) icon--;
    }
    const pad = padOf(icon);
    return { icon: icon, pad: pad, cell: icon + 2 * pad, strip: strip, length: count * (icon + 2 * pad) + 2 * strip };
}

// rect: where the dock's strip is in the global layout (logical pixels)
// when shown, for an output rectangle out ({x, y, width, height}). length
// is along the edge, thick across it, margin the gap to the screen edge;
// reserved says what the panel takes at each edge ({top, bottom}), since
// the dock sits inside what is left.
function rect(position, out, length, thick, margin, reserved) {
    const r = reserved || { top: 0, bottom: 0 };
    const top = out.y + (r.top || 0);
    const h = Math.max(0, out.height - (r.top || 0) - (r.bottom || 0));
    if (position === "left" || position === "right") {
        const x = position === "left" ? out.x + margin : out.x + out.width - margin - thick;
        return { x: x, y: top + (h - length) / 2, width: thick, height: length };
    }
    return { x: out.x + (out.width - length) / 2, y: top + h - margin - thick, width: length, height: thick };
}

function intersects(a, b) {
    return a.width > 0 && a.height > 0 && b.width > 0 && b.height > 0 &&
        a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
}

// overlaps: a window shown on one of the workspaces (ids) overlaps r.
// Minimized windows and windows without a known size do not count.
function overlaps(r, windows, workspaces) {
    const shown = Array.from(workspaces || []);
    for (const w of windows || []) {
        if (!w || w.state === "minimized" || shown.indexOf(w.workspace) < 0) continue;
        const wr = w.rect || {};
        if (intersects(r, { x: wr.x || 0, y: wr.y || 0, width: wr.width || 0, height: wr.height || 0 })) return true;
    }
    return false;
}

// hidden: an auto-hiding dock hides while a window overlaps it, unless
// the pointer is on it, its menu is open, it has the keyboard, or a pin
// is being dragged. The other modes never hide.
function hidden(mode, s) {
    if (mode !== "autohide") return false;
    return !!s.overlap && !s.hovered && !s.menu && !s.keyboard && !s.dragging;
}

// dropIndex: where a pin dragged from index from by delta logical pixels
// (along the dock) lands among count pins of cell pixels each.
function dropIndex(from, delta, cell, count) {
    if (count <= 0 || cell <= 0) return 0;
    const to = from + Math.round(delta / cell);
    return Math.max(0, Math.min(count - 1, to));
}

// dots: the running indicators under an icon: one per window, at most
// three.
function dots(windows) {
    return Math.min(3, Math.max(0, windows || 0));
}

// split: the pinned items, then the others (running apps not pinned).
function split(items) {
    const list = Array.from(items || []);
    return { pinned: list.filter(i => i.pinned), running: list.filter(i => !i.pinned) };
}
