#!/usr/bin/env python3
"""wait-serial.py LOG OFFSET REGEX TIMEOUT [KEY]: wait until the serial log,
read from OFFSET on, matches REGEX (ANSI codes removed); then optionally
press KEY on the VM's keyboard through QMP ($VMCTL). Exit 1 on timeout.
The lab presses a key within MokManager's 10 seconds this way."""
import re, sys, time, subprocess, os
log, off, rx, tmo = sys.argv[1], int(sys.argv[2]), re.compile(sys.argv[3], re.I), float(sys.argv[4])
key = sys.argv[5] if len(sys.argv) > 5 else ""
ansi = re.compile(rb"\x1b\[[0-9;?]*[A-Za-z]|\x1b[()][A-Za-z0-9]|\x1b[=>]")
end = time.time() + tmo
while time.time() < end:
    with open(log, "rb") as f:
        f.seek(off)
        t = ansi.sub(b"", f.read()).decode("utf-8", "replace")
    if rx.search(t):
        if key:
            # VMCTL: a QMP key sender ("vmctl.py SOCKET keys KEY").
            subprocess.run(os.environ["VMCTL"].split() + ["keys", key], check=True)
        print("matched")
        sys.exit(0)
    time.sleep(0.25)
print("timeout")
sys.exit(1)
