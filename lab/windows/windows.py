#!/usr/bin/env python3
"""Checks of the window lab, in a running session (run.sh, ci.sh): sway or
SwayFX with two outputs, the daemon, and the shell UI when there is one.

  a. The pointer: in every kind of window, in every state, on both outputs,
     the point of the window drawn under the pointer is the point its
     application is told, within one pixel.
  b. The places: after maximize, snap and grid no part of a window, as
     reported and as drawn, is outside the work area, and the application
     has the size sway's rectangle says (one that answers with a smaller
     size of its own is centered in it).
  c. The requests: an application's own maximize, minimize and window menu
     change the shell's state, and it is told (SwayFX with Basalt OS's
     patches; skipped elsewhere).
  d. Dialogs: they keep the size they ask for, open over their window, are
     never placed by the shell, stay above their window, and can be resized
     from outside their edges (the last three as c).
  e. The pointer stays: the shell focusing a window on the other output
     (a click on the dock or a notification) and that window closing leave
     the pointer where it is (the shipped config's mouse_warping none;
     lab/pointer has the whole shell's clicks).
  f. Restored where it was: a window minimized on the second output, while
     that output shows another workspace and the focus is on the first,
     comes back from the panel's window list (a click on its entry when
     the shell UI runs) to its own workspace and output, at its place.

  windows.py [PART...]      (default: a b c d e f)
  QUICK=1 windows.py ...    fewer kinds of window, states and dialogs

Exit status 1 when a check fails."""
import json, os, socket, subprocess, sys, time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from wl import (TITLE_MARK, App, Pointer, Shot, cmd, content, find, frame, msg, output_at, outputs,
                park, pointer_error, square, wait, windows)

PROBE = os.environ.get("WLPROBE", "/tmp/wlprobe")
passed = failed = skipped = 0


def check(ok, what):
    global passed, failed
    if ok:
        passed += 1
    else:
        failed += 1
    print(("ok    " if ok else "FAIL  ") + what, flush=True)
    return ok


def skip(what):
    global skipped
    skipped += 1
    print("skip  " + what, flush=True)


class Daemon:
    """What the shell's keys do: through the shell UI when it runs, else
    with the UI's role (a lab session: BASALT_SHELL_UI_CHECK=insecure)."""

    def __init__(self):
        self.n = 0
        self.s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.s.settimeout(20)
        self.s.connect(os.environ["BASALT_SHELL_SOCKET"])
        self.f = self.s.makefile("r")
        self.ui = not self.call("hello", {"role": "ui", "client": "lab"})["ok"]
        if self.ui:
            self.call("hello", {"role": "agent", "client": "lab"})

    def call(self, op, args):
        self.n += 1
        self.s.sendall((json.dumps({"id": self.n, "op": op, "args": args}) + "\n").encode())
        while True:
            line = self.f.readline()
            if not line:
                raise SystemExit("the daemon closed the connection")
            m = json.loads(line)
            if m.get("id") == self.n:
                return {"ok": bool(m.get("ok")), "result": m.get("result"), "error": m.get("error")}

    def state(self, con_id, state, cells=None):
        """window.set_state; returns whether the daemon took it."""
        if not self.ui:
            args = {"window": str(con_id), "state": state}
            if cells:
                args["cells"] = cells
            r = self.call("execute", {"calls": [{"action": "window.set_state", "args": args}]})
            time.sleep(0.7)
            return r["ok"]
        cmd(f"[con_id={con_id}] focus")
        time.sleep(0.3)
        if state == "grid":
            col, row = (int(x) for x in cells.split(",")[:2])
            argv = ["grid", str((2 - row) * 3 + col + 1)]
        elif state == "normal":
            argv = ["window", "normal"]
        else:
            argv = ["window", {"maximized": "maximize", "minimized": "minimize"}.get(state, state)]
        subprocess.run(["basalt-shell-ui", "ipc", "call", "shell", *argv], capture_output=True)
        time.sleep(0.9)
        if state == "grid":
            subprocess.run(["basalt-shell-ui", "ipc", "call", "shell", "grid", "end"], capture_output=True)
            cmd("mode default")
        return True

    def window(self, con_id):
        for w in self.call("desktop", {})["result"]["windows"]:
            if w["id"] == str(con_id):
                return w
        return {}


def open_probe(*args, **kw):
    a = App([PROBE, *args], **kw)
    if not wait(lambda: find(title="wlprobe main"), 10):
        raise SystemExit("the test window did not open")
    time.sleep(0.8)
    a.id = find(title="wlprobe main")["id"]
    return a


def get(con_id):
    return next((w for w in windows() if w["id"] == con_id), None)


# The last three answer the shell's size with one of their own.
KINDS = {
    "server bar": ["-kind", "server"],
    "own bar, shadow": ["-kind", "client"],
    "own bar, subsurface": ["-kind", "subtitle"],
    "no decoration": ["-kind", "plain"],
    "keeps its size": ["-kind", "server", "-stubborn"],
    "whole cells": ["-kind", "subtitle", "-inc-w", "17", "-inc-h", "37"],
    "at most 900x600": ["-kind", "client", "-max-w", "900", "-max-h", "600"],
}


def work_area(out):
    """Output minus the panel and an always shown dock, as the shell has it:
    sway's workspace grown back by the gap."""
    gap = int(os.environ.get("GAP", "6"))
    ws = next(w for w in msg("-t", "get_workspaces") if w["output"] == out["name"] and w["visible"])
    r, o = ws["rect"], out["rect"]
    x0, y0 = max(r["x"] - gap, o["x"]), max(r["y"] - gap, o["y"])
    x1 = min(r["x"] + r["width"] + gap, o["x"] + o["width"])
    y1 = min(r["y"] + r["height"] + gap, o["y"] + o["height"])
    return x0, y0, x1, y1


def drawn_outside(w, ptr):
    """Whether the window's pattern shows just outside its frame."""
    x, y, fw, fh = frame(w)
    out = output_at(x + fw // 2, y + fh // 2)
    ptr.move(*park(out))
    s = Shot(out)
    hits = []
    for i in range(1, 10):
        for d in (2, 6, 12, 20):
            for px, py in ((x + fw * i // 10, y + fh + d), (x + fw + d, y + fh * i // 10)):
                c = s.px(px, py)
                if c and (square(c) or square(c, TITLE_MARK)):
                    hits.append((px, py))
    return hits


def to_output(a, name):
    ws = next(w["name"] for w in msg("-t", "get_workspaces") if w["output"] == name and w["visible"])
    cmd(f"[con_id={a.id}] move container to workspace {ws}")
    r = outputs()[name]["rect"]
    cmd(f"[con_id={a.id}] focus")
    cmd(f"[con_id={a.id}] move absolute position {r['x'] + 160} {r['y'] + 120}")
    time.sleep(0.7)


STATES = [("as opened", None, None), ("maximized", "maximized", None), ("snapped left", "left", None),
          ("snapped right", "right", None), ("grid 2,2", "grid", "2,2"), ("restored", "normal", None)]

DIALOGS = [("server", 625, 544), ("client", 420, 300), ("subtitle", 500, 360), ("server", 180, 90)]

if os.environ.get("QUICK"):
    KINDS = {k: KINDS[k] for k in ("server bar", "own bar, subsurface", "keeps its size", "whole cells")}
    STATES = [s for s in STATES if s[0] in ("as opened", "maximized", "grid 2,2")]
    DIALOGS = DIALOGS[2:]


def part_ab(daemon, ptr, a, b):
    for kind, args in KINDS.items():
        app = open_probe(*args)
        for name in sorted(outputs()):
            out = outputs()[name]
            to_output(app, name)
            for label, state, cells in STATES:
                if state:
                    daemon.state(app.id, state, cells)
                w = get(app.id)
                where = f"{kind}, {label}, {name} at {out['scale']}"
                if a:
                    e = pointer_error(app, ptr, app.id)
                    check(e is not None and abs(e["dx"]) <= 1 and abs(e["dy"]) <= 1,
                          f"pointer: {where}: " + (f"off by {e['dx']}, {e['dy']} px ({e['ndx'] + e['ndy']} edges)" if e else "no pattern or no pointer event"))
                if b and state not in (None, "normal"):
                    x0, y0, x1, y1 = work_area(out)
                    fx, fy, fw, fh = frame(w)
                    check(fx >= x0 - 1 and fy >= y0 - 1 and fx + fw <= x1 + 1 and fy + fh <= y1 + 1,
                          f"place: {where}: {fx},{fy} {fw}x{fh} in {x0},{y0} {x1 - x0}x{y1 - y0}")
                    c = app.last("commit", win="main")
                    cw, ch = content(w)[2:]
                    own = any(x in args for x in ("-inc-w", "-max-w"))
                    # One that keeps its size in a smaller place is cut off
                    # there (the "drawn" check).
                    if "-stubborn" not in args:
                        check((c["w"] <= cw and c["h"] <= ch) if own else (c["w"], c["h"]) == (cw, ch),
                              f"size: {where}: sway {cw}x{ch}, the application {c['w']}x{c['h']}")
                    hits = drawn_outside(w, ptr)
                    check(not hits, f"drawn: {where}: nothing outside the frame" + (f", but at {hits[:3]}" if hits else ""))
        app.close()
        time.sleep(0.5)


def patched():
    """SwayFX with Basalt OS's window requests."""
    r = cmd("client_window_requests enable")
    return bool(r and r[0].get("success"))


def part_c(daemon, ptr):
    app = open_probe("-kind", "client")
    to_output(app, sorted(outputs())[0])
    before = frame(get(app.id))
    caps = app.last("capabilities", win="main")
    check(caps and set(caps["caps"]) >= {"maximize", "minimize", "window_menu"}, f"request: wm_capabilities {caps and caps['caps']}")
    st = lambda: daemon.window(app.id).get("state", "")
    states = lambda: (app.last("configure", win="main") or {}).get("states", [])
    app.tell("main maximize")
    check(wait(lambda: st() == "maximized"), f"request: set_maximized, the shell says {st()!r}")
    check(wait(lambda: "maximized" in states()), f"request: the application is told {states()}")
    x0, y0, x1, y1 = work_area(output_at(before[0], before[1]))
    check(wait(lambda: frame(get(app.id)) == (x0, y0, x1 - x0, y1 - y0)), f"request: maximized at {frame(get(app.id))}")
    app.tell("main unmaximize")
    check(wait(lambda: st() == ""), f"request: unset_maximized, the shell says {st()!r}")
    check(wait(lambda: "maximized" not in states()), f"request: the application is told {states()}")
    check(wait(lambda: frame(get(app.id)) == before), f"request: back at {frame(get(app.id))}, was {before}")
    # Maximized by the shell: the application learns it too.
    daemon.state(app.id, "maximized")
    check(wait(lambda: "maximized" in states()), f"shell maximize: the application is told {states()}")
    daemon.state(app.id, "left")
    check(wait(lambda: "maximized" not in states()), f"then snapped: the application is told {states()}")
    daemon.state(app.id, "normal")
    # A window that did not have the keyboard does not take it.
    other = App([PROBE, "-app-id", "other"])
    time.sleep(1.2)
    focused = lambda: next((w["id"] for w in windows() if w["focused"]), None)
    f = focused()
    app.tell("main maximize", settle=1)
    check(f is not None and f != app.id and focused() == f, "request: a background window's request does not take the keyboard")
    app.tell("main unmaximize", settle=1)
    other.close()
    time.sleep(0.5)
    # The window menu: only after a click, at the place asked for.
    if daemon.ui:
        menu = lambda: subprocess.run(["basalt-shell-ui", "ipc", "call", "shell", "windowMenuRect"], capture_output=True, text=True).stdout.strip()
        cmd(f"[con_id={app.id}] focus")
        app.tell("main menu 60 70", settle=1)
        check(menu() == "", f"menu: refused without a click ({menu()!r})")
        x, y, _, _ = content(get(app.id))
        ptr.click(x + 50, y + 60)
        app.tell("main menu 60 70", settle=1)
        # 60,70 of the surface, which has a 20 px shadow margin.
        wx, wy = x + 40, y + 50
        check(wait(lambda: menu().split(" ")[:2] == [str(wx), str(wy)], 3), f"menu: at {menu()!r}, asked for {wx},{wy}")
        subprocess.run(["basalt-shell-ui", "ipc", "call", "shell", "close"], capture_output=True)
        time.sleep(0.5)
    app.tell("main minimize")
    check(wait(lambda: st() == "minimized"), f"request: set_minimized, the shell says {st()!r}")
    app.close()
    time.sleep(0.5)


def edge_drag(ptr, con_id, off):
    """How much wider a drag of the right edge makes a window, starting off
    pixels outside of it."""
    x, y, w, h = frame(get(con_id))
    gx, gy = x + w + off, y + h // 2
    ptr.do(f"move {gx + 40} {gy}", f"move {gx} {gy}", "down", f"move {gx + 20} {gy}", f"move {gx + 40} {gy}", "up", settle=0.6)
    time.sleep(0.4)
    return frame(get(con_id))[2] - w


def part_d(daemon, ptr, fx):
    app = open_probe("-kind", "client", "-w", "900", "-h", "640")
    count = 0
    for name in sorted(outputs()):
        to_output(app, name)
        for dkind, w, h in DIALOGS:
            t = f"dialog {dkind} {w}x{h}, {name}"
            count += 1
            dlg = f"dlg{count}"
            app.tell(f"main dialog {dlg} {w} {h} {dkind}", settle=1.2)
            # The shell looks at new windows in their first seconds.
            time.sleep(2.2)
            d = find(title="wlprobe " + dlg)
            if not check(d is not None, f"{t}: opened"):
                continue
            check(content(d)[2:] == (w, h), f"{t}: sway gives it {content(d)[2]}x{content(d)[3]}")
            sizes = {(e["w"], e["h"]) for e in app.events if e["ev"] == "configure" and e["win"] == dlg}
            check(sizes <= {(0, 0), (w, h)}, f"{t}: configured with {sorted(sizes)}")
            ev = (app.last("configure", win=dlg) or {}).get("states", [])
            check(not [s for s in ev if s != "activated"], f"{t}: states {ev}")
            # The client resizes itself, as a Java dialog that packs again.
            app.tell(f"{dlg} size {w + 60} {h + 40}", settle=0.8)
            check(content(get(d["id"]))[2:] == (w + 60, h + 40), f"{t}: resized itself to {content(get(d['id']))[2:]}")
            if fx:
                m = frame(get(app.id))
                f0 = frame(d)
                dx, dy = f0[0] + f0[2] / 2 - m[0] - m[2] / 2, f0[1] + f0[3] / 2 - m[1] - m[3] / 2
                check(abs(dx) <= 1 and abs(dy) <= 1, f"{t}: centered on its window, off by {dx}, {dy}")
                for st, cells in (("maximized", None), ("left", None), ("grid", "0,0")):
                    before = frame(get(d["id"]))
                    daemon.state(d["id"], st, cells)
                    check(frame(get(d["id"])) == before, f"{t}: the shell does not place it ({st})")
                cmd(f"[con_id={app.id}] focus")
                time.sleep(0.4)
                x, y, dw, dh = content(get(d["id"]))
                n = len(app.events)
                ptr.move(x + dw // 2, y + dh // 2)
                ptr.move(x + dw // 2 + 4, y + dh // 2)
                on = (app.last("motion") or {}).get("on", "")
                check(on.startswith(dlg + "/"), f"{t}: above its window when that has the keyboard (pointer on {on})")
                cmd(f"[con_id={d['id']}] focus")
                time.sleep(0.3)
                for off in (2, 6):
                    got = edge_drag(ptr, d["id"], off)
                    check(got >= 30, f"{t}: resized from {off} px outside its edge (by {got})")
            app.tell(dlg + " close", settle=0.6)
    app.close()


def where():
    """Where the pointer is in the layout, (x, y), from lab/pointer/where."""
    r = subprocess.run([os.environ.get("WHERE", "/tmp/where")], capture_output=True, text=True)
    f = r.stdout.split()
    if r.returncode or len(f) != 3:
        return None
    o = outputs()[f[0]]["rect"]
    return o["x"] + float(f[1]), o["y"] + float(f[2])


def part_e(daemon, ptr):
    first, second = sorted(outputs().values(), key=lambda o: o["rect"]["x"])[:2]
    apps = []

    def opened(app_id):
        a = App([PROBE, "-kind", "server", "-app-id", app_id])
        apps.append(a)
        w = wait(lambda: find(app_id=app_id), 10)
        if not w:
            raise SystemExit("the test window did not open")
        time.sleep(0.8)
        a.id = w["id"]
        return a
    try:
        a = opened("lab-stay-a")
        to_output(a, first["name"])
        b = opened("lab-stay-b")
        to_output(b, second["name"])
        cmd(f"[con_id={a.id}] focus")
        r = first["rect"]
        x, y = r["x"] + 40, r["y"] + r["height"] - 160
        ptr.move(x, y)

        def stays(what):
            p = wait(where, 3)
            check(p is not None and abs(p[0] - x) <= 1 and abs(p[1] - y) <= 1,
                  f"{what}: the pointer stays at {x},{y} (now {p})")
        stays("the probe reads it")
        # What a click on the dock's icon or a notification does: the
        # daemon's window.focus (with the shell UI running, the lab is not
        # the UI, so the command the daemon sends for it).
        if daemon.ui:
            cmd(f"[con_id={b.id}] focus")
        else:
            daemon.call("execute", {"calls": [{"action": "window.focus", "args": {"window": str(b.id)}}]})
        time.sleep(0.7)
        check(bool(wait(lambda: (get(b.id) or {}).get("focused"), 3)), f"the shell focused the window on {second['name']}")
        stays("the shell focused a window on the other output")
        b.close()
        apps.remove(b)
        wait(lambda: get(b.id) is None, 5)
        time.sleep(0.5)
        stays("the focused window on the other output closed")
    finally:
        for a in apps:
            a.close()


def ui_call(*argv):
    return subprocess.run(["basalt-shell-ui", "ipc", "call", "shell", *argv], capture_output=True, text=True).stdout.strip()


def part_f(daemon, ptr):
    first, second = sorted(outputs().values(), key=lambda o: o["rect"]["x"])[:2]
    apps = []

    def opened(app_id):
        a = App([PROBE, "-kind", "server", "-app-id", app_id])
        apps.append(a)
        w = wait(lambda: find(app_id=app_id), 10)
        if not w:
            raise SystemExit("the test window did not open")
        time.sleep(0.8)
        a.id = w["id"]
        return a
    try:
        a = opened("lab-home-a")
        to_output(a, second["name"])
        # A second window keeps the workspace open while a is minimized.
        b = opened("lab-home-b")
        to_output(b, second["name"])
        cmd(f"[con_id={b.id}] move position {second['rect']['x'] + 600} {second['rect']['y'] + 300}")
        time.sleep(0.5)
        home = get(a.id)
        before, ws = frame(home), home["ws"]
        check(home["output"] == second["name"], f"restore: the window opened on {second['name']} ({home['output']})")
        check(daemon.state(a.id, "minimized") and wait(lambda: daemon.window(a.id).get("state") == "minimized"),
              f"restore: minimized ({daemon.window(a.id).get('state')!r})")
        # The second output moves on to another workspace and the focus
        # goes to the first output.
        # A new name each run: a rerun must not find it shown already.
        elsewhere = f"lab-elsewhere-{os.getpid()}"
        cmd(f"focus output {second['name']}")
        cmd(f"workspace {elsewhere}")
        cmd(f"focus output {first['name']}")
        time.sleep(0.5)
        shown = next((w["name"] for w in msg("-t", "get_workspaces") if w["output"] == second["name"] and w["visible"]), "")
        check(shown == elsewhere and shown != ws, f"restore: {second['name']} shows {elsewhere} (shows {shown}, the window is on {ws})")
        if daemon.ui:
            # A click on the window's entry in the panel's window list.
            spot = None
            for line in ui_call("panelTasks").splitlines():
                f = line.split()
                if len(f) == 4 and f[1] == str(a.id):
                    spot = (int(float(f[2])), int(float(f[3])))
                    if f[0] == first["name"]:
                        break
            if not check(spot is not None, f"restore: the panel lists the minimized window ({ui_call('panelTasks')!r})"):
                return
            ptr.click(*spot)
            time.sleep(1)
        else:
            daemon.state(a.id, "normal")
        check(wait(lambda: daemon.window(a.id).get("state", "") == ""), f"restore: restored ({daemon.window(a.id).get('state') or 'normal'})")
        w = get(a.id) or {}
        check(w.get("output") == second["name"] and w.get("ws") == ws,
              f"restore: back on {second['name']}, workspace {ws} (on {w.get('output')}, workspace {w.get('ws')})")
        after = frame(w) if w else None
        check(after == before, f"restore: at its place {before} (at {after})")
        check(bool(w.get("focused")), "restore: focused")
    finally:
        for a in apps:
            a.close()


def main():
    parts = sys.argv[1:] or list("abcdef")
    daemon, ptr = Daemon(), Pointer(os.environ.get("VINPUT", "/tmp/vinput"))
    fx = patched()
    try:
        if "a" in parts or "b" in parts:
            part_ab(daemon, ptr, "a" in parts, "b" in parts)
        if "c" in parts:
            part_c(daemon, ptr) if fx else skip("the applications' requests: this compositor has no client_window_requests")
        if "d" in parts:
            if not fx:
                skip("where dialogs open and how they resize: this compositor has no client_window_requests")
            part_d(daemon, ptr, fx)
        if "e" in parts:
            part_e(daemon, ptr)
        if "f" in parts:
            part_f(daemon, ptr)
    finally:
        ptr.close()
    print(f"{passed} passed, {failed} failed, {skipped} skipped")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
