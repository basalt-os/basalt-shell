#!/usr/bin/python3
"""Two agents, each with its own `basalt-shell mcp` (both send the client
label "mcp"), as the person in the lab VM's session.

    mcp-agents.py records     each proposes with its own text; neither
                              reads the other's (activity_recent,
                              proposal_status)
    mcp-agents.py control     one agent asks for a control session, the
                              person confirms it (wtype on the sheet), the
                              agent presses the voice key (refused), then
                              an ordinary key while the person presses the
                              voice key (refused right after agent input)

Prints PASS or FAIL lines; exits 1 on a FAIL.
"""
import json
import os
import subprocess
import sys
import time

fails = 0


def check(ok, text):
    global fails
    print(("PASS " if ok else "FAIL ") + text, flush=True)
    if not ok:
        fails += 1


class MCP:
    def __init__(self, wait=1):
        env = dict(os.environ, BASALT_SHELL_MCP_WAIT=str(wait))
        self.p = subprocess.Popen(["basalt-shell", "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env, text=True)
        self.n = 0
        self.rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "lab", "version": "1"}})

    def rpc(self, method, params):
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


def records():
    a, b = MCP(), MCP()
    texts = {a: "lab agent A asks for this %d" % os.getpid(), b: "lab agent B asks for this %d" % os.getpid()}
    ids = {}
    for m in (a, b):
        out = json.loads(m.tool("notification_show", {"summary": texts[m], "body": texts[m]}))
        ids[m] = out.get("proposal", "")
    for me, other, name in ((a, b, "A"), (b, a, "B")):
        act = me.tool("activity_recent", {"n": 200})
        check(texts[me] in act, "agent %s reads its own request through activity_recent" % name)
        check(texts[other] not in act, "agent %s does not read the other agent's request (same label, another MCP server)" % name)
        st = me.tool("proposal_status", {"id": ids[other]})
        check(texts[other] not in st and '"coarse": true' in st, "agent %s reads only the status of the other agent's proposal" % name)
        actors = sorted({r["actor"] for r in json.loads(act) if r["actor"].startswith("agent:")})
        print("  actors agent %s sees: %s" % (name, actors))
    a.close()
    b.close()


def person(*args):
    subprocess.run(args, check=False)


def control():
    a = MCP(wait=30)
    import threading
    res = {}
    t = threading.Thread(target=lambda: res.setdefault("out", a.tool("agent_control_request", {"reason": "lab: the voice key test", "minutes": 2})))
    t.start()
    time.sleep(3)
    # The person confirms on the sheet: it opens on Decline.
    person("wtype", "-k", "Right")
    time.sleep(0.4)
    person("wtype", "-k", "Return")
    t.join(40)
    check('"applied"' in res.get("out", ""), "the person granted the control session")
    # The sheet gives the focus back to the app a moment after it closes.
    time.sleep(2)
    person("swaymsg", "[app_id=nm-connection-editor] focus")
    time.sleep(0.5)
    out = a.tool("input_key", {"keys": "super+v"})
    check("refused" in out and "voice" in out, "the agent's Super+V is refused: %s" % out.strip()[:120])
    st = subprocess.run(["basalt-shell", "ctl", "voice.status"], capture_output=True, text=True).stdout
    check('"listening"' not in st, "the microphone stays closed")
    # An ordinary key, then the person's Super+V within 1.5 s: refused as a
    # press right after agent input.
    out = a.tool("input_key", {"keys": "ctrl+a"})
    person("wtype", "-M", "logo", "-k", "v", "-m", "logo")
    time.sleep(1)
    st = subprocess.run(["basalt-shell", "ctl", "voice.status"], capture_output=True, text=True).stdout
    check('"listening"' not in st, "the voice key right after agent input does not open the microphone (agent input: %s)" % out.strip()[:80])
    a.tool("agent_control_stop", {})
    a.close()


if __name__ == "__main__":
    {"records": records, "control": control}[sys.argv[1]]()
    sys.exit(1 if fails else 0)
