#!/usr/bin/python3
"""An agent driving the desktop through `basalt-shell mcp`, and the person
answering on the shell's sheet with the keyboard (wtype), as the person in
the lab VM's session (vm.sh runs it).

    agents.py plan        a plan: three windows launched and placed on the
                          grid with one confirmation; a declined plan; a
                          plan whose step fails
    agents.py window      window tools by the desktop id an app was
                          launched with; an ambiguous one lists the windows
    agents.py control     the first key of a control session; typing while
                          Settings opens in the middle of the text is cut
    agents.py restart     a request waiting on the sheet across a restart
                          of the shell UI

Prints PASS or FAIL lines; exits 1 on a FAIL.
"""
import json
import os
import subprocess
import sys
import threading
import time

fails = 0


def check(ok, text):
    global fails
    print(("PASS " if ok else "FAIL ") + text, flush=True)
    if not ok:
        fails += 1


class MCP:
    def __init__(self, wait=60):
        env = dict(os.environ, BASALT_SHELL_MCP_WAIT=str(wait))
        self.p = subprocess.Popen(["basalt-shell", "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env, text=True)
        self.n = 0
        self.lock = threading.Lock()
        self.rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "lab", "version": "1"}})

    def rpc(self, method, params):
        with self.lock:
            self.n += 1
            self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": self.n, "method": method, "params": params}) + "\n")
            self.p.stdin.flush()
            return json.loads(self.p.stdout.readline())

    def tool(self, name, args):
        r = self.rpc("tools/call", {"name": name, "arguments": args})
        return r["result"]["content"][0].get("text", "")

    def close(self):
        self.p.stdin.close()
        self.p.wait(10)


def run(*args):
    return subprocess.run(args, capture_output=True, text=True, check=False).stdout


def ui(*args):
    return run("timeout", "5", "basalt-shell-ui", "ipc", "call", "shell", *args).strip()


def wait_for(cond, seconds=15):
    end = time.time() + seconds
    while time.time() < end:
        if cond():
            return True
        time.sleep(0.2)
    return False


def sheet_up():
    return ui("focused") == "confirm-decline"


def sheets_seen(fn):
    """Runs fn while counting how many times the sheet opened."""
    seen, stop = [0], threading.Event()

    def watch():
        up = False
        while not stop.is_set():
            now = sheet_up()
            if now and not up:
                seen[0] += 1
            up = now
            time.sleep(0.15)
    t = threading.Thread(target=watch)
    t.start()
    try:
        fn()
    finally:
        stop.set()
        t.join()
    return seen[0]


def answer(approve):
    """The person answers the sheet: it opens on Decline; Confirm is to its
    right and takes no input for 0.7 s."""
    if not wait_for(sheet_up, 20):
        return False
    time.sleep(1.2)
    if approve:
        run("wtype", "-k", "Right")
        time.sleep(0.3)
    run("wtype", "-k", "Return")
    return True


def in_background(fn):
    res = {}
    t = threading.Thread(target=lambda: res.setdefault("out", fn()))
    t.start()
    return t, res


def windows(app_id):
    tree = json.loads(run("swaymsg", "-t", "get_tree", "-r") or "{}")
    out = []

    def walk(n):
        if n.get("app_id") == app_id and n.get("pid"):
            out.append(n)
        for k in ("nodes", "floating_nodes"):
            for c in n.get(k, []):
                walk(c)
    walk(tree)
    return out


def close_all(app_id):
    run("swaymsg", "[app_id=%s] kill" % app_id)
    wait_for(lambda: not windows(app_id), 10)


def plan():
    close_all("lab-window")
    a = MCP()
    steps = []
    for i in range(3):
        steps.append({"action": "app.launch", "args": {"app": "org.example.LabWindow"}})
        steps.append({"action": "window.set_state", "args": {"window": "$%d" % (2 * i + 1), "state": "grid", "cells": "%d,0" % i}})
    res = {}

    def go():
        t, r = in_background(lambda: a.tool("desktop_plan", {"steps": steps, "request": "lab: three windows on the grid"}))
        answer(True)
        t.join(120)
        res.update(r)
    n = sheets_seen(go)
    out = json.loads(res.get("out", "{}") or "{}")
    check(out.get("status") == "applied", "a plan of 6 steps (3 launches, 3 placements) ran: %s" % out.get("status"))
    check(n == 1, "one confirmation for the whole plan (sheets seen: %d)" % n)
    st = [s.get("status") for s in out.get("steps", [])]
    check(st == ["done"] * 6, "a result for each step: %s" % st)
    wins = windows("lab-window")
    xs = sorted({w["rect"]["x"] for w in wins})
    check(len(wins) == 3 and len(xs) == 3, "three windows, side by side on the grid (x %s)" % xs)
    run("grim", "/tmp/agent-plan.png")
    time.sleep(2)

    # Declined: nothing runs.
    close_all("lab-window")
    t, r = in_background(lambda: a.tool("desktop_plan", {"steps": steps[:2]}))
    answer(False)
    t.join(60)
    out = json.loads(r.get("out", "{}") or "{}")
    time.sleep(1)
    check(out.get("status") == "declined" and not windows("lab-window"), "a declined plan runs nothing (%s)" % out.get("status"))
    time.sleep(2)

    # A step fails: the plan stops there.
    bad = [{"action": "app.launch", "args": {"app": "org.example.NoWindow"}},
           {"action": "window.set_state", "args": {"window": "$1", "state": "maximized"}},
           {"action": "workspace.switch", "args": {"workspace": "1"}}]
    t, r = in_background(lambda: a.tool("desktop_plan", {"steps": bad}))
    answer(True)
    t.join(90)
    out = json.loads(r.get("out", "{}") or "{}")
    st = [s.get("status") for s in out.get("steps", [])]
    check(out.get("status") == "failed" and st == ["failed", "skipped", "skipped"],
          "a plan stops at the step that fails: %s %s (%s)" % (out.get("status"), st, (out.get("steps") or [{}])[0].get("error", "")))

    # Refused before the sheet: input in a plan, a reference to no launch.
    for name, s in (("a control session", [{"action": "agent.control", "args": {"reason": "x"}}]),
                    ("a reference to no launch", [{"action": "window.focus", "args": {"window": "$1"}}])):
        out = a.tool("desktop_plan", {"steps": s})
        check(out.startswith("refused"), "a plan with %s is refused: %s" % (name, out[:100]))
    act = json.loads(a.tool("activity_recent", {"limit": 40}))
    kinds = [r.get("kind") for r in act]
    check(kinds.count("plan.step") >= 9, "the activity log has a record per step (%d plan.step records)" % kinds.count("plan.step"))
    act = json.loads(a.tool("activity_recent", {"limit": 5}))
    # The newest record is the last refusal above.
    check(len(act) == 5 and "names step 1" in act[0].get("text", ""),
          "activity_recent with limit 5: the 5 most recent records, newest first (%s first)" % act[0].get("text", "")[:60])
    a.close()


def window():
    close_all("lab-window")
    for _ in range(3):
        run("swaymsg", "exec gtk-launch org.example.LabWindow")
    wait_for(lambda: len(windows("lab-window")) == 3, 20)
    a = MCP()
    out = a.tool("window_set_state", {"window": "org.example.LabWindow", "state": "maximized"})
    check("3 windows match" in out, "an ambiguous desktop id lists the windows: %s" % out[:160])
    keep = windows("lab-window")[0]
    for w in windows("lab-window")[1:]:
        run("swaymsg", "[con_id=%d] kill" % w["id"])
    wait_for(lambda: len(windows("lab-window")) == 1, 10)
    t, r = in_background(lambda: a.tool("window_set_state", {"window": "org.example.LabWindow", "state": "maximized"}))
    answer(True)
    t.join(60)
    out = json.loads(r.get("out", "{}") or "{}")
    check(out.get("status") == "applied" and str(keep["id"]) in " ".join(out.get("steps", [])),
          "window_set_state by the desktop id (window app id lab-window): %s %s" % (out.get("status"), out.get("steps")))
    a.close()
    close_all("lab-window")


def control():
    run("swaymsg", "exec mousepad")
    wait_for(lambda: bool(windows("org.xfce.mousepad")), 20)
    run("swaymsg", "[app_id=org.xfce.mousepad] focus")
    a = MCP()
    t, r = in_background(lambda: a.tool("agent_control_request", {"reason": "lab: type into the editor", "minutes": 3}))
    answer(True)
    t.join(60)
    check('"applied"' in r.get("out", ""), "the person granted the control session")
    # At once, no pause for the sheet to close.
    out = a.tool("input_key", {"keys": "ctrl+End"})
    check(not out.startswith("refused"), "the first key right after the grant: %s" % out.strip()[:120])
    time.sleep(0.3)
    out = a.tool("input_type_text", {"text": "short line\n"})
    check(not out.startswith("refused"), "typing into the editor: %s" % out.strip()[:80])

    # Settings opens in the middle of a long text: the typing stops.
    text = "the agent types a long text into the editor while Settings opens " * 6
    t, r = in_background(lambda: a.tool("input_type_text", {"text": text}))
    time.sleep(0.8)
    ui("settingsPage", "keyboard")
    t.join(60)
    out = r.get("out", "")
    check(("typing stopped" in out or "refused" in out) and "Settings" not in out[:0],
          "typing is cut when Settings opens mid-text: %s" % out.strip()[:160])
    time.sleep(1)
    out = a.tool("input_type_text", {"text": "x"})
    check(out.startswith("refused"), "no input into Settings: %s" % out.strip()[:120])
    a.tool("agent_control_stop", {})
    a.close()
    sp = settings_process()
    if sp:
        run("swaymsg", "[pid=%d] kill" % sp)
    run("swaymsg", "[app_id=org.xfce.mousepad] kill")
    time.sleep(1)
    run("wtype", "-k", "Right")   # mousepad's "save?" dialog, if any: Don't save
    run("wtype", "-k", "Return")


def quickshell(settings):
    """The Quickshell process of Settings, or of the shell UI."""
    for pid in run("pgrep", "-u", str(os.getuid()), "-x", "quickshell").split():
        try:
            env = open("/proc/%s/environ" % pid, "rb").read().split(b"\0")
        except OSError:
            continue
        if (b"BASALT_APP=settings" in env) == settings:
            return int(pid)
    return 0


def ui_process():
    return quickshell(False)


def settings_process():
    return quickshell(True)


def restart():
    a = MCP()
    t, r = in_background(lambda: a.tool("notification_show", {"summary": "lab: asked before the shell restarted"}))
    check(wait_for(sheet_up, 20), "the request is on the sheet")
    # The shell UI alone ends (a crash: its unit starts it again); the
    # daemon, and the request, stay. `basalt-shell-ui restart` would start
    # the daemon again too, and a request ends with its daemon.
    ui_pid = ui_process()
    check(ui_pid > 0, "the shell UI's process: %d" % ui_pid)
    if ui_pid > 0:
        os.kill(ui_pid, 9)
    check(wait_for(lambda: ui_process() not in (0, ui_pid), 20), "the shell UI came back (%d)" % ui_process())
    check(wait_for(sheet_up, 30), "the restarted shell shows the waiting request again")
    answer(True)
    t.join(60)
    check('"applied"' in r.get("out", ""), "confirmed after the restart: %s" % r.get("out", "")[:80].strip())
    a.close()


if __name__ == "__main__":
    {"plan": plan, "window": window, "control": control, "restart": restart}[sys.argv[1]]()
    sys.exit(1 if fails else 0)
