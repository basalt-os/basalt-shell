#!/usr/bin/env python3
"""Ask the daemon to apply the theme again, as Settings' "Reload themes"
button does (the daemon then sends the compositor its whole style: corners,
shadows, blur and the shell layers' effects). Takes the settings role, so
only in the lab container (BASALT_SHELL_UI_CHECK=insecure) and only while
the Settings program is closed. Exit status 0 when the daemon applied it."""
import json
import os
import socket
import sys


def call(sock, f, rid, op, args):
    sock.sendall((json.dumps({"id": rid, "op": op, "args": args}) + "\n").encode())
    while True:
        line = f.readline()
        if not line:
            raise SystemExit("daemon closed the connection")
        msg = json.loads(line)
        if msg.get("id") == rid:
            return msg


def main():
    path = os.environ["BASALT_SHELL_SOCKET"]
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(20)
    s.connect(path)
    f = s.makefile("r")
    r = call(s, f, 1, "hello", {"role": "settings", "client": "effects-stress"})
    if not r.get("ok"):
        print(r.get("error", "hello refused"), file=sys.stderr)
        return 1
    r = call(s, f, 2, "reload", {})
    if not r.get("ok"):
        print(r.get("error", "reload refused"), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
