#!/bin/bash
# The Voices section of Settings, Voice in a lab VM with SELinux enforcing
# (session user with sudo; PipeWire, basalt-voice, basalt-voice-piper, the
# basalt_shell policy and the voice service installed). It runs a second
# basalt-shelld on its own socket (no compositor, UI check off, as
# test-daemon.sh) and drives it with voices-flow.py like the Settings page:
#
#   1. a fake catalog (/usr/local/share/basalt-voice-lab/catalog): licenses
#      said in plain words, a file that does not match the index (deleted),
#      a missing file, a voice file added and removed, agents refused;
#   2. the real catalog: a Portuguese voice downloaded for the person
#      (cancelled part way and resumed), chosen, tested, removed;
#   3. the voices for everyone (basalt-voice-fetch english-voice and
#      portuguese-voice) tested.
#
# Each Test is recorded from the monitor of a null sink (16 kHz mono WAV in
# OUT_DIR) and checked: length, level, how much of it is speech, and, with
# a multilingual speech model installed, what whisper.cpp hears in it.
# The SELinux denials logged during the run go to OUT_DIR/avc.txt.
#
#   voices-test.sh OUT_DIR [CATALOG_KEY]   (default key pt_BR-faber-medium)
set -u
out=${1:?OUT_DIR}
key=${2:-pt_BR-faber-medium}
mkdir -p "$out"
out=$(cd "$out" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
export XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}
sock=$XDG_RUNTIME_DIR/basalt-shell-test/shell.sock
export BASALT_SHELL_SOCKET=$sock
fakecat=/usr/local/share/basalt-voice-lab/catalog
sink=${VOICE_TEST_SINK:-basalt_lab_null}
whisper=/usr/lib64/basalt-voice/whisper-cli
stt_model=/var/lib/basalt-voice/models/ggml-base-q5_1.bin
# ausearch takes the start as the locale's date and a time.
since_d=$(date +%x) since_t=$(date +%T)
rc=0

# A null sink: what the voice service plays is recorded from its monitor.
pactl list short sinks | grep -q "[[:space:]]$sink[[:space:]]" || pactl load-module module-null-sink sink_name="$sink" >/dev/null
pactl set-default-sink "$sink"
systemctl --user restart basalt-voice.service

daemon() { # daemon start [CATALOG_DIR] | stop: the test daemon, by its unit name
  systemctl --user stop basalt-voices-test.service 2>/dev/null
  systemctl --user reset-failed basalt-voices-test.service 2>/dev/null
  [ "$1" = start ] || return 0
  rm -f "$sock"
  systemd-run --user -q --unit=basalt-voices-test -E BASALT_SHELL_SOCKET="$sock" -E BASALT_SHELL_UI_CHECK=insecure \
    -E BASALT_SHELL_COMPOSITOR=none -E BASALT_SHELL_NO_APPS=1 -E BASALT_SHELL_SKILLS=0 \
    -E XDG_STATE_HOME="$HOME/.local/state/voices-test" ${2:+-E BASALT_VOICE_CATALOG_DIR=$2} /usr/bin/basalt-shelld
  for _ in $(seq 40); do [ -S "$sock" ] && return 0; sleep 0.25; done
  journalctl --user -u basalt-voices-test.service --no-pager | tail -20
  return 1
}

rec() { echo "parecord -d $sink.monitor --rate=16000 --channels=1 --file-format=wav $1"; }

# analyze WAV LANG: length, level, speech seconds, and the transcript.
analyze() {
  local text=""
  if [ -x "$whisper" ] && [ -f "$stt_model" ]; then
    text=$("$whisper" -m "$stt_model" -f "$1" -l "$2" -nt -np -t 4 2>/dev/null | tr -s ' \n' ' ')
  fi
  python3 - "$1" "$2" "$text" <<'PY'
import array, json, math, sys, wave
w = wave.open(sys.argv[1]); rate = w.getframerate()
d = array.array("h"); d.frombytes(w.readframes(w.getnframes()))
win = rate // 50
frames = [d[i:i + win] for i in range(0, len(d) - win, win)]
rms = [math.sqrt(sum(x * x for x in f) / len(f)) / 32768 for f in frames]
speech = sum(1 for r in rms if r > 0.01) / 50
total = math.sqrt(sum(x * x for x in d) / max(1, len(d))) / 32768
ok = speech >= 1.5 and total > 0.005
print(json.dumps({"check": "recorded speech " + sys.argv[1].rsplit("/", 1)[-1], "ok": ok, "lang": sys.argv[2],
                  "seconds": round(len(d) / rate, 2), "speech_seconds": round(speech, 2), "rms": round(total, 4),
                  "peak": round(max(abs(x) for x in d) / 32768, 3) if d else 0, "heard": sys.argv[3].strip()}, ensure_ascii=False))
sys.exit(0 if ok else 1)
PY
}

# 1. The fake catalog: its index and cards are written here (root: under
#    /usr/local/share, where the downloader's domain may read).
tmp=$(mktemp -d)
python3 - "$tmp" <<'PY'
import json, sys
d = sys.argv[1]
rev = "0e65c26a78e9a841beb05f417d0240aca74d38cb"
def voice(key, name, files, q="medium"):
    return {"key": key, "name": name, "language": {"code": "pt_BR", "name_english": "Portuguese", "country_english": "Brazil"},
            "quality": q, "num_speakers": 1, "files": files}
f = "pt/pt_BR/faber/medium/pt_BR-faber-medium"
idx = {
  # A real file of the catalog at the real revision, with a wrong MD5.
  "pt_BR-badsum-medium": voice("pt_BR-badsum-medium", "badsum", {f + ".onnx": {"size_bytes": 63221984, "md5_digest": "0" * 32},
                                                                 f + ".onnx.json": {"size_bytes": 6257, "md5_digest": "0" * 32}}),
  "pt_BR-missing-medium": voice("pt_BR-missing-medium", "missing", {"pt/pt_BR/missing/medium/m.onnx": {"size_bytes": 10, "md5_digest": "1" * 32},
                                                                    "pt/pt_BR/missing/medium/m.onnx.json": {"size_bytes": 10, "md5_digest": "1" * 32}}),
  "pt_BR-restricted-medium": voice("pt_BR-restricted-medium", "restricted", {"x/r.onnx": {"size_bytes": 10, "md5_digest": "2" * 32},
                                                                             "x/r.onnx.json": {"size_bytes": 10, "md5_digest": "2" * 32}}),
  "pt_BR-nocard-low": voice("pt_BR-nocard-low", "nocard", {"x/n.onnx": {"size_bytes": 10, "md5_digest": "3" * 32},
                                                          "x/n.onnx.json": {"size_bytes": 10, "md5_digest": "3" * 32}}, "low"),
}
cards = {"pt_BR-restricted-medium": "## Dataset\n\n* URL: https://example.org/data\n* License: All rights reserved. **Not licensed for commercial use.**\n",
         "pt_BR-badsum-medium": "## Dataset\n\n* License: CC0\n"}
json.dump(idx, open(d + "/voices.json", "w"))
json.dump(cards, open(d + "/model-cards.json", "w"))
open(d + "/REVISION", "w").write("rhasspy/piper-voices %s %s\n" % (rev, "f" * 64))
PY
sudo install -d -m 0755 "$fakecat"
sudo install -m 0644 "$tmp"/voices.json "$tmp"/model-cards.json "$tmp"/REVISION "$fakecat"/
sudo restorecon -R "$(dirname "$fakecat")"
rm -rf "$tmp"
echo "== fake catalog"
daemon start "$fakecat" || exit 1
python3 "$here/voices-flow.py" fake "$HOME/.cache/voices-test" | tee "$out/fake.jsonl" || rc=1
daemon stop

# 2. The real catalog: a voice for the person.
echo "== real catalog: $key"
daemon start || exit 1
python3 "$here/voices-flow.py" real "$key" "$(rec "$out/catalog-$key.wav")" | tee "$out/real.jsonl" || rc=1
analyze "$out/catalog-$key.wav" pt | tee -a "$out/real.jsonl" || rc=1

# 3. The voices for everyone, one command each (the administrator's way;
#    Settings offers the same download).
echo "== voices for everyone"
sudo basalt-voice-fetch english-voice portuguese-voice >/dev/null || rc=1
for v in en_US-ljspeech-medium:en pt_BR-cadu-medium:pt; do
  python3 "$here/voices-flow.py" test "${v%%:*}" "$(rec "$out/${v%%:*}.wav")" | tee -a "$out/system.jsonl" || rc=1
  analyze "$out/${v%%:*}.wav" "${v##*:}" | tee -a "$out/system.jsonl" || rc=1
done
daemon stop

# SELinux: every denial logged during the run.
sudo ausearch -m AVC,USER_AVC,SELINUX_ERR -ts "$since_d" "$since_t" -i >"$out/avc.txt" 2>&1
n=$(grep -c "type=AVC\|type=USER_AVC\|type=SELINUX_ERR" "$out/avc.txt")
echo "{\"check\": \"SELinux denials during the run\", \"ok\": $([ "$n" = 0 ] && echo true || echo false), \"count\": $n, \"enforcing\": \"$(getenforce)\"}" | tee "$out/avc.jsonl"
[ "$n" = 0 ] || rc=1
exit $rc
