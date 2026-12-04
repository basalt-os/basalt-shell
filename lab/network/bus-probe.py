#!/usr/bin/python3
# Sends valid D-Bus signals that a strict client may refuse to unique names
# on the system bus, as any local user may (the bus policy allows signals
# to anyone): a big endian message, a value nested 40 variants deep and a
# byte array of 17 MiB. A raw socket, no D-Bus library, so nothing on this
# side rewrites the messages. Lab only (lab/network/run.sh security).
#
#   bus-probe.py UNIQUE_NAME...
import os
import socket
import struct
import sys


class W:
    def __init__(self, e):
        self.e, self.b = e, bytearray()

    def pad(self, n):
        while len(self.b) % n:
            self.b.append(0)

    def y(self, v):
        self.b.append(v)

    def u(self, v):
        self.pad(4)
        self.b += struct.pack(self.e + "I", v)

    def s(self, v):
        raw = v.encode()
        self.u(len(raw))
        self.b += raw + b"\0"

    def g(self, v):
        raw = v.encode()
        self.b.append(len(raw))
        self.b += raw + b"\0"


def message(e, typ, serial, fields, sig, body):
    h = W(e)
    h.b += (b"l" if e == "<" else b"B") + bytes([typ, 0, 1])
    h.b += struct.pack(e + "I", len(body)) + struct.pack(e + "I", serial) + b"\0\0\0\0"
    start = len(h.b)
    for code, vsig, value in fields:
        h.pad(8)
        h.y(code)
        h.g(vsig)
        h.s(value) if vsig in "so" else h.g(value)
    if sig:
        h.pad(8)
        h.y(8)
        h.g("g")
        h.g(sig)
    struct.pack_into(e + "I", h.b, 12, len(h.b) - start)
    h.pad(8)
    return bytes(h.b) + body


def main():
    sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    sock.connect("/run/dbus/system_bus_socket")
    sock.sendall(b"\0AUTH EXTERNAL " + str(os.getuid()).encode().hex().encode() + b"\r\n")
    if not sock.recv(4096).startswith(b"OK"):
        sys.exit("auth refused")
    sock.sendall(b"BEGIN\r\n")
    sock.sendall(message("<", 1, 1, [(1, "o", "/org/freedesktop/DBus"), (2, "s", "org.freedesktop.DBus"),
                                     (3, "s", "Hello"), (6, "s", "org.freedesktop.DBus")], "", b""))
    be = W(">")
    be.s("a big endian string")
    nested = b"\x01v\x00" * 40 + b"\x01y\x00\x07"
    big = W("<")
    big.u(17 << 20)
    probes = [(">", "s", bytes(be.b)), ("<", "v", nested), ("<", "ay", bytes(big.b) + bytes(17 << 20))]
    serial = 2
    for dest in sys.argv[1:]:
        for e, sig, body in probes:
            fields = [(1, "o", "/org/basalt/Probe"), (2, "s", "org.basalt.Probe"), (3, "s", "Probe"), (6, "s", dest)]
            sock.sendall(message(e, 4, serial, fields, sig, body))
            serial += 1
    sock.settimeout(2)
    try:
        while sock.recv(65536):
            pass
    except OSError:
        pass
    print("sent %d probes" % (serial - 2))


main()
