#!/usr/bin/python3 -I
"""PNG facts for the screenshot lab (no third-party modules):

  png.py size FILE                 width height
  png.py std FILE X Y W H          standard deviation of the luminance in a rectangle
  png.py count FILE R G B TOL      pixels within TOL of a color (any alpha above 200)
  png.py count FILE R G B TOL X Y W H   the same, in a rectangle
  png.py match FILE R G B TOL X,Y ...   1 or 0 for each point: within TOL of the color
"""
import struct
import sys
import zlib


def load(path):
    data = open(path, "rb").read()
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise SystemExit(path + ": not a PNG")
    i, idat, w, h, ct = 8, b"", 0, 0, 0
    while i < len(data):
        n = struct.unpack(">I", data[i:i + 4])[0]
        kind, body = data[i + 4:i + 8], data[i + 8:i + 8 + n]
        i += 12 + n
        if kind == b"IHDR":
            w, h, depth, ct = struct.unpack(">IIBB", body[:10])
            if depth != 8 or body[12] != 0:
                raise SystemExit(path + ": only 8-bit, non-interlaced")
        elif kind == b"IDAT":
            idat += body
    bpp = {6: 4, 2: 3}[ct]
    raw, stride, rows, prev, o = zlib.decompress(idat), w * bpp, [], bytearray(w * bpp), 0
    for _ in range(h):
        f = raw[o]
        line = bytearray(raw[o + 1:o + 1 + stride])
        o += 1 + stride
        for x in range(stride):
            a = line[x - bpp] if x >= bpp else 0
            b = prev[x]
            c = prev[x - bpp] if x >= bpp else 0
            if f == 1:
                line[x] = (line[x] + a) & 255
            elif f == 2:
                line[x] = (line[x] + b) & 255
            elif f == 3:
                line[x] = (line[x] + (a + b) // 2) & 255
            elif f == 4:
                pa, pb, pc = abs(b - c), abs(a - c), abs(a + b - 2 * c)
                line[x] = (line[x] + (a if pa <= pb and pa <= pc else (b if pb <= pc else c))) & 255
        rows.append(line)
        prev = line
    return w, h, bpp, rows


def main():
    cmd, path = sys.argv[1], sys.argv[2]
    if cmd == "size":
        d = open(path, "rb").read(24)
        print(*struct.unpack(">II", d[16:24]))
        return
    w, h, bpp, rows = load(path)
    if cmd == "std":
        x0, y0, rw, rh = map(int, sys.argv[3:7])
        vals = [0.299 * rows[y][x * bpp] + 0.587 * rows[y][x * bpp + 1] + 0.114 * rows[y][x * bpp + 2]
                for y in range(y0, min(h, y0 + rh)) for x in range(x0, min(w, x0 + rw))]
        m = sum(vals) / len(vals)
        print(round((sum((v - m) ** 2 for v in vals) / len(vals)) ** 0.5, 2))
    elif cmd == "count":
        r, g, b, tol = map(int, sys.argv[3:7])
        x0, y0, rw, rh = map(int, sys.argv[7:11]) if len(sys.argv) >= 11 else (0, 0, w, h)
        n = 0
        for y in range(max(0, y0), min(h, y0 + rh)):
            row = rows[y]
            for x in range(max(0, x0), min(w, x0 + rw)):
                p = row[x * bpp:x * bpp + bpp]
                if (bpp == 3 or p[3] > 200) and abs(p[0] - r) <= tol and abs(p[1] - g) <= tol and abs(p[2] - b) <= tol:
                    n += 1
        print(n)
    elif cmd == "match":
        r, g, b, tol = map(int, sys.argv[3:7])
        out = []
        for spec in sys.argv[7:]:
            x, y = (int(round(float(v))) for v in spec.split(","))
            ok = 0 <= x < w and 0 <= y < h
            p = rows[y][x * bpp:x * bpp + bpp] if ok else b""
            ok = ok and (bpp == 3 or p[3] > 200) and abs(p[0] - r) <= tol and abs(p[1] - g) <= tol and abs(p[2] - b) <= tol
            out.append("1" if ok else "0")
        print(" ".join(out))


main()
