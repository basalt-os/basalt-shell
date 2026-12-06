#!/usr/bin/env python3
"""Measure the speech recognizer's vocabulary (basalt-voiced transcribe).

Every sample of make-samples.sh is transcribed at its normal level and
24 dB lower with a faint noise floor, twice: with the prompt basalt-voiced
used before the vocabulary (no extra words) and with the vocabulary the
shell sends (--vocab). Dictation mode, as when someone dictated "teste
de voz do Basalt". Prints a table: the share of samples whose target
words (Basalt, Basalt OS, cotty, Slack) came out spelled right, and the
word error rate.

  bench.py --voiced BIN --samples DIR --vocab "Basalt, Basalt OS, cotty." [--json OUT]

basalt-voiced reads its programs and models from the environment
(BASALT_VOICE_STT_BIN, BASALT_VOICE_STT_MODEL, BASALT_VOICE_VAD_MODEL).
Standard library only.
"""
import argparse
import array
import json
import os
import random
import re
import subprocess
import sys
import tempfile
import wave


def words(s):
    return re.findall(r"[\w']+", s.lower())


def wer(ref, hyp):
    r, h = words(ref), words(hyp)
    d = list(range(len(h) + 1))
    for i in range(1, len(r) + 1):
        prev, d[0] = d[0], i
        for j in range(1, len(h) + 1):
            cur = min(d[j] + 1, d[j - 1] + 1, prev + (r[i - 1] != h[j - 1]))
            prev, d[j] = d[j], cur
    return d[len(h)] / max(1, len(r))


def has(text, target):
    return re.search(r"(?<!\w)" + re.escape(target.lower()) + r"(?!\w)", text.lower()) is not None


def quiet(src, dst, db=24.0, noise_db=-60.0, seed=7):
    """dst: src attenuated by db, plus white noise at noise_db dBFS (RMS)."""
    with wave.open(src) as w:
        params = w.getparams()
        pcm = array.array("h", w.readframes(w.getnframes()))
    gain = 10 ** (-db / 20)
    rnd = random.Random(seed)
    amp = 32767 * 10 ** (noise_db / 20) * 1.7  # uniform noise of that RMS
    out = array.array("h", (max(-32768, min(32767, int(v * gain + rnd.uniform(-amp, amp)))) for v in pcm))
    with wave.open(dst, "wb") as w:
        w.setparams(params)
        w.writeframes(out.tobytes())


def transcribe(voiced, path, lang, extra):
    env = dict(os.environ, BASALT_VOICE_TEST_LANG=lang, BASALT_VOICE_TEST_DICTATION="1", BASALT_VOICE_TEST_NAMES=extra)
    out = subprocess.run([voiced, "transcribe", path], env=env, capture_output=True, text=True, timeout=120)
    if out.returncode != 0:
        raise RuntimeError(out.stderr.strip())
    return json.loads(out.stdout)["text"]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--voiced", required=True)
    ap.add_argument("--samples", required=True)
    ap.add_argument("--vocab", required=True)
    ap.add_argument("--json")
    a = ap.parse_args()
    rows = []
    with open(os.path.join(a.samples, "manifest.tsv")) as f:
        manifest = [line.rstrip("\n").split("\t") for line in f if line.strip()]
    tmp = tempfile.mkdtemp(prefix="vocab-")
    for base, lang, targets, text in manifest:
        src = os.path.join(a.samples, base + ".wav")
        low = os.path.join(tmp, base + ".low.wav")
        quiet(src, low)
        for level, path in (("normal", src), ("low", low)):
            for cond, extra in (("before", ""), ("after", a.vocab)):
                hyp = transcribe(a.voiced, path, lang, extra)
                tg = [t for t in targets.split(",") if t]
                rows.append({"sample": base, "lang": lang, "level": level, "cond": cond, "ref": text, "hyp": hyp,
                             "targets_ok": sum(has(hyp, t) for t in tg), "targets": len(tg), "wer": wer(text, hyp)})
                print(f"{base} {level:6} {cond:6} | {hyp}", file=sys.stderr)
    for f in os.listdir(tmp):
        os.remove(os.path.join(tmp, f))
    os.rmdir(tmp)
    print("| language | level | prompt | target words right | word error rate |")
    print("|---|---|---|---|---|")
    for lang in ("pt", "en"):
        for level in ("normal", "low"):
            for cond in ("before", "after"):
                sel = [r for r in rows if r["lang"] == lang and r["level"] == level and r["cond"] == cond]
                ok, n = sum(r["targets_ok"] for r in sel), sum(r["targets"] for r in sel)
                w = sum(r["wer"] for r in sel) / max(1, len(sel))
                print(f"| {lang} | {level} | {cond} | {ok}/{n} | {w:.1%} |")
    if a.json:
        with open(a.json, "w") as f:
            json.dump(rows, f, ensure_ascii=False, indent=1)


if __name__ == "__main__":
    main()
