"""Helpers of the window lab (lab/windows): sway's IPC, screenshots, a
virtual pointer and the test windows (wlprobe and the toolkit probes).

Every test window draws squares of 32 logical pixels whose color says
which square it is (5+3*column, 5+3*row, mark), counted from the origin its
pointer events are measured from. A screenshot then says which point of
the window is drawn at a place of the screen, and the window prints the
point the compositor says the pointer is at: pointer_error() compares
them. Standard library only."""
import json, os, subprocess, threading, time

BLOCK = 32
HERE = os.path.dirname(os.path.abspath(__file__))


def msg(*args):
    """swaymsg -t ... (parsed) or a command."""
    r = subprocess.run(["swaymsg", "-r", *args], capture_output=True, text=True)
    try:
        return json.loads(r.stdout)
    except ValueError:
        return []


def cmd(s):
    return msg("--", s)


def outputs():
    return {o["name"]: o for o in msg("-t", "get_outputs") if o.get("active")}


def layout():
    os_ = outputs().values()
    return (max(o["rect"]["x"] + o["rect"]["width"] for o in os_),
            max(o["rect"]["y"] + o["rect"]["height"] for o in os_))


def windows():
    """Every window of sway's tree, with its workspace's name as "ws"."""
    out = []

    def walk(n, ws):
        if n.get("type") == "workspace":
            ws = n
        if n.get("pid") and n.get("type") in ("con", "floating_con") and not n.get("nodes"):
            n["ws"] = ws["name"] if ws else ""
            n["ws_rect"] = ws["rect"] if ws else None
            n["output"] = ws.get("output", "") if ws else ""
            out.append(n)
        for c in n.get("nodes", []) + n.get("floating_nodes", []):
            walk(c, ws)
    walk(msg("-t", "get_tree"), None)
    return out


def find(title=None, **want):
    for w in windows():
        if title is not None and title != w.get("name"):
            continue
        if all(w.get(k) == v for k, v in want.items()):
            return w
    return None


def wait(fn, timeout=6.0, step=0.1):
    end = time.time() + timeout
    while True:
        v = fn()
        if v or time.time() > end:
            return v
        time.sleep(step)


def content(w):
    """The rectangle sway gives the client, in the layout: x y w h."""
    r, c = w["rect"], w["window_rect"]
    return (r["x"] + c["x"], r["y"] + c["y"], c["width"], c["height"])


def frame(w):
    """The whole frame, title bar included: x y w h."""
    r, d = w["rect"], w["deco_rect"]
    t = d["height"] if w["border"] == "normal" else 0
    return (r["x"], r["y"] - t, r["width"], r["height"] + t)


def output_at(x, y):
    for o in outputs().values():
        r = o["rect"]
        if r["x"] <= x < r["x"] + r["width"] and r["y"] <= y < r["y"] + r["height"]:
            return o
    return None


class Shot:
    """A screenshot of one output; px(x, y) takes layout coordinates."""

    def __init__(self, out):
        self.o = out
        b = subprocess.run(["grim", "-o", out["name"], "-t", "ppm", "-"], capture_output=True, check=True).stdout
        parts = b.split(b"\n", 3)
        self.w, self.h = map(int, parts[1].split())
        self.data = parts[3]
        self.scale = out["scale"]

    def raw(self, px, py):
        if not (0 <= px < self.w and 0 <= py < self.h):
            return None
        i = 3 * (py * self.w + px)
        return tuple(self.data[i:i + 3])

    def px(self, x, y):
        return self.raw(int((x - self.o["rect"]["x"]) * self.scale), int((y - self.o["rect"]["y"]) * self.scale))

    def save(self, path):
        with open(path, "wb") as f:
            f.write(b"P6\n%d %d\n255\n" % (self.w, self.h) + self.data)


# The blue of the pattern: no wallpaper or theme color is this blue.
MARK, TITLE_MARK = 231, 199


def square(c, mark=MARK):
    """The pattern square (column, row) of a color, or None."""
    if c is None or abs(c[2] - mark) > 2:
        return None
    col, row = (c[0] - 5) / 3, (c[1] - 5) / 3
    if abs(col - round(col)) > 0.34 or abs(row - round(row)) > 0.34 or col < -0.4 or row < -0.4:
        return None
    return round(col), round(row)


class Pointer:
    """The virtual pointer of lab/screenshot/input, kept open."""

    def __init__(self, tool="/tmp/vinput"):
        w, h = layout()
        self.p = subprocess.Popen([tool, str(w), str(h)], stdin=subprocess.PIPE, text=True, stderr=subprocess.DEVNULL)
        time.sleep(0.8)

    def do(self, *lines, settle=0.25):
        for l in lines:
            self.p.stdin.write(l + "\n")
        self.p.stdin.flush()
        time.sleep(settle)

    def move(self, x, y):
        self.do(f"move {int(x)} {int(y)}")

    def click(self, x, y):
        self.do(f"click {int(x)} {int(y)}", settle=0.4)

    def close(self):
        try:
            self.p.stdin.close()
            self.p.wait(3)
        except Exception:
            self.p.kill()


class App:
    """A test window that prints JSON events."""

    def __init__(self, argv, env=None, log=None):
        self.events, self.err = [], []
        e = dict(os.environ, **(env or {}))
        self.p = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=open(log or os.devnull, "w"), text=True, env=e, bufsize=1)
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        for line in self.p.stdout:
            try:
                self.events.append(json.loads(line))
            except ValueError:
                pass

    def tell(self, line, settle=0.4):
        self.p.stdin.write(line + "\n")
        self.p.stdin.flush()
        time.sleep(settle)

    def last(self, ev, **want):
        for e in reversed(self.events):
            if e.get("ev") == ev and all(e.get(k) == v for k, v in want.items()):
                return e
        return None

    def close(self):
        self.p.terminate()
        try:
            self.p.wait(3)
        except Exception:
            self.p.kill()
            self.p.wait()


def park(out):
    """A place for the pointer on another output, or in a corner."""
    for o in outputs().values():
        if o["name"] != out["name"]:
            return o["rect"]["x"] + 2, o["rect"]["y"] + o["rect"]["height"] - 2
    return out["rect"]["x"] + 2, out["rect"]["y"] + out["rect"]["height"] - 2


def pointer_error(app, ptr, con_id, on=None):
    """The largest difference, in logical pixels, between the point of the
    window drawn under the pointer and the point the compositor reported,
    (dx, dy), over the pattern's edges crossed by one row and one column of
    the window; with the number of edges seen. None when the pattern is
    not on screen."""
    w = next((x for x in windows() if x["id"] == con_id), None)
    if not w:
        return None
    x, y, cw, ch = content(w)
    cx, cy = x + cw // 2 + 3, y + ch // 2 + 3
    out = output_at(cx, cy)
    if not out:
        return None
    # Focus it (no dimming), and learn where the compositor thinks the
    # surface's origin is.
    cmd(f"[con_id={con_id}] focus")
    origin = None
    for (px, py) in ((cx - 5, cy - 5), (cx, cy)):
        n = len(app.events)
        ptr.move(px, py)
        wait(lambda: len(app.events) > n, 1.5)
    e = app.last("motion")
    if not e or (on and e.get("on") not in (None, on)):
        return None
    origin = (cx - e["x"], cy - e["y"])
    # Out of the picture: a software cursor is part of the screenshot.
    ptr.move(*park(out))
    shot = Shot(out)
    s = shot.scale
    ox, oy = out["rect"]["x"], out["rect"]["y"]

    def edges(vertical):
        # Walk the middle column (or row): the screen position of each
        # change of square.
        res, last, lastp = [], None, None
        span = range(int((y - oy) * s), int((y + ch - oy) * s)) if vertical else range(int((x - ox) * s), int((x + cw - ox) * s))
        fixed = int(((cx - ox) if vertical else (cy - oy)) * s)
        for p in span:
            q = square(shot.raw(fixed, p) if vertical else shot.raw(p, fixed))
            if q is None:
                continue
            k = q[1] if vertical else q[0]
            if last is not None and k == last + 1 and p - lastp <= 3 * s:
                res.append(((lastp + p) / 2 + 0.5, k * BLOCK))
            last, lastp = k, p
        return res
    errs = {}
    for name, vertical, o, base in (("dx", False, origin[0], ox), ("dy", True, origin[1], oy)):
        worst, n = 0.0, 0
        for pos, local in edges(vertical):
            n += 1
            d = (pos / s + base) - o - local
            if abs(d) > abs(worst):
                worst = d
        errs[name] = round(worst, 2)
        errs["n" + name] = n
    errs["ptr"] = (e["x"], e["y"])
    return errs if errs["ndx"] + errs["ndy"] else None
