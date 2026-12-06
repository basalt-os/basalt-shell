#!/usr/bin/python3
"""Many agent connections against the daemon, as the person in the lab
VM's session: PROCS processes open CONNS connections each and send just
under 1 MiB without a newline on every one, then hold them. Prints how
many connections the daemon kept open per process and the daemon's RSS
growth, while the caller checks that the shell UI is still served.

    conn-flood.py SOCKET DAEMON_PID PROCS CONNS HOLD_SECONDS
Prints one JSON line: {"kept": [...], "rss_kib": N}.
"""
import json
import multiprocessing
import os
import socket
import sys
import threading
import time


def rss(pid):
    with open("/proc/%d/status" % pid) as f:
        return int([l for l in f if l.startswith("VmRSS")][0].split()[1])


def flood(path, conns, hold, q, go):
    socks = []
    for _ in range(conns):
        s = socket.socket(socket.AF_UNIX)
        s.settimeout(5)
        try:
            s.connect(path)
            socks.append(s)
        except OSError:
            s.close()

    def fill(s):
        # Just under 1 MiB without a newline (the daemon's request bound).
        try:
            s.sendall(b"x" * ((1 << 20) - 64))
        except OSError:
            pass

    ts = [threading.Thread(target=fill, args=(s,)) for s in socks]
    for t in ts:
        t.start()
    for t in ts:
        t.join(10)
    kept = 0
    for s in socks:
        s.settimeout(0.3)
        try:
            if s.recv(1) == b"":
                continue
        except socket.timeout:
            kept += 1
        except OSError:
            continue
    q.put(kept)
    go.wait(hold)
    for s in socks:
        s.close()


def main():
    # Run from the person's side of things: the worker processes may not
    # stat the caller's working directory (root's, under runuser).
    os.chdir("/tmp")
    path, pid, procs, conns, hold = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4]), float(sys.argv[5])
    r0 = rss(pid)
    q, go = multiprocessing.Queue(), multiprocessing.Event()
    ps = [multiprocessing.Process(target=flood, args=(path, conns, hold, q, go)) for _ in range(procs)]
    for p in ps:
        p.start()
    kept = [q.get(timeout=120) for _ in ps]
    time.sleep(1)
    print(json.dumps({"kept": kept, "rss_kib": rss(pid) - r0}), flush=True)
    # Hold while the caller checks the shell UI, then let go.
    time.sleep(hold)
    go.set()
    for p in ps:
        p.join(30)


if __name__ == "__main__":
    main()
