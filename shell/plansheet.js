// Pure functions of the confirmation sheet's list of steps (ConfirmSheet.qml):
// whether the person has seen every step (Confirm stays disarmed until
// then) and how many steps are below what shows. No QML types here, so the
// same file runs in the shell and in the unit tests (shell/tests, Node).

// atEnd: the list shows its last line (it fits, or it is scrolled to the
// end; one pixel of slack for fractional sizes).
function atEnd(contentY, height, contentHeight) {
    return contentHeight <= height + 1 || contentY + height >= contentHeight - 1;
}

// hiddenBelow: how many whole rows are below the visible part of a list of
// n rows of the same height.
function hiddenBelow(contentY, height, contentHeight, n) {
    if (n <= 0 || contentHeight <= 0) return 0;
    const row = contentHeight / n;
    const below = contentHeight - (contentY + height);
    if (below <= 1) return 0;
    return Math.min(n, Math.ceil((below - 1) / row));
}

// seenAll: true once the list was shown to its end at least once for this
// request (it stays true when the person scrolls back up).
function seenAll(wasSeen, contentY, height, contentHeight) {
    return wasSeen || atEnd(contentY, height, contentHeight);
}

// scrollBy: the list's new position after a key (Up, Down, PageUp,
// PageDown, Home, End), within its bounds.
function scrollBy(key, contentY, height, contentHeight, row) {
    const max = Math.max(0, contentHeight - height);
    let y = contentY;
    switch (key) {
    case "up": y -= row; break;
    case "down": y += row; break;
    case "pageup": y -= Math.max(row, height - row); break;
    case "pagedown": y += Math.max(row, height - row); break;
    case "home": y = 0; break;
    case "end": y = max; break;
    }
    return Math.max(0, Math.min(max, y));
}

// hiddenRows: how many rows ({y, h}, in the list's coordinates) end below
// the visible part's bottom (contentY + height): rows of any height.
function hiddenRows(rows, bottom) {
    let n = 0;
    for (const r of rows || []) {
        if (r.y + r.h > bottom + 1) n++;
    }
    return n;
}
