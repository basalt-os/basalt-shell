#!/usr/bin/env python3
"""Memory of one process, from /proc (no root needed for one's own).

    mem.py PID              one line: RSS PSS ANON PRIV_DIRTY GPU SHM KIDS
    mem.py --header         the column names
    mem.py --detail PID     the mappings grouped by kind, largest first

All values in MiB. GPU: mappings of /dev/dri, /dev/nvidia* and the GL
drivers' own libraries. SHM: memfd, shared memory and Wayland buffers
(wl_shm pools are memfd or /dev/shm files). KIDS: the PSS of the
process's children that are forks of the same program (Quickshell's PAM
helper while the screen is locked), added to nothing else.
"""
import os
import re
import sys

HEAD = f"{'RSS':>7} {'PSS':>7} {'ANON':>7} {'PRIVD':>7} {'GPU':>6} {'SHM':>6} {'KIDS':>6}"


def kind(name):
    if not name:
        return "anon"
    if name.startswith("["):
        return name.strip("[]").split(":")[0]
    if name.startswith("/dev/dri") or name.startswith("/dev/nvidia") or "nvidia" in name.lower() or "/dri/" in name:
        return "gpu"
    if name.startswith("/memfd:") or name.startswith("/dev/shm") or name.startswith("/SYSV"):
        return "shm"
    if "/fonts/" in name or name.endswith((".ttf", ".otf", ".ttc")):
        return "fonts"
    if ".so" in name:
        return "libs-qt" if "libQt6" in name else "libs"
    return "files"


def mappings(pid):
    cur = None
    out = {}
    with open(f"/proc/{pid}/smaps") as f:
        for line in f:
            if re.match(r"^[0-9a-f]+-[0-9a-f]+ ", line):
                parts = line.split(None, 5)
                cur = out.setdefault(kind(parts[5].strip() if len(parts) > 5 else ""), [0, 0, 0, 0])
                cur[3] += 1
            elif cur is not None:
                k, _, v = line.partition(":")
                if k in ("Rss", "Pss", "Private_Dirty"):
                    cur[("Rss", "Pss", "Private_Dirty").index(k)] += int(v.split()[0])
    return out


def rollup(pid):
    r = {}
    with open(f"/proc/{pid}/smaps_rollup") as f:
        for line in f:
            k, _, v = line.partition(":")
            if v.strip().endswith("kB"):
                r[k] = int(v.split()[0])
    return r


def kids_pss(pid):
    exe = os.readlink(f"/proc/{pid}/exe")
    total = 0
    for d in os.listdir("/proc"):
        if not d.isdigit():
            continue
        try:
            with open(f"/proc/{d}/stat") as f:
                ppid = int(f.read().rsplit(")", 1)[1].split()[1])
            if ppid == int(pid) and os.readlink(f"/proc/{d}/exe") == exe:
                total += rollup(d).get("Pss", 0)
        except OSError:
            continue
    return total


def mib(kb):
    return kb / 1024


def line(pid):
    r = rollup(pid)
    m = mappings(pid)
    gpu = m.get("gpu", [0])[0]
    shm = m.get("shm", [0])[0]
    return (f"{mib(r.get('Rss', 0)):7.1f} {mib(r.get('Pss', 0)):7.1f} {mib(r.get('Anonymous', 0)):7.1f} "
            f"{mib(r.get('Private_Dirty', 0)):7.1f} {mib(gpu):6.1f} {mib(shm):6.1f} {mib(kids_pss(pid)):6.1f}")


def detail(pid):
    m = mappings(pid)
    print(f"{'kind':12} {'RSS':>8} {'PSS':>8} {'PRIVD':>8} {'maps':>5}")
    for k, v in sorted(m.items(), key=lambda kv: -kv[1][0]):
        print(f"{k:12} {mib(v[0]):8.1f} {mib(v[1]):8.1f} {mib(v[2]):8.1f} {v[3]:5d}")


if __name__ == "__main__":
    if len(sys.argv) == 2 and sys.argv[1] == "--header":
        print(HEAD)
    elif len(sys.argv) == 3 and sys.argv[1] == "--detail":
        detail(sys.argv[2])
    elif len(sys.argv) == 2:
        print(line(sys.argv[1]))
    else:
        sys.exit(__doc__)
