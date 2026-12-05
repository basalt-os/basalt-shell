#!/usr/bin/python3
"""A stand-in for basalt-voiced in lab/answers: the voice service's
protocol (one JSON request per line, one reply per line) on its socket,
with no microphone and no models. "stop" hears what the lab wrote in
HEARD_FILE (what the person said); "speak" writes the sentence to
SPOKEN_LOG instead of playing it. The shell itself is the real one.

    fakevoice.py SOCKET HEARD_FILE SPOKEN_LOG
"""
import json
import os
import socket
import sys
import threading

sock_path, heard_file, spoken_log = sys.argv[1:4]

MODELS = {
    "stt": [{"name": "ggml-small-q5_1", "kind": "stt", "multilingual": True, "size_mb": 190, "allowed": True, "default": True}],
    "voices": [{"name": "pt_BR-faber-medium", "kind": "tts", "lang": "pt-BR", "size_mb": 63, "allowed": True, "default": True}],
    "language": "", "default_stt": "ggml-small-q5_1", "default_voice": "pt_BR-faber-medium", "tts": True,
}


def heard():
    try:
        with open(heard_file, encoding="utf-8") as f:
            return f.read().strip()
    except OSError:
        return ""


def reply(req):
    op = req.get("op")
    rep = {"id": req.get("id", 0), "ok": True}
    if op == "models":
        rep["models"] = MODELS
    elif op == "stop":
        rep["transcript"] = {"text": heard(), "speech": True, "audio_ms": 1200, "stt_ms": 300,
                             "model": req.get("model") or "ggml-small-q5_1", "level": 0.2, "lang": "pt"}
    elif op == "speak":
        with open(spoken_log, "a", encoding="utf-8") as f:
            f.write(json.dumps({"text": req.get("text", ""), "voice": req.get("voice", "")}, ensure_ascii=False) + "\n")
        rep["spoken"] = {"first_audio_ms": 50, "synth_ms": 40, "sentences": 1, "voice": req.get("voice", "")}
    elif op == "status":
        rep["status"] = {"state": "idle", "stt": "ggml-small-q5_1", "tts": "pt_BR-faber-medium", "voice": "pt_BR-faber-medium", "max_hold_s": 30}
    return rep


def serve(conn):
    with conn:
        buf = b""
        while True:
            data = conn.recv(65536)
            if not data:
                return
            buf += data
            while b"\n" in buf:
                line, buf = buf.split(b"\n", 1)
                try:
                    req = json.loads(line)
                except ValueError:
                    continue
                conn.sendall((json.dumps(reply(req)) + "\n").encode())


os.makedirs(os.path.dirname(sock_path), exist_ok=True)
try:
    os.unlink(sock_path)
except OSError:
    pass
srv = socket.socket(socket.AF_UNIX)
srv.bind(sock_path)
os.chmod(sock_path, 0o600)
srv.listen(8)
while True:
    c, _ = srv.accept()
    threading.Thread(target=serve, args=(c,), daemon=True).start()
