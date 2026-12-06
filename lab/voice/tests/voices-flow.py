#!/usr/bin/env python3
"""The Voices section's flow, driven over the test daemon's socket as the
Settings page would (the test daemon runs with BASALT_SHELL_UI_CHECK=insecure
on its own socket, see voices-test.sh). Prints one JSON line per check and
exits 1 when one fails.

    voices-flow.py fake DIR      the fake catalog (voices-test.sh writes it):
                                 licenses in plain words, a file that does not
                                 match the index, a missing file, a voice file
                                 added and removed, agents refused
    voices-flow.py real KEY REC  the real catalog: download KEY for the person
                                 (cancel, then resume), choose it, Test it while
                                 REC records the null sink, remove it
    voices-flow.py test NAME     Test an installed voice (the recording is the
                                 caller's)
"""
import json, os, socket, subprocess, sys, time

SOCK = os.environ.get("BASALT_SHELL_SOCKET") or os.path.join(os.environ.get("XDG_RUNTIME_DIR", "/run/user/%d" % os.getuid()), "basalt-shell-test", "shell.sock")
VOICES = os.path.join(os.environ.get("XDG_DATA_HOME") or os.path.expanduser("~/.local/share"), "basalt", "voices")
failed = False


class Client:
    def __init__(self, role="ui"):
        self.s = socket.socket(socket.AF_UNIX)
        self.s.connect(SOCK)
        self.f = self.s.makefile("rw")
        self.n = 0
        if role:
            self.call("hello", {"role": role, "client": "voices-flow"})

    def call(self, op, args=None, timeout=120):
        self.n += 1
        self.s.settimeout(timeout)
        self.f.write(json.dumps({"id": self.n, "op": op, "args": args or {}}) + "\n")
        self.f.flush()
        while True:
            line = self.f.readline()
            if not line:
                raise RuntimeError("daemon closed the connection")
            m = json.loads(line)
            if m.get("id") == self.n:
                return m


def check(name, ok, **data):
    global failed
    failed = failed or not ok
    print(json.dumps({"check": name, "ok": bool(ok), **data}, ensure_ascii=False), flush=True)


def job(c, key, until, timeout=900):
    """Polls the person's downloads until a state of until (or timeout)."""
    end = time.time() + timeout
    j = {}
    while time.time() < end:
        jobs = c.call("voices.list").get("result", {}).get("jobs") or []
        j = next((x for x in jobs if x["key"] == key), {})
        if j.get("state") in until:
            return j
        time.sleep(1)
    return j


def agents_refused():
    a = Client(role=None)
    for op, args in [("voices.catalog", {"lang": "pt-BR"}), ("voices.add", {"key": "pt_BR-faber-medium"}),
                     ("voices.list", {}), ("voices.remove", {"name": "x"}), ("voices.test", {"name": "x"})]:
        r = a.call(op, args)
        check("agent refused: " + op, not r.get("ok") and "only the shell UI" in (r.get("error") or ""), error=r.get("error"))
    st = a.call("voice.status").get("result") or {}
    check("agent reads only whether answers are spoken", "spoken_answers" in st and "voices" not in json.dumps(st), status=st)


def fake(catalog_dir):
    c = Client()
    cat = c.call("voices.catalog", {"lang": "pt-BR"}).get("result") or {}
    by = {v["key"]: v for v in cat.get("voices", [])}
    nc = by.get("pt_BR-restricted-medium", {}).get("license", {})
    check("a card's restriction in plain words", nc.get("restricted") and any("not for commercial use" in n for n in nc.get("notes", []))
          and any("all rights reserved" in n for n in nc.get("notes", [])), notes=nc.get("notes"), terms=nc.get("terms"))
    unk = by.get("pt_BR-nocard-low", {}).get("license", {})
    check("no model card: unknown terms", "unknown" in unk.get("restrictions", []), notes=unk.get("notes"))
    agents_refused()
    # A file that does not match the index: the download fails, nothing stays.
    r = c.call("voices.add", {"key": "pt_BR-badsum-medium"})
    check("add started", r.get("ok"), error=r.get("error"))
    j = job(c, "pt_BR-badsum-medium", {"failed", "done"})
    left = [f for f in os.listdir(VOICES) if f.startswith("pt_BR-badsum-medium")] if os.path.isdir(VOICES) else []
    check("checksum mismatch: failed and deleted", j.get("state") == "failed" and j.get("error") == "checksum" and not left, job=j, left=left)
    # A path the server does not have.
    c.call("voices.add", {"key": "pt_BR-missing-medium"})
    j = job(c, "pt_BR-missing-medium", {"failed", "done", "waiting"})
    check("a missing file: failed", j.get("state") == "failed", job=j)
    # A voice file the person has: a fake model (ONNX header, 1 MiB) and
    # its settings.
    src = os.path.join(catalog_dir, "..", "file-voice")
    os.makedirs(src, exist_ok=True)
    model = os.path.join(src, "minha-voz.onnx")
    with open(model, "wb") as w:
        w.write(b"\x08" + b"\0" * (1 << 20))
    with open(model + ".json", "w") as w:
        json.dump({"audio": {"sample_rate": 22050, "quality": "medium"}, "language": {"code": "pt_BR"}, "dataset": "lab",
                   "phoneme_id_map": {"a": [1]}}, w)
    r = c.call("voices.import", {"path": model})
    inst = {v["name"]: v for v in (r.get("result") or {}).get("installed", [])}
    v = inst.get("pt_BR-minha-voz", {})
    check("a voice file added", r.get("ok") and v.get("source") == "file" and v.get("removable")
          and "unknown" in v.get("license", {}).get("restrictions", []), voice=v, error=r.get("error"))
    r = c.call("voices.import", {"path": model})
    check("the same file twice: refused", not r.get("ok"), error=r.get("error"))
    r = c.call("voices.remove", {"name": "pt_BR-minha-voz"})
    gone = not any(f.startswith("pt_BR-minha-voz") for f in os.listdir(VOICES))
    check("a voice removed", r.get("ok") and gone, error=r.get("error"))
    r = c.call("voices.remove", {"name": "en_US-ljspeech-medium"})
    check("a voice for everyone is not removed here", not r.get("ok"), error=r.get("error"))


def choose(c, lang, name):
    vs = c.call("voice.settings").get("result") or {}
    p = dict(vs.get("prefs") or {})
    voices = dict(p.get("voices") or {})
    voices[lang] = name
    p["voices"] = voices
    return c.call("voice.settings.set", p)


def real(key, rec):
    c = Client()
    cat = c.call("voices.catalog", {"lang": "pt-BR"}).get("result") or {}
    sheet = [{"key": v["key"], "terms": v["license"]["terms"], "notes": v["license"]["notes"], "dataset": v["license"]["dataset"],
              "size": v["size"]} for v in cat.get("voices", [])]
    check("the catalog's Portuguese voices and their licenses", len(sheet) > 0, sheet=sheet, revision=cat.get("revision"))
    entry = next((v for v in cat.get("voices", []) if v["key"] == key), None)
    if not entry:
        check("voice in the catalog", False, key=key)
        return
    name = entry["name"]
    # Start, cancel part way, then add again: the download resumes.
    r = c.call("voices.add", {"key": key})
    check("download started", r.get("ok"), error=r.get("error"))
    j = job(c, key, {"downloading"}, timeout=120)
    end = time.time() + 120
    while time.time() < end and (j.get("bytes") or 0) < 15_000_000 and j.get("state") == "downloading":
        time.sleep(0.5)
        j = job(c, key, {"downloading", "done", "failed"}, timeout=10)
    c.call("voices.cancel", {"key": key})
    j = job(c, key, {"cancelled", "done", "failed"}, timeout=60)
    part = os.path.join(VOICES, name + ".onnx.part")
    kept = os.path.getsize(part) if os.path.exists(part) else 0
    check("cancel keeps the partial file", j.get("state") == "cancelled" and kept > 0, job=j, partial_bytes=kept)
    t0 = time.time()
    c.call("voices.add", {"key": key})
    j = job(c, key, {"done", "failed"})
    check("resumed and verified", j.get("state") == "done", job=j, seconds=round(time.time() - t0, 1))
    sc = json.load(open(os.path.join(VOICES, name + ".source.json")))
    check("where it came from is kept", sc.get("source") == "catalog" and sc.get("key") == key and sc.get("revision") == cat.get("revision"),
          license=sc.get("license", {}).get("terms"))
    lst = c.call("voices.list").get("result") or {}
    v = next((x for x in lst.get("installed", []) if x["name"] == name), {})
    check("listed as the person's", v.get("source") == "catalog" and v.get("removable") and v.get("lang") == "pt-BR", voice=v)
    r = choose(c, "pt", name)
    check("chosen for Portuguese", r.get("ok"), error=r.get("error"))
    test(c, name, rec)
    r = c.call("voices.remove", {"name": name})
    vs = c.call("voice.settings").get("result") or {}
    check("removed, and the choice dropped", r.get("ok") and not os.path.exists(os.path.join(VOICES, name + ".onnx"))
          and (vs.get("prefs") or {}).get("voices", {}).get("pt") != name, error=r.get("error"))


def test(c, name, rec=None):
    proc = subprocess.Popen(rec.split()) if rec else None
    time.sleep(1.0)
    t0 = time.time()
    r = c.call("voices.test", {"name": name}, timeout=90)
    check("Test " + name, r.get("ok"), spoken=r.get("result"), error=r.get("error"), ms=int((time.time() - t0) * 1000))
    if proc:
        time.sleep(9)
        proc.terminate()
        proc.wait()


if __name__ == "__main__":
    mode = sys.argv[1]
    if mode == "fake":
        fake(sys.argv[2])
    elif mode == "real":
        real(sys.argv[2], sys.argv[3] if len(sys.argv) > 3 else None)
    elif mode == "test":
        test(Client(), sys.argv[2], sys.argv[3] if len(sys.argv) > 3 else None)
    sys.exit(1 if failed else 0)
