#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh: the window
# grid never leaves the desktop stuck. Two outputs as on a laptop with an
# external monitor (2560x1600 at 150 %, 2560x1080 at 100 % beside it),
# two terminals side by side on the first. Each grid key sequence below is
# pressed the way it happens by accident while typing (Super+Ctrl+J with
# Super held, released early or late, Ctrl released first, key repeat,
# twice in a row, every digit and its keypad forms, over the shell's own
# surfaces, right after a window maps); 2 s later:
#   - sway's binding mode is default,
#   - the daemon shows no hint and the UI has no grid surface mapped,
#   - a click on the other terminal focuses it, and a click back too,
#   - Alt+Tab moves the focus (a binding of the default mode).
# The daemon's watchdog is checked too: sway put back into the grid's mode
# by hand, with no key that ends it, is in the default mode again within
# 2 s and the daemon logs it. Exit status 1 when a check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
log=${SESSION_LOG:-/tmp/session.log}
pass=0
fail=0
keeper=""
binds=""

swaysock() { find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | head -1; }
ui() { qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null; }
# shellcheck disable=SC2329 # used by the EXIT trap
finish() {
  [ -n "$keeper" ] && kill "$keeper" 2>/dev/null
  [ -n "$binds" ] && kill "$binds" 2>/dev/null
  cp "$log" /out/stuck-session.log 2>/dev/null
  cp /tmp/binds.log /out/stuck-bindings.log 2>/dev/null
}
trap finish EXIT
check() {
  local i
  for i in $(seq 1 "${TRIES:-12}"); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return 0; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
  return 1
}
vk() { /tmp/vkeys "$@"; }
SUPER=125 CTRL=29 ALT=56 TAB=15 ESC=1 PRINT=99
KP1=79 KP2=80 KP3=81 KP4=75 KP5=76 KP6=77 KP7=71 KP8=72 KP9=73 KP0=82 KPENTER=96 KPPLUS=78 KPMINUS=74 NUMLOCK=69
K7=8 K8=9 K9=10 KU=22 KI=23 KO=24 KJ=36 KK=37 KL=38 KM=50
KA=30 KS=31 KD=32 KF=33
mode() { swaymsg -t get_binding_state -r | jq -r .name; }
hint() { basalt-shell ctl grid.state 2>/dev/null | jq -r 'if .active then "on" else "off" end'; }
overlay() {
  local o
  o=$(ui gridOverlay)
  # An older UI without the lab's call says "Function not found".
  case $o in "" | *"not found"*) echo none ;; *) echo "$o" ;; esac
}
tree() { swaymsg -t get_tree -r; }
focused() { tree | jq -r '.. | objects | select(.focused? == true) | .id' | head -1; }
center() { tree | jq -r --argjson id "$1" '.. | objects | select(.id? == $id) | "\(.rect.x + (.rect.width / 2 | floor)) \(.rect.y + (.rect.height / 2 | floor))"'; }
click_on() {
  local x y
  read -r x y <<<"$(center "$1")"
  swaymsg -q "seat - cursor set $x $y"
  sleep 0.1
  swaymsg -q "seat - cursor press button1"
  sleep 0.05
  swaymsg -q "seat - cursor release button1"
}
foot_ids() { tree | jq -r '[.. | objects | select(.app_id? == "foot") | .id] | join(" ")'; }

# side_by_side: the two terminals back where they were (a grid key moved
# the focused one, maybe over the other), the first one focused.
# A window the grid placed can keep its size against a resize from IPC,
# so each one is restored with the grid's own key first (Super+KP_0: back
# to its size from before the grid; nothing for a window never placed).
side_by_side() {
  local w
  for w in "$b" "$a"; do
    swaymsg -q "[con_id=$w] focus"
    vk +$SUPER $KP0 -$SUPER
  done
  sleep 0.3
  swaymsg -q "[con_id=$a] resize set 600 400"
  swaymsg -q "[con_id=$a] move position 40 80"
  swaymsg -q "[con_id=$b] resize set 600 400"
  swaymsg -q "[con_id=$b] move position 800 80"
  swaymsg -q "[con_id=$a] focus"
  sleep 0.3
}
# free NAME: the desktop is usable again 2 s after a sequence. The mode
# and the hint are read first, as they are 2 s after the keys; then the
# windows are put side by side so a click lands on the one it aims at.
free() {
  sleep 2
  check '[ "$(mode)" = default ]' "$1: binding mode $(mode)"
  check '[ "$(hint)" = off ] && [ "$(overlay)" = none ]' "$1: no hint (daemon $(hint), UI surface $(overlay))"
  side_by_side
  click_on "$b"
  check '[ "$(focused)" = "$b" ]' "$1: a click focuses the other window ($(focused))"
  click_on "$a"
  check '[ "$(focused)" = "$a" ]' "$1: and a click back ($(focused))"
  vk +$ALT $TAB -$ALT
  check '[ "$(focused)" = "$b" ]' "$1: Alt+Tab moves the focus ($(focused))"
  side_by_side
}

export SWAYSOCK
SWAYSOCK=$(swaysock)
# The session's bus (the notification below): the daemon's.
dpid=$(pgrep -x basalt-shelld | head -1)
[ -n "$dpid" ] && eval "export $(tr '\0' '\n' <"/proc/$dpid/environ" | grep '^DBUS_SESSION_BUS_ADDRESS=' | sed "s/=\(.*\)/='\1'/")"
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
sleep 1
if ! ui surfaces >/dev/null; then
  echo "FAIL  the shell UI is not running"; tail -40 /tmp/session.log; exit 1
fi
(cd /tmp/src && go build -o /tmp/vkeys ./lab/grid/vkeys) || { echo "FAIL  vkeys did not build"; exit 1; }
swaymsg -m -t subscribe '["binding"]' >/tmp/binds.log 2>&1 &
binds=$!

echo "== Two displays at different scales, two terminals side by side"
swaymsg -q output HEADLESS-1 resolution 2560x1600 position 0 0 scale 1.5
[ "$(swaymsg -t get_outputs -r | jq length)" -ge 2 ] || swaymsg -q create_output
swaymsg -q output HEADLESS-2 resolution 2560x1080 position 1707 0 scale 1
swaymsg -q focus output HEADLESS-1
swaymsg -q exec foot
check '[ "$(foot_ids | wc -w)" = 1 ]' "a first terminal"
a=$(foot_ids)
swaymsg -q exec foot
check '[ "$(foot_ids | wc -w)" = 2 ]' "a second terminal"
b=$(foot_ids | tr ' ' '\n' | grep -vx "$a")
side_by_side
free "before any grid key"

echo "== Super+Ctrl and letters are off by default"
rect_of() { tree | jq -r --argjson id "$1" '.. | objects | select(.id? == $id) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
before=$(rect_of "$a")
vk $KA +$SUPER +$CTRL $KJ -$CTRL -$SUPER $KD
sleep 0.5
check '[ "$(rect_of "$a")" = "$before" ] && [ "$(mode)" = default ] && [ "$(hint)" = off ]' "off: Super+Ctrl+J while typing leaves the window ($(rect_of "$a")), the mode and the hint alone"
ui setGridLetterKeys true >/dev/null
sleep 1
check 'grep -q "Mod4+Ctrl+j" ~/.config/basalt-shell/grid/sway.conf 2>/dev/null' "turned on for the rest of this lab"

echo "== While the hint is up: clicks and keys reach the windows under it"
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
check '[ "$(overlay)" = HEADLESS-1 ]' "the hint's surface is mapped on HEADLESS-1 ($(overlay))"
click_on "$b"
TRIES=2 check '[ "$(focused)" = "$b" ]' "a click under the hint focuses the other window ($(focused))"
free "a click during the hint"

echo "== Super+Ctrl+J while typing"
vk $KA $KS +$SUPER +$CTRL $KJ -$CTRL -$SUPER $KD $KF
free "typing, Super+Ctrl+J, Ctrl released first, typing on"
vk $KA +$SUPER +$CTRL $KJ -$SUPER -$CTRL $KD
free "Super released first"
vk +$CTRL +$SUPER +$KJ -$SUPER -$KJ -$CTRL $KD
free "Super released before J"
vk +$SUPER +$CTRL $KJ -$CTRL s2500 -$SUPER
free "Super held 2.5 s after"
vk +$SUPER +$CTRL $KJ s100 $KJ -$CTRL -$SUPER
free "J twice"
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER s300 +$SUPER +$CTRL $KJ -$CTRL -$SUPER
free "Super+Ctrl+J twice in a row"
vk +$SUPER +$CTRL +$KJ s1500 -$KJ -$CTRL -$SUPER
free "J held (key repeat)"
vk +$SUPER +$CTRL $KJ -$SUPER $KK $KL -$CTRL
free "Ctrl+K and Ctrl+L right after (as in an editor)"
vk +$SUPER +$CTRL $KJ -$CTRL $KA $KS -$SUPER
free "letters with Super still held"

echo "== Every digit, Super+Ctrl and the keypad"
for k in $K7 $K8 $K9 $KU $KI $KO $KJ $KK $KL $KM; do
  vk +$SUPER +$CTRL "$k" -$CTRL -$SUPER
  free "Super+Ctrl+key $k"
done
for k in $KP1 $KP2 $KP3 $KP4 $KP5 $KP6 $KP7 $KP8 $KP9 $KP0 $KPPLUS $KPMINUS; do
  vk +$SUPER "$k" -$SUPER
  free "Super+keypad $k"
done
# Enter maximizes (the window then covers the other one): twice, so it is
# restored before the clicks.
vk +$SUPER $KPENTER -$SUPER s300 +$SUPER $KPENTER -$SUPER
free "Super+keypad Enter, twice"
vk $NUMLOCK +$SUPER $KP7 s100 $KP3 -$SUPER $NUMLOCK
free "Num Lock on, 7 then 3"

echo "== Over the shell's own surfaces"
ui toggle quicksettings >/dev/null; sleep 0.5
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
ui close >/dev/null
free "quick settings open"
ui toggle launcher >/dev/null; sleep 0.5
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
ui close >/dev/null
free "launcher open"
gdbus call --session --dest org.freedesktop.Notifications --object-path /org/freedesktop/Notifications \
  --method org.freedesktop.Notifications.Notify lab 0 "" "A notification" "over the grid" '[]' '{}' 5000 >/dev/null 2>&1
sleep 0.5
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
free "a notification on screen"
vk $PRINT; sleep 1.5
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
vk $ESC; sleep 1
free "the screenshot tool open"

echo "== Right after a window maps"
swaymsg -q exec foot
sleep 0.15
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
sleep 1
for id in $(foot_ids); do [ "$id" != "$a" ] && [ "$id" != "$b" ] && swaymsg -q "[con_id=$id] kill"; done
swaymsg -q "[con_id=$a] focus"
free "a new window mapping"

echo "== The daemon's watchdog"
# sway in the grid's mode with no key sequence going on (as when the key
# never reached the daemon): the watchdog leaves it.
swaymsg -q 'mode "basalt-grid"'
free "the mode entered with no key sequence"
check 'grep -q "grid watchdog" "$log"' "the watchdog wrote it to the log"

echo
echo "passed $pass, failed $fail"
[ "$fail" = 0 ]
