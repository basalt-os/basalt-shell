#!/usr/bin/env python3
"""The shell UI's side of lab/crash-notice/check.sh: wait for the notice,
read the list and the sheet's text, check them, answer Save only."""
import json
import os
import socket
import sys
import time

sock_path, out, host, user, home = sys.argv[1:6]


def connect():
    for _ in range(100):
        try:
            s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            s.connect(sock_path)
            return s
        except OSError:
            time.sleep(0.2)
    raise SystemExit("the daemon's socket did not appear")


s = connect()
f = s.makefile("r")
rid = 0
events = []


def call(op, args=None):
    global rid
    rid += 1
    s.sendall((json.dumps({"id": rid, "op": op, "args": args or {}}) + "\n").encode())
    while True:
        line = f.readline()
        if not line:
            raise SystemExit("the daemon closed the connection")
        m = json.loads(line)
        if "event" in m:
            events.append(m)
            continue
        if m.get("id") == rid:
            if not m.get("ok"):
                raise SystemExit(f"{op}: {m.get('error')}")
            return m.get("result")


call("hello", {"role": "ui", "client": "crash-notice-lab", "version": "lab"})
# The first look comes 10 s after the daemon starts. The daemon sends
# its events in between replies too: read them as lines, no timeouts (a
# timed out file object cannot be read again).
notices = []
deadline = time.time() + 40
while time.time() < deadline and not notices:
    line = f.readline()
    if not line:
        break
    m = json.loads(line)
    if m.get("event") == "notify" and m["data"].get("crash"):
        notices.append(m["data"])
# A second notice would come in the same look: give it a moment, then the
# events read by the calls below are counted too.
time.sleep(3)
fail = []
lst = call("crash.list")
notices += [e["data"] for e in events if e.get("event") == "notify" and e["data"].get("crash")]
print(f"notices: {len(notices)}")
for n in notices:
    print(f"  {n['summary']} | {n['body']}")
if len(notices) != 1:
    fail.append(f"{len(notices)} notices, want 1")
reports = lst["reports"]
print(f"reports waiting: {len(reports)}")
if len(reports) != 1 or reports[0]["count"] != 3 or reports[0]["component"] != "voice":
    fail.append(f"list: {reports}")
pid = reports[0]["id"] if reports else notices[0]["crash"]
p = call("crash.preview", {"id": pid})
text = p["text"]
with open(os.path.join(out, "sheet.txt"), "w") as w:
    w.write(text)
print(f"issue: {p['repo']} | {p['title']} | link {len(p['url'])} bytes, shortened={p['shortened']}")
print("---- sheet text ----")
print(text)
print("--------------------")
for bad, what in [(host, "host name"), (user, "account name"), (home, "home directory")]:
    if bad and len(bad) > 2 and bad not in ("basalt", "fedora", "localhost") and bad in text:
        fail.append(f"the {what} is in the text")
saved = call("crash.save", {"id": pid})["saved"]
if not saved or open(saved).read() != text:
    fail.append("the saved copy differs from the sheet")
if call("crash.list")["reports"]:
    fail.append("still offered after Save only")
if fail:
    print("FAIL: " + "; ".join(fail))
    sys.exit(1)
print("OK: one notice for three crashes, the sheet's text is the saved report")
