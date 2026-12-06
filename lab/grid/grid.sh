#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh: the window
# grid and the window menu at the pointer on a headless sway with two
# outputs, a 2560x1600 panel at 150 % and a 2560x1080 ultrawide at 100 %
# beside it. Keys are real key codes from a virtual keyboard (vkeys), so
# Num Lock on and off is what a keyboard would do; sway's binding events
# say which keysym matched. After each step the window's rectangle from
# sway's IPC is compared with the cell computed here from the outputs and
# the work area, and sway's binding mode must be back to default once a
# sequence ends. Screenshots go to /out/grid-*.png. Exit status 1 when a
# check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
pass=0
fail=0
keeper=""
binds=""

swaysock() { find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | head -1; }
# The shell UI's IPC; the focused control comes from Settings (a program
# of its own) while Settings has the keyboard.
ui() {
  local r=""
  case $1 in focused | focusedRect) r=$(basalt-settings ipc call settings "$1" 2>/dev/null) ;; esac
  [ -z "$r" ] && r=$(qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null)
  [ -n "$r" ] && printf '%s\n' "$r"
  return 0
}
# shellcheck disable=SC2329 # used by the EXIT trap
finish() {
  [ -n "$keeper" ] && kill "$keeper" 2>/dev/null
  [ -n "$binds" ] && kill "$binds" 2>/dev/null
  cp /tmp/session.log /out/grid-session.log 2>/dev/null
  cp /tmp/binds.log /out/grid-bindings.log 2>/dev/null
}
trap finish EXIT
check() {
  local i
  for i in $(seq 1 24); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
}
# vk STEP...: keys with the virtual keyboard (lab/grid/vkeys).
vk() { /tmp/vkeys "$@"; sleep 0.5; }
# Key codes.
SUPER=125 CTRL=29 NUMLOCK=69 ESC=1 RET=28
KP7=71 KP8=72 KP9=73 KP4=75 KP5=76 KP6=77 KP1=79 KP2=80 KP3=81 KP0=82 KPENTER=96 KPPLUS=78 KPMINUS=74
K7=8 KL=38 KM=50 KJ=36
shot() { sleep "${3:-0}"; grim -o "${2:-HEADLESS-1}" "/out/grid-$1.png"; }
mode() { swaymsg -t get_binding_state -r | jq -r .name; }
gstate() { basalt-shell ctl grid.state 2>/dev/null; }
hint() { gstate | jq -r 'if .active then "\(.output) \(.cells.col),\(.cells.row),\(.cells.cols),\(.cells.rows)" else "off" end'; }
tree() { swaymsg -t get_tree -r; }
# The rectangle of window con_id $1: "x y w h".
win_rect() { tree | jq -r --argjson id "$1" '.. | objects | select(.id? == $id) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
wins() { tree | jq '[.. | objects | select(.app_id? == "foot")] | length'; }
foot_ids() { tree | jq -r '[.. | objects | select(.app_id? == "foot") | .id] | join(" ")'; }
out_rect() { swaymsg -t get_outputs -r | jq -r --arg o "$1" '.[] | select(.name == $o) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
ws_rect() { swaymsg -t get_workspaces -r | jq -r --arg o "$1" '.[] | select(.output == $o and .visible) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
# The work area of an output as the shell computes it: sway's workspace
# area (it leaves out the panel and the dock) grown back by the gap,
# inside the output minus the panel.
area() {
  local ox oy ow oh wx wy ww wh x0 y0 x1 y1
  read -r ox oy ow oh <<<"$(out_rect "$1")"
  read -r wx wy ww wh <<<"$(ws_rect "$1")"
  x0=$((wx - gap)); y0=$((wy - gap)); x1=$((wx + ww + gap)); y1=$((wy + wh + gap))
  ((x0 < ox)) && x0=$ox
  ((y0 < oy + panel)) && y0=$((oy + panel))
  ((x1 > ox + ow)) && x1=$((ox + ow))
  ((y1 > oy + oh)) && y1=$((oy + oh))
  echo "$x0 $y0 $((x1 - x0)) $((y1 - y0))"
}
# cell OUTPUT COL ROW COLS ROWS: the rectangle of a span on a 3x3 grid
# (internal/wingrid: cells share the length plus one gap evenly).
cell() {
  local ax ay aw ah n=3
  read -r ax ay aw ah <<<"$(area "$1")"
  local x0=$((ax + $2 * (aw + gap) / n)) x1=$((ax + ($2 + $4) * (aw + gap) / n - gap))
  local y0=$((ay + $3 * (ah + gap) / n)) y1=$((ay + ($3 + $5) * (ah + gap) / n - gap))
  echo "$x0 $y0 $((x1 - x0)) $((y1 - y0))"
}
# near "A B C D" "E F G H": equal within a pixel (fractional scales).
near() {
  local a b i
  read -ra a <<<"$1"; read -ra b <<<"$2"
  [ "${#a[@]}" = 4 ] && [ "${#b[@]}" = 4 ] || return 1
  for i in 0 1 2 3; do
    local d=$((a[i] - b[i]))
    ((d < -1 || d > 1)) && return 1
  done
  return 0
}
# placed NAME OUTPUT COL ROW COLS ROWS: the window is on that span.
placed() {
  local want
  want=$(cell "$2" "$3" "$4" "$5" "$6")
  check 'near "$(win_rect $win)" "$want"' "$1: window $(win_rect "$win") = cell $3,$4 ${5}x$6 of $2 ($want)"
}
# The sequence is over: sway's mode is default again and the hint is gone.
ended() {
  check '[ "$(mode)" = default ] && [ "$(hint)" = off ]' "$1: mode $(mode), hint $(hint)"
}
# The last binding sway ran: "SYMBOL MODS".
lastbind() { tail -1 /tmp/binds.log | jq -r '"\(.binding.symbol) \(.binding.event_state_mask | join("+"))"'; }

export SWAYSOCK
SWAYSOCK=$(swaysock)
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
sleep 1
if ! ui surfaces >/dev/null; then
  echo "FAIL  the shell UI is not running"; tail -40 /tmp/session.log; exit 1
fi
(cd /tmp/src && go build -o /tmp/vkeys ./lab/grid/vkeys) || { echo "FAIL  vkeys did not build"; exit 1; }
swaymsg -m -t subscribe '["binding"]' >/tmp/binds.log 2>&1 &
binds=$!

echo "== Two displays: 2560x1600 at 150 %, 2560x1080 at 100 % beside it"
swaymsg -q output HEADLESS-1 resolution 2560x1600 position 0 0 scale 1.5
swaymsg -q create_output
swaymsg -q output HEADLESS-2 resolution 2560x1080 position 1707 0 scale 1
check '[ "$(swaymsg -t get_outputs -r | jq length)" = 2 ]' "sway has HEADLESS-2 ($(out_rect HEADLESS-1) and $(out_rect HEADLESS-2))"
swaymsg -q focus output HEADLESS-1
check '[ -n "$(ws_rect HEADLESS-2)" ]' "a workspace on HEADLESS-2"
panel=40
read -r gap _ <<<"$(ws_rect HEADLESS-1)"
read -r ox _ <<<"$(out_rect HEADLESS-1)"
gap=$((gap - ox))
echo "   gap $gap, work areas: HEADLESS-1 $(area HEADLESS-1), HEADLESS-2 $(area HEADLESS-2)"
swaymsg -q exec foot
check '[ "$(wins)" = 1 ]' "a terminal"
win=$(foot_ids)
sleep 1
orig=$(win_rect "$win")
echo "   terminal $win at $orig"

echo "== Num Lock off: Super+7 (KP_Home) puts the window on the top left cell"
vk +$SUPER $KP7 -$SUPER
check '[ "$(mode)" = basalt-grid ]' "sway is in the basalt-grid mode while the sequence lasts"
check '[ "$(hint)" = "HEADLESS-1 0,0,1,1" ]' "the hint shows the cell ($(hint))"
shot 01-cell HEADLESS-1
placed "Super+KP_Home" HEADLESS-1 0 0 1 1
check '[[ "$(lastbind)" == "KP_Home Mod4" ]]' "sway matched KP_Home with Super only ($(lastbind))"
sleep 1.6
ended "1.2 s later, Super released and nothing else pressed: the sequence ends by itself"
# The daemon checks a new floating window in its first 4 s and moves it
# inside sway's workspace area (inset by the gaps); a window the shell
# placed must stay where it was put.
sleep 2.5
placed "still there after a new window's first seconds" HEADLESS-1 0 0 1 1

echo "== Super held: a second digit extends (Num Lock off)"
/tmp/vkeys +$SUPER $KP7 s300 $KP9 s2500 -$SUPER &
vkp=$!
check '[ "$(hint)" = "HEADLESS-1 0,0,3,1" ]' "7 then 9: the hint shows the top row"
shot 02-top-row HEADLESS-1
placed "7 then 9" HEADLESS-1 0 0 3 1
wait "$vkp"
ended "after the timeout"
for s in "$KP4 $KP6 0 1 3 1" "$KP7 $KP1 0 0 1 3" "$KP1 $KP9 0 0 3 3" "$KP7 $KP5 0 0 2 2" "$KP3 $KP5 1 1 2 2"; do
  read -r a b c r w h <<<"$s"
  vk +$SUPER "$a" s150 "$b" -$SUPER
  placed "keys $a then $b" HEADLESS-1 "$c" "$r" "$w" "$h"
done
ended "and the last sequence ends"

echo "== Super released between two digits: a new cell, not a span"
vk +$SUPER $KP9 -$SUPER s200 +$SUPER $KP1 -$SUPER
placed "Super+9, release, Super+1 within the timeout" HEADLESS-1 0 2 1 1
check '[ "$(hint)" = "HEADLESS-1 0,2,1,1" ]' "the hint shows only the new cell ($(hint))"
sleep 1.6

echo "== Num Lock: each keysym form on its own"
# sway matches a binding on the key's first level too (KP_Up whatever Num
# Lock says) and leaves locked modifiers out of bindings, so to see each
# form work alone the other one is unbound for a moment (in the default
# mode, where the first digit is pressed). Over IPC a binding's commands
# are quoted, or sway would split them at the comma, and bindsym goes to
# the current mode, so the sequence has ended first.
nbinds() { wc -l </tmp/binds.log; }
vk +$SUPER $KP0 -$SUPER
swaymsg -q 'mode default'
swaymsg -q 'unbindsym Mod4+KP_Up'
n=$(nbinds)
vk +$SUPER $KP8 -$SUPER
check '[ "$(nbinds)" = "$n" ] && near "$(win_rect $win)" "$orig"' "KP_Up unbound, Num Lock off: Super+8 does nothing (the key is KP_Up)"
vk $NUMLOCK +$SUPER $KP8 -$SUPER
placed "KP_Up unbound, Num Lock on: Super+8 (KP_8, Mod2 locked) still places" HEADLESS-1 1 0 1 1
check '[[ "$(lastbind)" == "KP_8 Mod4" ]]' "sway matched KP_8 ($(lastbind))"
sleep 1.6
swaymsg -q 'mode default'
swaymsg -q 'bindsym Mod4+KP_Up "mode basalt-grid, exec basalt-shell-ui ipc call shell grid 8"'
vk +$SUPER $KP0 -$SUPER
swaymsg -q 'unbindsym Mod4+KP_8'
vk +$SUPER $KP8 -$SUPER
placed "KP_8 unbound, Num Lock off: Super+8 (KP_Up) places" HEADLESS-1 1 0 1 1
check '[[ "$(lastbind)" == "KP_Up Mod4" ]]' "sway matched KP_Up ($(lastbind))"
sleep 1.6
swaymsg -q 'mode default'
swaymsg -q 'bindsym Mod4+KP_8 "mode basalt-grid, exec basalt-shell-ui ipc call shell grid 8"'
vk $NUMLOCK +$SUPER $KP8 s150 $KP2 -$SUPER
placed "Num Lock on, both forms bound, 8 then 2: the middle column" HEADLESS-1 1 0 1 3
sleep 1.6
ended "Num Lock on"

echo "== Restore, maximize, wider and narrower"
vk +$SUPER $KP0 -$SUPER
check 'near "$(win_rect $win)" "$orig"' "Super+KP_0 restores the size before the grid ($(win_rect "$win"), was $orig)"
ended "KP_0 leaves no sequence"
vk +$SUPER $KPENTER -$SUPER
check 'near "$(win_rect $win)" "$(area HEADLESS-1)"' "Super+KP_Enter maximizes to the work area ($(win_rect "$win"))"
vk +$SUPER $KPENTER -$SUPER
check 'near "$(win_rect $win)" "$orig"' "Super+KP_Enter again restores ($(win_rect "$win"))"
vk +$SUPER $KP9 -$SUPER s200 +$SUPER $KPPLUS -$SUPER
placed "Super+9, then Super+plus: one column wider, toward the left" HEADLESS-1 1 0 2 1
vk +$SUPER $KPMINUS -$SUPER
placed "Super+minus: back to one column at the right edge" HEADLESS-1 2 0 1 1
sleep 1.6
ended "plus and minus"

echo "== No keypad: Super+Ctrl with 7 8 9 / U I O / J K L, off until turned on"
before_rect=$(win_rect "$win")
vk +$SUPER +$CTRL $KL -$CTRL -$SUPER
sleep 0.5
check '[ "$(win_rect $win)" = "$before_rect" ] && [ "$(mode)" = default ]' "off by default: Super+Ctrl+L leaves the window and the mode alone"
ui setGridLetterKeys true >/dev/null
check 'grep -q "Mod4+Ctrl+l" ~/.config/basalt-shell/grid/sway.conf 2>/dev/null' "turned on: the managed include has the keys"
vk +$SUPER +$CTRL $K7 s150 $KL -$CTRL -$SUPER
placed "Super+Ctrl+7 then L: the whole area" HEADLESS-1 0 0 3 3
vk +$SUPER +$CTRL $KM -$CTRL -$SUPER
check 'near "$(win_rect $win)" "$orig"' "Super+Ctrl+M restores ($(win_rect "$win"))"
ended "Super+Ctrl"
ui setGridLetterKeys false >/dev/null
check '! grep -q "bindsym" ~/.config/basalt-shell/grid/sway.conf' "turned off again: the include has no keys"
sleep 0.5
before_rect=$(win_rect "$win")
vk +$SUPER +$CTRL $KJ -$CTRL -$SUPER
sleep 0.5
check '[ "$(win_rect $win)" = "$before_rect" ] && [ "$(mode)" = default ]' "off: Super+Ctrl+J does nothing"

echo "== Never stuck in the mode"
vk +$SUPER $KP5 -$SUPER
check '[ "$(mode)" = basalt-grid ]' "Super+5: in the mode"
vk $ESC
check '[ "$(mode)" = default ]' "Escape leaves it at once"
vk +$SUPER $KP5 -$SUPER
before=$(wins)
vk +$SUPER $RET -$SUPER
check '[ "$(wins)" = $((before + 1)) ]' "Super+Return right after a sequence still opens a terminal (the Super press left the mode)"
check '[ "$(mode)" = default ]' "and the mode is default"
for id in $(foot_ids); do [ "$id" != "$win" ] && swaymsg -q "[con_id=$id] kill"; done
check '[ "$(wins)" = 1 ]' "the extra terminal closed"
swaymsg -q "[con_id=$win] focus"
# The sequence interrupted halfway: Super held, a digit, and the
# keyboard goes away (vkeys exits without releasing).
vk +$SUPER $KP7
sleep 1.8
ended "a sequence cut off with Super still down"
vk +$SUPER $RET -$SUPER
check '[ "$(wins)" = 2 ]' "and Super+Return works after it"
for id in $(foot_ids); do [ "$id" != "$win" ] && swaymsg -q "[con_id=$id] kill"; done
swaymsg -q "[con_id=$win] focus"

echo "== The ultrawide at 100 %"
swaymsg -q "[con_id=$win] move container to output HEADLESS-2"
swaymsg -q "[con_id=$win] focus"
sleep 0.5
/tmp/vkeys +$SUPER $KP9 s300 $KP6 s2500 -$SUPER &
vkp=$!
check '[ "$(hint)" = "HEADLESS-2 2,0,1,2" ]' "9 then 6 on HEADLESS-2: the hint there ($(hint))"
shot 03-ultrawide HEADLESS-2
placed "9 then 6 on the ultrawide" HEADLESS-2 2 0 1 2
wait "$vkp"
vk +$SUPER $KP1 s150 $KP9 -$SUPER
placed "1 then 9 on the ultrawide: its whole work area" HEADLESS-2 0 0 3 3
sleep 1.6
ended "on the ultrawide"

echo "== The window menu at the pointer (a right click on sway's title bar)"
# Tiled, the terminal gets sway's title bar (sway grants client-side
# decorations only to floating windows).
swaymsg -q "[con_id=$win] move container to output HEADLESS-1"
swaymsg -q "[con_id=$win] floating disable"
swaymsg -q "[con_id=$win] focus"
sleep 1
# menu_at X Y: a right click there, then the menu's card "x y w h".
menu_at() {
  swaymsg -q "seat - cursor set $1 $2"; sleep 0.3
  swaymsg -q "seat - cursor press button3"; sleep 0.1
  swaymsg -q "seat - cursor release button3"; sleep 1
}
# on_output "x y w h" OUTPUT: the card is whole on that output.
on_output() {
  local cx cy cw ch ox oy ow oh
  read -r cx cy cw ch <<<"$1"; read -r ox oy ow oh <<<"$(out_rect "$2")"
  [ -n "$cx" ] && ((cx >= ox && cy >= oy && cx + cw <= ox + ow && cy + ch <= oy + oh))
}
# at_pointer "x y w h" PX PY: a corner of the card at the pointer.
at_pointer() {
  local cx cy cw ch
  read -r cx cy cw ch <<<"$1"
  [ -n "$cx" ] || return 1
  local dx=$((cx - $2)) dx2=$((cx + cw - $2)) dy=$((cy - $3)) dy2=$((cy + ch - $3))
  { ((dx >= -1 && dx <= 1)) || ((dx2 >= -1 && dx2 <= 1)); } && { ((dy >= -1 && dy <= 1)) || ((dy2 >= -1 && dy2 <= 1)); }
}
title_point() {
  tree | jq -r --argjson id "$win" '.. | objects | select(.id? == $id) | "\(.rect.x + (.rect.width / 3 | floor)) \(.rect.y - ((.deco_rect.height / 2) | floor))"'
}
read -r px py <<<"$(title_point)"
echo "   title bar point $px,$py (window $(win_rect "$win"))"
menu_at "$px" "$py"
check '[[ $(ui surfaces) == *windowmenu* ]]' "a right click on the title bar opens the window menu"
card=$(ui windowMenuRect)
check 'at_pointer "$(ui windowMenuRect)" $px $py' "the menu opens at the pointer: card $card, pointer $px,$py"
check 'on_output "$(ui windowMenuRect)" HEADLESS-1' "whole on HEADLESS-1 ($(out_rect HEADLESS-1))"
shot 04-menu-pointer HEADLESS-1
ui close >/dev/null; sleep 0.5

echo "== Near the right edge of the ultrawide: the menu flips left"
swaymsg -q "[con_id=$win] move container to output HEADLESS-2"
swaymsg -q "[con_id=$win] focus"
sleep 1
read -r ox _ ow _ <<<"$(out_rect HEADLESS-2)"
read -r _ py <<<"$(title_point)"
px=$((ox + ow - 30))
menu_at "$px" "$py"
card=$(ui windowMenuRect)
check 'at_pointer "$(ui windowMenuRect)" $px $py' "at the pointer: card $card, pointer $px,$py"
check 'on_output "$(ui windowMenuRect)" HEADLESS-2' "whole on HEADLESS-2 ($(out_rect HEADLESS-2))"
shot 05-menu-flipped HEADLESS-2
ui close >/dev/null; sleep 0.5

echo "== From the keyboard: under the title bar, and the grid picker"
# Floating again, as windows are by default (it draws its own title bar).
swaymsg -q "[con_id=$win] floating enable"
sleep 1
vk +$SUPER +56 57 -56 -$SUPER
check '[[ $(ui surfaces) == *windowmenu* ]]' "Super+Alt+Space opens the window menu"
read -r wx wy _ <<<"$(win_rect "$win")"
card=$(ui windowMenuRect)
check 'on_output "$(ui windowMenuRect)" HEADLESS-2' "whole on HEADLESS-2: card $card, window at $wx,$wy"
for _ in $(seq 1 12); do
  [[ $(ui focused) == window-menu-grid-* ]] && break
  vk 108
done
check '[[ $(ui focused) == window-menu-grid-0-0 ]]' "Down reaches the grid ($(ui focused))"
vk 106 106
check '[[ $(ui focused) == window-menu-grid-2-0 ]]' "Right, Right: the top right cell ($(ui focused))"
shot 06-menu-picker HEADLESS-2
vk $RET
placed "Return on the top right cell of the picker" HEADLESS-2 2 0 1 1
echo "   the shell sees it at $(basalt-shell ctl toplevels | jq -r --arg id "$win" '.[] | select(.id == $id) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height) \(.state // "")"')"
ended "the picker"

echo "== Settings, Keyboard, Shortcuts: the grid's and the dock's keys refuse while a shortcut records"
# A key sway binds never reaches the recording page: the grid key tells
# the page instead (Ui.keyRecorder), the sequence ends at once and the
# Settings window is not moved; Super+Alt+1 does not start the dock's
# first app.
ui settingsPage keyboard >/dev/null
sleep 2
focused_con() { tree | jq -r '.. | objects | select(.focused? == true) | .id' | head -1; }
setwin=$(focused_con)
check '[ -n "$setwin" ] && [ -n "$(win_rect "$setwin")" ]' "the Settings window has the focus ($setwin at $(win_rect "$setwin"))"
for _ in $(seq 1 60); do
  [ "$(ui focused)" = shortcut-keys-screenshot.region ] && break
  vk 15
done
check '[ "$(ui focused)" = shortcut-keys-screenshot.region ]' "Tab reaches the area shortcut's keys"
before_rect=$(win_rect "$setwin")
vk $RET
vk +$SUPER $KP7 -$SUPER
sleep 0.5
shot 07-record-grid-refused HEADLESS-2
check '[ "$(win_rect "$setwin")" = "$before_rect" ]' "Super+KP_7 while recording: the Settings window stays ($before_rect)"
check '[ "$(hint)" = off ] && [ "$(mode)" = default ]' "the sequence ended at once: no hint, sway in the default mode"
check '[ "$(ui focused)" = shortcut-keys-screenshot.region ]' "recording stopped, the focus is back on the row's keys"
check '! grep -q KP ~/.config/basalt/shortcuts.conf 2>/dev/null' "nothing was saved"
napps() { tree | jq '[.. | objects | select(.pid? != null and (.type? == "con" or .type? == "floating_con"))] | length'; }
nwin=$(napps)
vk $RET
vk +$SUPER +56 2 -56 -$SUPER
sleep 2
check '[ "$(napps)" = "$nwin" ]' "Super+Alt+1 while recording: no dock app started ($nwin windows)"
check '[ "$(ui focused)" = shortcut-keys-screenshot.region ]' "and the recording stopped"
vk +$CTRL 17 -$CTRL
sleep 0.5

echo
echo "passed $pass, failed $fail"
[ "$fail" = 0 ]
