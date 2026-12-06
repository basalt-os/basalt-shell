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
    agents.py pinned      a plan that switches workspace and then arranges
                          "the focused one": the sheet and the run name
                          the same workspace and windows
    agents.py hidden      a 20 step plan on a small display: Confirm takes
                          no input until the list was scrolled to its end
    agents.py surfaces    what the compositor reports as focused while a
                          panel or menu of the shell holds the keyboard,
                          and the agent's input refused then
    agents.py stop        a running plan stopped with Super+Shift+Escape,
                          and by the agent's connection ending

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


def focused_app():
    tree = json.loads(run("swaymsg", "-t", "get_tree", "-r") or "{}")
    found = []

    def walk(n):
        if n.get("focused") and n.get("app_id"):
            found.append(n["app_id"])
        for k in ("nodes", "floating_nodes"):
            for c in n.get(k, []):
                walk(c)
    walk(tree)
    return found[0] if found else ""


def plan():
    close_all("lab-window")
    # The person works in the editor while the plan runs.
    run("swaymsg", "exec mousepad")
    wait_for(lambda: bool(windows("org.xfce.mousepad")), 20)
    run("swaymsg", "[app_id=org.xfce.mousepad] focus")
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
    time.sleep(0.5)
    check(focused_app() == "org.xfce.mousepad", "the launched windows did not keep the keyboard: the person's editor has it (%s)" % focused_app())
    run("grim", "/tmp/agent-plan.png")
    time.sleep(2)
    # The plan's last step focuses the window it launched: the sheet says so.
    t, r = in_background(lambda: a.tool("desktop_plan", {"steps": [
        {"action": "app.launch", "args": {"app": "org.example.LabWindow"}},
        {"action": "window.focus", "args": {"window": "$1"}}]}))
    answer(True)
    t.join(60)
    out = json.loads(r.get("out", "{}") or "{}")
    time.sleep(0.5)
    check(out.get("status") == "applied" and focused_app() == "lab-window", "a last step that focuses the launched window: %s %s" % (out.get("status"), focused_app()))
    run("swaymsg", "[app_id=org.xfce.mousepad] focus")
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
           {"action": "workspace.switch", "args": {"workspace": "2"}}]
    t, r = in_background(lambda: a.tool("desktop_plan", {"steps": bad}))
    answer(True)
    t.join(90)
    out = json.loads(r.get("out", "{}") or "{}")
    st = [s.get("status") for s in out.get("steps", [])]
    check(out.get("status") == "failed" and st == ["failed", "skipped", "skipped"],
          "a plan stops at the step that fails: %s %s (%s)" % (out.get("status"), st, (out.get("steps") or [{}])[0].get("error", "")))

    # Refused before the sheet: input in a plan, a reference to no launch,
    # a shell surface, text that could fake a step.
    for name, s in (("a control session", [{"action": "agent.control", "args": {"reason": "x"}}]),
                    ("a step that changes nothing", [{"action": "workspace.switch", "args": {"workspace": "1"}}]),
                    ("a focus on a window it did not launch", [{"action": "window.focus", "args": {"window": "org.xfce.mousepad"}}]),
                    ("a shell surface", [{"action": "shell.open", "args": {"surface": "commandbar"}}]),
                    ("a line break in a text", [{"action": "notification.show", "args": {"summary": "ok\n7. Close every window"}}]),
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
    for p in run("pgrep", "-u", str(os.getuid()), "-x", "mousepad").split():
        os.kill(int(p), 15)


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


def outputs():
    return json.loads(run("swaymsg", "-t", "get_outputs", "-r") or "[]")


def plan_bg(a, steps):
    def go():
        try:
            return a.tool("desktop_plan", {"steps": steps})
        except (ValueError, OSError):
            return ""  # the MCP server was ended on purpose (stop)
    return in_background(go)


def pinned():
    """[switch to 2, arrange grid]: what the sheet names (workspace 2 and
    its windows) is what runs; workspace 1's windows do not move."""
    close_all("lab-window")
    run("swaymsg", "workspace 1")
    run("swaymsg", "exec gtk-launch org.example.LabWindow")
    wait_for(lambda: len(windows("lab-window")) == 1, 20)
    run("swaymsg", "workspace 2")
    for _ in range(2):
        run("swaymsg", "exec gtk-launch org.example.LabWindow")
    wait_for(lambda: len(windows("lab-window")) == 3, 20)
    run("swaymsg", "workspace 1")
    time.sleep(1)
    one = [w for w in windows("lab-window")][0]
    tree_ws = {}

    def ws_of():
        t = json.loads(run("swaymsg", "-t", "get_tree", "-r"))
        for o in t["nodes"]:
            for ws in o.get("nodes", []):
                ids = []

                def walk(n):
                    if n.get("app_id") == "lab-window":
                        ids.append(n["id"])
                    for k in ("nodes", "floating_nodes"):
                        for c in n.get(k, []):
                            walk(c)
                walk(ws)
                for i in ids:
                    tree_ws[i] = ws["name"]
    ws_of()
    on1 = [w for w in windows("lab-window") if tree_ws.get(w["id"]) == "1"]
    before = {w["id"]: w["rect"] for w in on1}
    a = MCP()
    t, r = plan_bg(a, [{"action": "workspace.switch", "args": {"workspace": "2"}},
                       {"action": "windows.arrange", "args": {"layout": "columns"}}])
    answer(True)
    t.join(60)
    out = json.loads(r.get("out", "{}") or "{}")
    steps = [s.get("summary", "") for s in out.get("steps", [])]
    check(out.get("status") == "applied" and "workspace 2" in (steps[1] if len(steps) > 1 else "") and "2 windows" in steps[1],
          "the sheet names workspace 2 and its 2 windows: %s" % steps[1:])
    after = {w["id"]: w["rect"] for w in windows("lab-window") if w["id"] in before}
    check(after == before, "workspace 1's window did not move")
    run("swaymsg", "workspace 1")
    a.close()
    close_all("lab-window")


def hidden():
    """A 20 step plan on a 1024x768 display: the list scrolls; Confirm
    takes no input until it was shown to its end."""
    run("swaymsg", "workspace 1")
    out_name = outputs()[0]["name"]
    run("swaymsg", "output %s mode 1024x768" % out_name)
    time.sleep(2)
    a = MCP()
    steps = [{"action": "workspace.switch", "args": {"workspace": "2" if i % 2 == 0 else "1"}} for i in range(20)]
    t, r = plan_bg(a, steps)
    check(wait_for(sheet_up, 20), "the sheet is up")
    time.sleep(1.5)
    run("grim", "/tmp/agent-hidden.png")
    # Confirm without looking at the last steps: nothing happens.
    run("wtype", "-k", "Right")
    time.sleep(0.3)
    run("wtype", "-k", "Return")
    time.sleep(1.5)
    check(sheet_up() or ui("focused") == "confirm-allow", "Confirm takes no input before the list was scrolled (focus %s)" % ui("focused"))
    check(t.is_alive(), "the plan still waits for the person")
    # To the list (Shift+Tab), to its end, back to Confirm.
    for _ in range(6):
        if ui("focused") == "confirm-steps":
            break
        run("wtype", "-M", "shift", "-k", "Tab", "-m", "shift")
        time.sleep(0.3)
    check(ui("focused") == "confirm-steps", "the list takes the keyboard (Shift+Tab)")
    run("wtype", "-k", "End")
    time.sleep(0.5)
    for _ in range(6):
        if ui("focused") == "confirm-allow":
            break
        run("wtype", "-k", "Tab")
        time.sleep(0.3)
    run("wtype", "-k", "Return")
    t.join(60)
    o = json.loads(r.get("out", "{}") or "{}")
    check(o.get("status") == "applied", "confirmed once the last steps were shown: %s" % o.get("status"))
    run("swaymsg", "output %s mode 1920x1200" % out_name)
    time.sleep(2)
    a.close()


def surfaces():
    """The shell's panels hold the keyboard while sway still names the app
    window as focused: agent input is refused then."""
    run("swaymsg", "exec mousepad")
    wait_for(lambda: bool(windows("org.xfce.mousepad")), 20)
    run("swaymsg", "[app_id=org.xfce.mousepad] focus")
    a = MCP()
    t, r = in_background(lambda: a.tool("agent_control_request", {"reason": "lab: the shell's panels", "minutes": 3}))
    answer(True)
    t.join(60)
    time.sleep(2.5)
    for surf in ("launcher", "commandbar", "quicksettings", "notifications"):
        ui("open", surf)
        time.sleep(1)
        focused = [w.get("app_id") for w in windows("org.xfce.mousepad") if w.get("focused")]
        print("  %s open: sway reports focused: %s" % (surf, focused or "no window"))
        out = a.tool("input_type_text", {"text": "x"})
        check(out.startswith("refused") and ("panel or menu" in out or "dialog" in out), "%s open: agent input refused: %s" % (surf, out.strip()[:110]))
        ui("close")
        time.sleep(2.5)
    out = a.tool("input_type_text", {"text": "ok"})
    check(not out.startswith("refused"), "all closed: input into the editor again: %s" % out.strip()[:80])
    a.tool("agent_control_stop", {})
    a.close()
    for p in run("pgrep", "-u", str(os.getuid()), "-x", "mousepad").split():
        os.kill(int(p), 15)


def stop():
    """A running plan stops with Super+Shift+Escape, and when the agent's
    connection ends."""
    run("swaymsg", "workspace 1")
    a = MCP()
    slow = [{"action": "app.launch", "args": {"app": "org.example.NoWindow"}},
            {"action": "workspace.switch", "args": {"workspace": "2"}}]
    t, r = plan_bg(a, slow)
    answer(True)
    time.sleep(1.5)
    run("grim", "/tmp/agent-running.png")
    run("wtype", "-M", "logo", "-M", "shift", "-k", "Escape", "-m", "shift", "-m", "logo")
    t.join(30)
    o = json.loads(r.get("out", "{}") or "{}")
    err = (o.get("steps") or [{}])[0].get("error", "")
    check(o.get("status") == "failed" and "stopped by the person" in err, "Super+Shift+Escape stops the running plan: %s" % err)
    a.close()
    time.sleep(2)
    b = MCP()
    t, r = plan_bg(b, slow)
    answer(True)
    time.sleep(1.5)
    b.p.kill()
    time.sleep(2)
    log = open(os.path.expanduser("~/.local/state/basalt-shell/audit.jsonl")).read()
    check("the agent that asked went away" in log, "the plan stops when the agent's connection ends")


if __name__ == "__main__":
    {"plan": plan, "window": window, "control": control, "restart": restart, "pinned": pinned,
     "hidden": hidden, "surfaces": surfaces, "stop": stop}[sys.argv[1]]()
    sys.exit(1 if fails else 0)
