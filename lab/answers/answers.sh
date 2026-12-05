#!/bin/bash
# Inside the container of lab/answers/run.sh (systemd as init, the user
# basalt's manager running). As root: installs the shell staged by run.sh
# (/stage) and the system assistant's `basalt` with its Portuguese
# catalog (/assistant), then drives a desktop session of basalt the way
# the owner uses it: the desktop in English, speech and answers in
# Brazilian Portuguese. A stand-in for the voice service (fakevoice.py)
# hears what the lab wrote and logs what would be spoken; everything else
# is real (sway on its headless backend, the shell, its daemon, Settings,
# GNOME Text Editor as the app with a text field, the input method).
# Screenshots go to /out/answers-*.png; exit status 1 when a check fails.
set -uo pipefail
export LANG=C.UTF-8
uid=1000
rt=/run/user/$uid
pass=0
fail=0
lab=/tmp/lab

say() { printf '%s\n' "$*"; }
ok() { pass=$((pass + 1)); say "ok    $*"; }
bad() { fail=$((fail + 1)); say "FAIL  $*"; }
check() {
  for _ in $(seq 1 "${3:-40}"); do
    if eval "$1"; then ok "$2"; return 0; fi
    sleep 0.25
  done
  bad "$2"
  return 1
}

SLANG=en_US.UTF-8
U() { runuser -u basalt -- env XDG_RUNTIME_DIR=$rt DBUS_SESSION_BUS_ADDRESS=unix:path=$rt/bus HOME=/home/basalt LANG=$SLANG "$@"; }
swaysock() { find "$rt" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | sort | head -1; }
S() { U env WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" "$@"; }
ui() { S basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
sw() { S swaymsg "$@"; }
uctl() { U systemctl --user "$@"; }
shot() { sleep "${2:-1.5}"; S grim -o HEADLESS-1 "$lab/answers-$1.png" && cp "$lab/answers-$1.png" /out/; }
key() { S wtype -k "$1"; sleep 0.4; }
audit() { U sh -c 'cat "${XDG_STATE_HOME:-$HOME/.local/state}"/basalt-shell/audit.jsonl' 2>/dev/null; }
spoken() { cat "$lab/spoken.log" 2>/dev/null; }
spoken_n() { spoken | wc -l; }
focused_app() { sw -t get_tree -r | jq -r '[.. | objects | select(.focused? == true and (.type? == "con" or .type? == "floating_con"))][0].app_id // ""'; }
voice_state() { ui surfaces >/dev/null; }

install_stage() {
  local stage=$1 f
  (cd "$stage" && find . -type f -printf '%P\n') | while read -r f; do
    install -D -m "$(stat -c %a "$stage/$f")" "$stage/$f" "/$f.basalt-new" && mv -f "/$f.basalt-new" "/$f"
  done
}

# say_it TEXT: the person holds Super+V, says TEXT and lets go.
say_it() {
  printf '%s\n' "$1" >"$lab/heard"
  ui voice press >/dev/null
  sleep 1.2
  ui voice release >/dev/null
}

say "== install"
install_stage /stage
install -m 0755 /assistant/basalt /usr/bin/basalt
install -D -m 0644 /assistant/locale/pt_BR/LC_MESSAGES/basalt-assistant.mo /usr/share/locale/pt_BR/LC_MESSAGES/basalt-assistant.mo
# The system voice's license label, as basalt-voice's manifest gives it.
install -d /usr/share/basalt-voice
printf '# name url sha256 license size\npt_BR-faber-medium https://example.org/faber 0 cc0-data 1\n' >/usr/share/basalt-voice/models.manifest
mkdir -p "$lab" && chown basalt:basalt "$lab" && chmod 0755 "$lab"
# Placeholders where /etc/basalt/voice.conf and the stand-in say the
# models are (the stand-in never reads them): push to talk then takes its
# normal path instead of offering the download.
install -d /var/lib/basalt-voice/models
for f in ggml-base.en.bin ggml-small-q5_1.bin ggml-silero-v5.1.2.bin pt_BR-faber-medium.onnx pt_BR-faber-medium.onnx.json; do
  echo placeholder >"/var/lib/basalt-voice/models/$f"
done
check '[ -x /usr/bin/basalt-shelld ] && basalt answer --json --lang pt-BR -- "Que horas são?" | grep -q "\"matched\":true"' "the shell and the assistant's everyday answers are installed"

say "== the person's settings: an English desktop, speech and answers in Portuguese"
install -d -o basalt -g basalt /home/basalt/.config /home/basalt/.config/basalt
cat >/home/basalt/.config/basalt/voice-and-assistant.conf <<'CONF'
[speech]
language = pt-BR
model = ggml-small-q5_1
[answers]
language = pt-BR
spoken = yes
[voices]
pt = pt_BR-faber-medium
CONF
chown basalt:basalt /home/basalt/.config/basalt/voice-and-assistant.conf

say "== session"
# The voice service is the lab's stand-in (no microphone, no models).
uctl mask basalt-voice.service >/dev/null 2>&1
U systemd-run --user --quiet --unit=lab-fakevoice --collect /usr/bin/python3 /src/lab/answers/fakevoice.py \
  "$rt/basalt-voice/voice.sock" "$lab/heard" "$lab/spoken.log"
check "[ -S $rt/basalt-voice/voice.sock ]" "the voice service's stand-in listens"
U systemd-run --user --quiet --unit=basalt-answers-session --collect \
  -E WLR_BACKENDS=headless -E WLR_RENDERER=pixman -E WLR_LIBINPUT_NO_DEVICES=1 -E WLR_HEADLESS_OUTPUTS=1 \
  -E LIBGL_ALWAYS_SOFTWARE=1 -E BASALT_SHELL_WEAK=1 -E LANG=$SLANG \
  /usr/bin/basalt-session sway
if ! check '[ -S $rt/wayland-1 ] && ui surfaces >/dev/null' "the desktop session is up (sway, headless backend, $SLANG)" 160; then
  U journalctl --user --no-pager -n 60 2>/dev/null | sed 's/^/      /'
  exit 1
fi
sw -q output HEADLESS-1 resolution 1600x1000 position 0 0 scale 1
S wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
sleep 2

say "== 1. typed: Que horas são?"
ui toggle commandbar >/dev/null; sleep 1
S wtype "Que horas são?"; key Return
check 'audit | grep -q "\"commandbar.answer\""' "the command bar asked the system assistant (activity: commandbar.answer)"
check 'audit | grep "\"commandbar.answer\"" | grep -q "\"intent\":\"time\""' "the record keeps the kind of question (time)"
audit | grep '"commandbar.answer"' | grep -q 'São [0-9]' && bad "the answer itself is in the activity log" || ok "the answer itself is not in the activity log"
shot 1-typed-que-horas
ui close >/dev/null; sleep 0.5

say "== 2. typed: something it does not do (a note, not an error)"
ui toggle commandbar >/dev/null; sleep 1
S wtype "quem ganhou o jogo ontem"; key Return
sleep 2
shot 2-typed-refusal
ui close >/dev/null; sleep 0.5

say "== 3. spoken: Que horas são?"
n=$(spoken_n)
say_it "Que horas são?"
if ! check '[ "$(spoken_n)" -gt '"$n"' ]' "an answer was spoken" 60; then
  say "      (ipc: $(S basalt-shell-ui ipc call shell voice press 2>&1 | head -3))"
  U journalctl --user --no-pager -n 25 -u basalt-shelld.service -u basalt-shell-ui.service 2>/dev/null | grep -iv "ipc-client" | sed 's/^/      /'
fi
last=$(spoken | tail -1)
say "      spoken: $last"
grep -Eq '"text": "(São|É) [0-9]' <<<"$last" && ok "the spoken sentence is the assistant's (São HH:MM. / É 01:MM.)" || bad "spoken: $last"
shot 3-spoken-que-horas 0.5
ui close >/dev/null; sleep 0.5

say "== 4. spoken, something it does not do: only the first sentence is said"
n=$(spoken_n)
say_it "quem ganhou o jogo ontem"
check '[ "$(spoken_n)" -gt '"$n"' ]' "a refusal was spoken" 60
last=$(spoken | tail -1)
say "      spoken: $last"
grep -q 'por exemplo\|\\"' <<<"$last" && bad "the examples were spoken: $last" || ok "only the first sentence was spoken"
sleep 3
ui close >/dev/null; sleep 0.5

say "== 5. dictation into a text field, then Ask the assistant instead (Super+Shift+A)"
S gnome-text-editor --new-window >/dev/null 2>&1 &
check 'sw -q "[app_id=org.gnome.TextEditor] focus" >/dev/null 2>&1; [ "$(focused_app)" = org.gnome.TextEditor ]' "GNOME Text Editor has the focus" 160
sleep 3
n=$(spoken_n)
say_it "Que horas são?"
check 'audit | grep -q "dictation shown for confirmation"' "the words became a dictation (a text field has the focus)" 60
shot 5a-dictation-card 1
# The key binding of the card's button.
S wtype -M logo -M shift a -m shift -m logo
check 'audit | grep -q "dictation sent to the assistant instead"' "Super+Shift+A sent the dictation's words to the assistant (recorded)"
check '[ "$(spoken_n)" -gt '"$n"' ]' "answered and spoken, without hearing the words again" 60
say "      spoken: $(spoken | tail -1)"
shot 5b-ask-instead 0.5
sleep 3

say "== 6. the setting: with a text field focused, ask the assistant"
sed -i 's/^\[answers\]/focused_field = assistant\n[answers]/' /home/basalt/.config/basalt/voice-and-assistant.conf
touch -d '+2 seconds' /home/basalt/.config/basalt/voice-and-assistant.conf
sw -q '[app_id=org.gnome.TextEditor] focus'; sleep 1
n=$(spoken_n)
say_it "Que horas são?"
check '[ "$(spoken_n)" -gt '"$n"' ]' "with the setting, the words went to the assistant (no dictation card)" 60
sed -i '/^focused_field/d' /home/basalt/.config/basalt/voice-and-assistant.conf
sleep 3

say "== 7. Settings, Voice: one language (English desktop, Portuguese answers)"
ui close >/dev/null
sw -q '[app_id=org.gnome.TextEditor] kill' >/dev/null 2>&1
ui settingsPage voice >/dev/null
sleep 6
shot 7a-settings-voice 1
# The whole page at once: a tall output and a tall Settings window.
sw -q output HEADLESS-1 resolution 1600x4200
sw -q '[title="Settings"] floating enable, resize set 1400 4100, move position 100 50' >/dev/null 2>&1
shot 7b-settings-voice-whole 3
sw -q output HEADLESS-1 resolution 1600x1000

say "== 8. an older assistant without basalt answer: today's path, no error, asked once"
ui close >/dev/null
printf '#!/bin/sh\necho "basalt: unknown command \\"$1\\" (basalt help)" >&2\nexit 1\n' >/usr/bin/basalt
before=$(audit | grep -c '"commandbar.answer"')
for i in 1 2; do
  ui toggle commandbar >/dev/null; sleep 1
  S wtype "Que horas são?"; key Return; sleep 2
  [ "$i" = 1 ] && shot 8-old-basalt 0.5
  ui close >/dev/null; sleep 0.5
done
[ "$(audit | grep -c '"commandbar.answer"')" = "$before" ] && ok "no everyday answer without the subcommand" || bad "an answer without the subcommand"

say "== logs"
U journalctl --user -u basalt-shell-ui.service --no-pager 2>/dev/null | grep -E 'Binding loop|activeFocusOnTab|Cannot open' | head -5 >"$lab/warnings.txt"
if [ -s "$lab/warnings.txt" ]; then say "      warnings:"; sed 's/^/        /' "$lab/warnings.txt"; else ok "no binding loop, activeFocusOnTab or Cannot open warnings in the UI's log"; fi
cp "$lab/spoken.log" /out/answers-spoken.log 2>/dev/null
audit | grep -E '"commandbar\.(ask|answer)"|"voice"' >/out/answers-activity.jsonl
say "== $pass passed, $fail failed"
[ "$fail" = 0 ]
