#!/bin/bash
# Inside the test container, after fake-up.sh and lab/keyboard/session.sh:
# Bluetooth against the fake BlueZ. The panel's item, quick settings' tile
# and its list, the popover, Settings, Bluetooth (scan, pair with each
# method, connect, forget) and the pairing sheet, driven with the keyboard
# (wtype); the daemon (basalt-shell ctl, an agent's view), the shell's IPC
# and the fake's log say what happened. Screenshots go to /out/bt-*.png.
# Exit status 1 when a check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
pass=0
fail=0
keeper=""

swaysock() { find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | head -1; }
ui() {
  local r=""
  case $1 in focused | focusedRect) r=$(basalt-settings ipc call settings "$1" 2>/dev/null) ;; esac
  [ -z "$r" ] && r=$(qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null)
  [ -n "$r" ] && printf '%s\n' "$r"
  return 0
}
shellfocus() { qs -p "$qml" ipc --any-display call shell focused 2>/dev/null; }
start_keeper() {
  wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
  keeper=$!
  sleep 1
}
trap '[ -n "$keeper" ] && kill $keeper 2>/dev/null; cp /tmp/session.log /out/bt-session.log 2>/dev/null; cp /tmp/btbus/fake.log /out/bt-fake.log 2>/dev/null' EXIT
k() {
  local spec
  for spec in "$@"; do
    local mods=() key=$spec
    while [[ $key == *+* ]]; do mods+=("${key%%+*}"); key=${key#*+}; done
    local args=()
    for m in "${mods[@]}"; do args+=(-M "$m"); done
    args+=(-k "$key")
    for m in "${mods[@]}"; do args+=(-m "$m"); done
    wtype "${args[@]}"
    sleep 0.4
  done
}
shot() { sleep 0.8; grim -o HEADLESS-1 "/out/bt-$1.png"; }
check() {
  local i
  for i in $(seq 1 30); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
}
# once CMD TEXT: one try (for reach, which presses keys itself).
once() { if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; else fail=$((fail + 1)); echo "FAIL  $2"; fi; }
# reach NAME [KEY] [GETTER]: press KEY (Tab) until NAME has the keyboard.
reach() {
  local i get=${3:-ui}
  for i in $(seq 1 60); do
    if [ "$get" = shell ]; then [[ $(shellfocus) == "$1" ]] && return 0
    else [[ $(ui focused) == "$1" ]] && return 0; fi
    k "${2:-Tab}"
  done
  return 1
}
# The agent's view (basalt-shell runs as an agent client).
status() { basalt-shell ctl bluetooth.status 2>/dev/null; }
activity() { tail -n 80 "${XDG_STATE_HOME:-$HOME/.local/state}/basalt-shell-headless/audit.jsonl" 2>/dev/null; }
fake() { echo "$*" >/tmp/btbus/cmd; }
dev() { echo "dev_$(echo "$1" | tr : _)"; }

export SWAYSOCK
SWAYSOCK=$(swaysock)
start_keeper
if ! ui surfaces >/dev/null; then
  echo "FAIL  the shell UI is not running"; tail -40 /tmp/session.log; exit 1
fi

echo "== The panel and what agents read"
check '[[ $(ui btState) == "on connected=1 paired=2" ]]' "the shell follows the fake BlueZ: $(ui btState)"
check '[ "$(status | jq -r ".on and .available and .adapter")" = true ] && [ "$(status | jq -r .connected.audio)" = 1 ]' "an agent reads on, one audio device connected"
check '! status | grep -cE "Studio|AA:BB|AA_BB" >/dev/null' "an agent reads no device name or address: $(status | tr -d '\n ')"
check '! basalt-shell ctl bluetooth.state >/dev/null 2>&1' "an agent cannot read the full state"
check '[[ $(basalt-shell ctl bluetooth.pair "{\"device\":\"$(dev AA:BB:CC:00:00:03)\"}" 2>&1) == *"only the shell UI"* ]]' "an agent cannot pair"
check '[[ $(basalt-shell ctl bluetooth.power "{\"on\":false}" 2>&1) == *"only the shell UI"* ]]' "an agent cannot turn Bluetooth off"
check '[[ $(basalt-shell ctl bluetooth.answer "{\"id\":\"bt-1\",\"accept\":true}" 2>&1) == *"only the shell UI"* ]]' "an agent cannot answer a pairing question"
shot 01-panel

echo "== Quick settings: the tile and its list"
ui toggle quicksettings >/dev/null
check '[[ $(ui surfaces) == *quicksettings* ]]' "quick settings open"
reach quick-bluetooth Right shell
check '[ "$(shellfocus)" = quick-bluetooth ]' "the Bluetooth tile is reached with the arrows"
shot 02-quick-tile
k Menu
once 'reach bt-power Tab shell' "the Menu key shows the paired devices under the tiles (the list's switch reached with Tab)"
shot 03-quick-list
k Tab
check '[[ $(shellfocus) == "bt-dev:$(dev AA:BB:CC:00:00:01)" ]]' "the headphones' row is next ($(shellfocus))"
k Return
check '[[ $(ui btState) == "on connected=0 paired=2" ]]' "Return on the connected headphones disconnects them"
k Return
check '[[ $(ui btState) == "on connected=1 paired=2" ]]' "Return again connects them"
k Escape
check '[[ $(ui surfaces) != *quicksettings* ]]' "Escape closes quick settings"

echo "== The popover (built only while open)"
ui toggle bluetooth >/dev/null
check '[[ $(ui surfaces) == *bluetooth* ]]' "the Bluetooth popover opens"
check '[ "$(shellfocus)" = bt-power ]' "its focus starts on the switch"
shot 04-popover
k Tab
once 'reach "bt-dev:$(dev AA:BB:CC:00:00:02)" Down shell' "Down reaches the mouse's row"
k Return
check 'activity | grep "bluetooth.connect" | grep -q "\"ok\":false"' "connecting the mouse that is out of range fails and is recorded"
shot 05-popover-error
k Escape
check '[[ $(ui surfaces) != *bluetooth* ]]' "Escape closes the popover"

echo "== Settings, Bluetooth: scan and pair with each method"
ui settingsPage bluetooth >/dev/null
check '[[ $(ui surfaces) == *"page:bluetooth"* ]]' "Settings opens on Bluetooth"
check 'basalt-settings ipc call settings page | grep -q bluetooth' "the Settings program shows the page"
sleep 1.5
shot 06-settings
# Numeric comparison: the sheet opens on Cancel; Right, then Return pairs.
k Return
once 'reach "bt-settings-pair:$(dev AA:BB:CC:00:00:03)"' "Pair on the phone is reached with Tab"
k Return
check '[[ $(ui btQuestion) == "confirm 482193" ]]' "the shell's sheet asks to compare 482193"
check '[ "$(shellfocus)" = bt-question-no ]' "the sheet opens on Cancel"
shot 07-confirm
k Right
sleep 0.8
k Return
check '[ -z "$(ui btQuestion)" ]' "the sheet closes"
check '[[ $(ui btState) == "on connected=2 paired=3" ]]' "the phone is paired and connected ($(ui btState))"
check '! activity | grep -c 482193 >/dev/null' "the code is in no activity record"
# Passkey: typed in the sheet's field.
once 'reach "bt-settings-pair:$(dev AA:BB:CC:00:00:04)"' "Pair on the keyboard is reached"
k Return
check '[[ $(ui btQuestion) == "passkey "* ]]' "the sheet asks for the keyboard's passkey"
check '[ "$(shellfocus)" = bt-code ]' "its field has the focus"
k Return
check '[[ $(ui btQuestion) == "passkey "* ]]' "Return in the empty field does nothing"
sleep 0.8
wtype 271828
shot 08-passkey
k Return
check '[[ $(ui btState) == *"paired=4" ]]' "the keyboard is paired with the passkey typed"
# A code to type on the other device: shown until pairing ends.
once 'reach "bt-settings-pair:$(dev AA:BB:CC:00:00:06)"' "Pair on the band is reached"
k Return
check '[[ $(ui btQuestion) == "display-passkey 090210" ]]' "the sheet shows 090210 to type on the band"
shot 09-display
check '[ -z "$(ui btQuestion)" ]' "it closes when the band finishes pairing"
check '[[ $(ui btState) == *"paired=5" ]]' "the band is paired"
shot 10-settings-paired

echo "== A device that asks by itself"
fake incoming AA:BB:CC:00:00:05
check '[[ $(ui btQuestion) == "authorize "* ]]' "an incoming pairing asks the person"
check '[ "$(shellfocus)" = bt-question-no ]' "the sheet opens on Don't allow"
shot 11-incoming
k Return
check 'grep -q "incoming AA:BB:CC:00:00:05 allowed=false" /tmp/btbus/fake.log' "Return refuses it"
fake service AA:BB:CC:00:00:02 00001124-0000-1000-8000-00805f9b34fb
check '[[ $(ui btQuestion) == "service "* ]]' "a service asked by a device that is not trusted asks the person"
shot 12-service
k Escape
check 'grep -q "service AA:BB:CC:00:00:02 allowed=false" /tmp/btbus/fake.log' "Escape refuses it"

echo "== Forget, trust, off"
once 'reach "bt-settings-connect:$(dev AA:BB:CC:00:00:02)"' "the mouse's row is reached with Tab"
k Right
check '[[ $(ui focused) == "bt-settings-more:$(dev AA:BB:CC:00:00:02)" ]]' "Right goes to its More button"
k Return
once 'reach "bt-settings-trust:$(dev AA:BB:CC:00:00:02)"' "More shows trust and forget"
k Right
check '[[ $(ui focused) == "bt-settings-forget:$(dev AA:BB:CC:00:00:02)" ]]' "Right goes to Forget this device"
k Return
check '[ "$(ui focused)" = bt-settings-forget-no ]' "the question asks first, on Keep"
shot 13-forget
k Right Return
check '[[ $(ui btState) == *"paired=4" ]]' "the mouse is forgotten ($(ui btState))"
check 'activity | grep -q "\"bluetooth.forget\""' "forgetting is recorded with the device for the person"
check '! basalt-shell ctl activity "{\"n\":200}" | grep -cE "Travel Mouse|Pixel Phone" >/dev/null' "an agent reads the records without device names"
basalt-settings ipc call settings close >/dev/null 2>&1
sleep 1
ui toggle bluetooth >/dev/null
sleep 0.8
check '[ "$(shellfocus)" = bt-power ]' "the popover again, on its switch"
k Return
check '[[ $(ui btState) == "off "* ]]' "the switch turns Bluetooth off"
check '[ "$(status | jq -r .on)" = false ]' "agents read it off"
shot 14-off
k Return
check '[[ $(ui btState) == "on "* ]]' "and on again"
k Escape

echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
