#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh (lab/dock/run.sh
# runs it in a session of its own after dock.sh): the dock's hover highlight and the name beside an
# icon when the pointer jumps. A virtual pointer (lab/dock/vpointer move)
# sends one absolute motion per point, as a fast flick or a touchpad does,
# and sway's own seat cursor warps the same way. After each jump the shell
# says which icons show the highlight (ipc dockHovered) and which name is
# shown (ipc dockTip): only the icon under the pointer, or none.
#
# Cases: a jump from one icon to another (next to it and far away, both
# ways), a jump off the dock, a window opening under the pointer, and the
# dock hiding (auto hide) while a name is shown. Exit status 1 when a
# check fails.
set -uo pipefail
# The headless container's session (lab/keyboard/session.sh) unless the
# environment already names one: in a lab VM, run it in the person's
# session (XDG_RUNTIME_DIR, WAYLAND_DISPLAY, SWAYSOCK, BASALT_SHELL_SOCKET
# set) with a vpointer built beforehand (VPOINTER=path).
export LANG=C.UTF-8
if [ -d /tmp/stage/usr/bin ]; then
  # The container's headless session (the image's own XDG_RUNTIME_DIR is
  # not the session's).
  export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1
  export PATH=/tmp/stage/usr/bin:$PATH BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
  export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
  unset SWAYSOCK
fi
export WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-wayland-1}
vpointer=${VPOINTER:-/tmp/vpointer}
pass=0
fail=0
keeper=""

# The shell's IPC; what Settings' pages hold is asked there (a program of
# its own).
ui() {
  local r=""
  [ "$1" = focused ] && r=$(basalt-settings ipc call settings focused 2>/dev/null)
  [ -z "$r" ] && r=$(basalt-shell-ui ipc call shell "$@" 2>/dev/null)
  [ -n "$r" ] && printf '%s\n' "$r"
  return 0
}
# k KEY...: wtype presses each key (modifiers as ctrl+w).
k() {
  local spec
  for spec in "$@"; do
    local mods=() key=$spec args=()
    while [[ $key == *+* ]]; do mods+=("${key%%+*}"); key=${key#*+}; done
    for m in "${mods[@]}"; do args+=(-M "$m"); done
    args+=(-k "$key")
    for m in "${mods[@]}"; do args+=(-m "$m"); done
    wtype "${args[@]}"
    sleep 0.45
  done
}
# reach E2E [KEY]: press KEY (Tab) until that control has the keyboard.
reach() {
  local i
  for i in $(seq 1 30); do
    [[ $(ui focused) == "$1" ]] && return 0
    k "${2:-Tab}"
  done
  return 1
}
# visibility always|autohide: Settings, Dock, with the keyboard.
visibility() {
  ui settingsPage dock >/dev/null; sleep 1.5
  if [ "$1" = autohide ]; then reach dock-vis-always; k Right; else reach dock-vis-autohide; k Left; fi
  k Return; sleep 0.8
  k ctrl+w; sleep 0.6
}
trap '[ -n "$keeper" ] && kill $keeper 2>/dev/null' EXIT
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
export SWAYSOCK
SWAYSOCK=${SWAYSOCK:-$(find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' | head -1)}
# The layout's size and the dock's output (the first one with a dock).
read -r W H <<<"$(swaymsg -t get_outputs -r | jq -r '[.[] | select(.active)] | "\(map(.rect.x + .rect.width) | max) \(map(.rect.y + .rect.height) | max)"')"
out=$(ui dockIcons | awk 'NR == 1 { print $1 }')
read -r ox oy ow oh <<<"$(swaymsg -t get_outputs -r | jq -r --arg o "$out" '.[] | select(.name == $o) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"')"
# A point on that output's desktop, away from the dock and the panel, and
# one on its bottom edge.
cx=$((ox + ow / 2)) cy=$((oy + oh * 2 / 5)) by=$((oy + oh - 1))

check() {
  local i
  for i in $(seq 1 12); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2 (hovered: '$(hovered)', name: '$(tipname)')"
}
icon() { ui dockIcons | awk -v s="$out" -v id="$1" '$1 == s && $2 == id { print $3, $4; exit }'; }
ids() { ui dockIcons | awk -v s="$out" '$1 == s { print $2 }'; }
hovered() { ui dockHovered | awk '{ print $2 }' | paste -sd' '; }
tipname() { ui dockTip | cut -d' ' -f2-; }
name_of() { basalt-shell ctl dock.state 2>/dev/null | jq -r --arg id "$1" '(.items[] | select(.id == $id) | .name) // "Show applications"'; }
# jump X Y [X Y]...: one motion per point (virtual pointer).
jump() { "$vpointer" move "$W" "$H" "$@"; sleep 0.4; }
warp() { swaymsg -q "seat - cursor set $1 $2"; sleep 0.4; }
# only ID: the highlight and the name are that icon's alone.
only() {
  want_id=$1 want_name=$(name_of "$1")
  check '[ "$(hovered)" = "$want_id" ] && [ "$(tipname)" = "$want_name" ]' "$2: only $1 highlighted, its name ($want_name) shown"
}
none() { check '[ -z "$(hovered)" ] && [ -z "$(tipname)" ]' "$1: no icon highlighted, no name"; }

if [ ! -x "$vpointer" ]; then
  (cd /tmp/src && go build -o "$vpointer" ./lab/dock/vpointer) || { echo "FAIL  vpointer did not build"; exit 1; }
fi
mapfile -t all < <(ids)
# A fresh session pins the terminal only: Text Editor running gives a
# third icon.
if [ "${#all[@]}" -lt 3 ]; then
  swaymsg -q exec gnome-text-editor
  for _ in $(seq 1 40); do
    mapfile -t all < <(ids)
    [ "${#all[@]}" -ge 3 ] && break
    sleep 0.25
  done
fi
if [ "${#all[@]}" -lt 3 ]; then echo "FAIL  fewer than three dock icons: ${all[*]}"; exit 1; fi
first=${all[0]} second=${all[1]} last=${all[-1]}
echo "icons: ${all[*]}"
read -r x1 y1 <<<"$(icon "$first")"
read -r x2 y2 <<<"$(icon "$second")"
read -r xl yl <<<"$(icon "$last")"

echo "== A jump from one icon to another"
jump "$cx" "$cy"
none "the pointer on the desktop"
jump "$x1" "$y1"
only "$first" "on the first icon"
jump "$x2" "$y2"
only "$second" "one jump to the next icon"
jump "$xl" "$yl"
only "$last" "one jump to the last icon"
jump "$x1" "$y1"
only "$first" "one jump back to the first icon"
jump "$x2" "$y2" "$xl" "$yl" "$x1" "$y1" "$xl" "$yl"
only "$last" "four jumps in a row"
warp "$x1" "$y1"
only "$first" "sway's cursor warped to the first icon"
warp "$xl" "$yl"
only "$last" "warped to the last icon"

echo "== A jump off the dock"
jump "$x2" "$y2"
only "$second" "on an icon"
jump "$cx" "$cy"
none "one jump to the desktop"
jump "$x2" "$y2" "$cx" "$cy"
none "on an icon and off again"
# Off through the screen edge under the dock (outside the strip's input).
jump "$x1" "$y1" "$((ox + 3))" "$((by - 1))"
none "one jump to the screen's corner"
warp "$x2" "$y2"
warp "$cx" "$cy"
none "sway's cursor warped off the dock"

echo "== A window opening under the pointer"
feet() { swaymsg -t get_tree -r | jq '[.. | objects | select(.app_id? == "foot")] | length'; }
jump "$cx" "$cy"
n=$(feet)
swaymsg -q exec foot
check '[ "$(feet)" -gt "$n" ]' "a terminal opened under the pointer"
sleep 0.6
none "a window under the pointer"
jump "$x1" "$y1"
only "$first" "back on the first icon"
swaymsg -q exec foot
sleep 1.2
only "$first" "a window opening while the pointer rests on an icon"
jump "$cx" "$cy"
none "then off the dock"

echo "== The dock hiding while a name is shown"
visibility autohide
check '[ "$(basalt-shell ctl dock.state | jq -r .visibility)" = autohide ]' "auto hide on"
swaymsg -q "[app_id=\"foot\"] floating enable, move absolute position $ox $((oy + oh / 2)), resize set $ow $((oh / 2))"
jump "$cx" "$cy"
check '[ "$(ui docks)" = "$out:hidden" ]' "a window over it: hidden"
jump "$x1" "$by"
check '[ "$(ui docks)" = "$out:shown" ]' "the pointer at the edge: shown"
jump "$x1" "$y1"
only "$first" "on the first icon of the revealed dock"
jump "$cx" "$cy"
check '[ "$(ui docks)" = "$out:hidden" ]' "one jump away: hidden"
none "hidden"
jump "$xl" "$by"
check '[ "$(ui docks)" = "$out:shown" ]' "revealed again at another icon"
jump "$xl" "$yl"
only "$last" "the last icon, not the first"
visibility always
check '[ "$(basalt-shell ctl dock.state | jq -r .visibility)" = always ]' "back to always visible"
jump "$cx" "$cy"

echo
echo "hover: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
