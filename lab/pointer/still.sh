#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh: the pointer
# stays where the person left it. Two headless outputs laid out like a
# laptop with a monitor (HEADLESS-1 2560x1600 at 150 %, HEADLESS-2
# 2560x1080 at 100 % to its right, at the first one's logical width),
# windows on both, one ending exactly at the boundary. Each click (sway's
# seat cursor, or a virtual pointer for drags) is followed by a reading of
# the pointer's position (lab/pointer/where): a click on the dock, the
# panel's window list, a title bar, the window menu, an application's own
# maximize and minimize, a shell surface closing, a window closing by
# itself, must leave the pointer where the click put it.
#
# MOUSE_WARPING=output (or container) sets sway's mouse_warping at the
# start, to show what the checks catch with sway's default.
# Exit status 1 when a check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
pass=0
fail=0
keeper=""
pids=()

swaysock() { find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | head -1; }
ui() { qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null; }
cleanup() {
  [ -n "$keeper" ] && kill "$keeper" 2>/dev/null
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null; done
  cp /tmp/session.log /out/pointer-session.log 2>/dev/null
}
trap cleanup EXIT
ok() { pass=$((pass + 1)); echo "ok    $*"; }
bad() { fail=$((fail + 1)); echo "FAIL  $*"; }
check() {
  for _ in $(seq 1 24); do
    if eval "$1"; then ok "$2"; return; fi
    sleep 0.25
  done
  bad "$2"
}
tree() { swaymsg -t get_tree -r; }
focused_app() { tree | jq -r '[.. | objects | select(.focused? == true and .pid? != null)][0].app_id // ""'; }
con() { tree | jq -r --arg a "$1" '[.. | objects | select(.app_id? == $a)][0]'; }
out_rect() { swaymsg -t get_outputs -r | jq -r --arg o "$1" '.[] | select(.name == $o) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
output_of() { tree | jq -r --arg a "$1" '.nodes[] | select(.type == "output") | select([.. | objects | select(.app_id? == $a)] | length > 0) | .name' | head -1; }
# Where the pointer is, in the layout: "X Y" (two decimals).
pos() {
  local name sx sy ox oy
  read -r name sx sy < <(/tmp/where 2>>/tmp/where.err) || true
  [ -z "${name:-}" ] && { echo "unknown"; return; }
  read -r ox oy _ _ <<<"$(out_rect "$name")"
  awk -v a="$ox" -v b="$sx" -v c="$oy" -v d="$sy" 'BEGIN { printf "%.2f %.2f\n", a + b, c + d }'
}
at() { swaymsg -q "seat - cursor set $1 $2"; sleep 0.3; }
press() { swaymsg -q "seat - cursor press ${1:-button1}"; sleep 0.1; swaymsg -q "seat - cursor release ${1:-button1}"; }
# click X Y [BUTTON]: the pointer to X,Y, a click, time for the shell to act.
click() { at "$1" "$2"; press "${3:-button1}"; sleep 1.2; }
# stays NAME X Y: the pointer is still at X,Y (within a pixel).
stays() {
  local got
  got=$(pos)
  if [ "$got" != unknown ] && awk -v g="$got" -v x="$2" -v y="$3" 'BEGIN { split(g, p, " "); dx = p[1] - x; dy = p[2] - y; exit !(dx * dx <= 1 && dy * dy <= 1) }'; then
    ok "$1: the pointer stays at $2,$3"
  else
    bad "$1: the pointer was put at $2,$3 and is now at $got"
  fi
}
# probe NAME KIND ID: a lab window (lab/windows/wlprobe) on the focused
# output; commands go to /tmp/NAME.in.
probe() {
  rm -f "/tmp/$1.in"; mkfifo "/tmp/$1.in"
  /tmp/wlprobe -kind "$2" -app-id "$3" -w 600 -h 400 <"/tmp/$1.in" >"/tmp/$1.out" 2>&1 &
  pids+=($!)
  eval "exec {fd_$1}>/tmp/$1.in"
  check "[ \"\$(con $3)\" != null ]" "the window $3 opened"
}
tell() { local fd="fd_$1"; echo "$2" >&"${!fd}"; sleep 1; }
focus_app() { swaymsg -q "[app_id=$1] focus"; sleep 0.4; }
# The title bar of a window with sway's bar: its center, or X given.
title_at() {
  tree | jq -r --arg a "$1" --arg x "${2:-}" '[.. | objects | select(.app_id? == $a)][0] |
    "\(if $x == "" then .rect.x + .rect.width / 2 | floor else $x end) \(.rect.y - .deco_rect.height / 2 | floor)"'
}
icon() { ui dockIcons | awk -v s="$1" -v id="$2" '$1 == s && $2 == id { print $3, $4; exit }'; }
task() { ui panelTasks | awk -v s="$1" -v id="$2" '$1 == s && $2 == id { print $3, $4; exit }'; }

export SWAYSOCK
SWAYSOCK=$(swaysock)
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
if ! ui surfaces >/dev/null; then
  echo "FAIL  the shell UI is not running"; tail -40 /tmp/session.log; exit 1
fi
(cd /tmp/src && go build -o /tmp/where ./lab/pointer/where && go build -o /tmp/wlprobe ./lab/windows/wlprobe && go build -o /tmp/vpointer ./lab/dock/vpointer) || { echo "FAIL  the lab tools did not build"; exit 1; }
if [ -n "${MOUSE_WARPING:-}" ]; then
  swaymsg -q "mouse_warping $MOUSE_WARPING"
  echo "   (sway's mouse_warping set to $MOUSE_WARPING for this run)"
fi

echo "== Two displays: 150 % and 100 %, side by side"
swaymsg -q output HEADLESS-1 resolution 2560x1600 position 0 0 scale 1.5
swaymsg -q create_output
read -r _ _ w1 h1 <<<"$(out_rect HEADLESS-1)"
swaymsg -q output HEADLESS-2 resolution 2560x1080 position "$w1" 0 scale 1
check '[ "$(out_rect HEADLESS-2)" = "$w1 0 2560 1080" ]' "HEADLESS-1 is ${w1}x${h1}, HEADLESS-2 starts at x=$w1"
check '[[ $(ui panels) == "panels=HEADLESS-1,HEADLESS-2"* ]]' "a panel on each display ($(ui panels))"
check '[ "$(ui docks)" = "HEADLESS-1:shown HEADLESS-2:shown" ]' "a dock on each display"
at 300 300
check '[ "$(pos)" = "300.00 300.00" ]' "the probe reads the pointer on HEADLESS-1 ($(pos))"
at $((w1 + 500)) 400
check '[ "$(pos)" = "$((w1 + 500)).00 400.00" ]' "and on HEADLESS-2 ($(pos))"

echo "== Windows on both displays"
swaymsg -q focus output HEADLESS-2
swaymsg -q exec foot
check '[ "$(con foot)" != null ]' "a terminal on HEADLESS-2"
check '[ "$(output_of foot)" = HEADLESS-2 ]' "foot is on HEADLESS-2"
swaymsg -q focus output HEADLESS-1
probe edge server lab-edge
# Where a window the shell maximized on the 150 % display ends: at the
# boundary between the displays.
swaymsg -q "[app_id=lab-edge] resize set width $((w1 - 80)) px height $((h1 - 80)) px, move absolute position 40 px 40 px"
check '[ "$(con lab-edge | jq -r ".rect.x + .rect.width")" = "$((w1 - 40))" ]' "lab-edge (sway's title bar) ends 40 px before the boundary"
probe csd client lab-csd
check '[ "$(output_of lab-csd)" = HEADLESS-1 ]' "lab-csd (its own title bar) is on HEADLESS-1"

echo "== The dock: an app whose window is on the other display"
# The person's case: the terminal's window is on HEADLESS-2, a click on
# its icon in HEADLESS-1's dock gives it the focus.
focus_app lab-edge
xy=$(icon HEADLESS-1 foot)
if [ -n "$xy" ]; then
  # shellcheck disable=SC2086 # "X Y"
  click $xy
  check '[ "$(focused_app)" = foot ]' "the click focused foot"
  # shellcheck disable=SC2086
  stays "dock icon on HEADLESS-1, window on HEADLESS-2" $xy
else
  bad "no foot icon in HEADLESS-1's dock: $(ui dockIcons | tr '\n' ';')"
fi
# And back: foot's icon in HEADLESS-2's dock while it is focused minimizes
# it, the focus goes to the window under it.
xy=$(icon HEADLESS-2 foot)
if [ -n "$xy" ]; then
  # shellcheck disable=SC2086
  click $xy
  # shellcheck disable=SC2086
  stays "dock icon of the focused window (minimize)" $xy
  # shellcheck disable=SC2086
  click $xy
  # shellcheck disable=SC2086
  stays "dock icon of a minimized window (restore)" $xy
  check '[ "$(output_of foot)" = HEADLESS-2 ]' "foot came back on HEADLESS-2 ($(output_of foot))"
fi
focus_app lab-edge
xy=$(icon HEADLESS-2 foot)
if [ -n "$xy" ]; then
  # shellcheck disable=SC2086
  click $xy
  # shellcheck disable=SC2086
  stays "dock icon on HEADLESS-2, focus coming from HEADLESS-1" $xy
fi

echo "== The panel's window list"
focus_app foot
xy=$(task HEADLESS-1 "$(con lab-csd | jq -r .id)")
if [ -n "$xy" ]; then
  # shellcheck disable=SC2086
  click $xy
  check '[ "$(focused_app)" = lab-csd ]' "the entry focused lab-csd"
  # shellcheck disable=SC2086
  stays "panel entry on HEADLESS-1, focus coming from HEADLESS-2" $xy
  # shellcheck disable=SC2086
  click $xy
  # shellcheck disable=SC2086
  stays "panel entry of the focused window (minimize)" $xy
  focus_app foot
  xy=$(task HEADLESS-1 "$(con lab-csd | jq -r .id)")
  # shellcheck disable=SC2086
  click $xy
  # shellcheck disable=SC2086
  stays "panel entry of a minimized window (restore)" $xy
else
  bad "no entry of lab-csd in HEADLESS-1's panel: $(ui panelTasks | tr '\n' ';')"
fi
# foot, minimized from HEADLESS-2, listed in HEADLESS-1's panel too.
focus_app foot
swaymsg -q "[app_id=foot] move scratchpad"
sleep 0.6
focus_app lab-edge
xy=$(task HEADLESS-1 "$(tree | jq -r '[.. | objects | select(.app_id? == "foot")][0].id')")
if [ -n "$xy" ]; then
  # shellcheck disable=SC2086
  click $xy
  # shellcheck disable=SC2086
  stays "panel entry on HEADLESS-1 of a window minimized from HEADLESS-2" $xy
fi
# Put foot back on HEADLESS-2 for what follows.
swaymsg -q "[app_id=foot] move container to output HEADLESS-2"
sleep 0.5

echo "== Title bars"
focus_app foot
read -r tx ty <<<"$(title_at lab-edge)"
click "$tx" "$ty"
check '[ "$(focused_app)" = lab-edge ]' "a left click on lab-edge's title bar focused it"
stays "left click on a title bar, focus coming from HEADLESS-2" "$tx" "$ty"
focus_app foot
read -r tx ty <<<"$(title_at lab-edge $((w1 - 45)))"
click "$tx" "$ty"
stays "left click at the right end of a title bar, next to the boundary" "$tx" "$ty"
focus_app foot
read -r tx ty <<<"$(title_at lab-edge)"
click "$tx" "$ty" button3
check '[ -n "$(ui windowMenuRect)" ]' "a right click opens the window menu"
stays "right click on a title bar (the window menu opens)" "$tx" "$ty"
wtype -k Escape; sleep 0.8
check '[ -z "$(ui windowMenuRect)" ]' "Escape closes the menu"
stays "the window menu closed with Escape" "$tx" "$ty"
focus_app foot
click "$tx" "$ty" button3
click 200 $((h1 - 300))
stays "the window menu closed by a click outside it" 200 $((h1 - 300))
# A drag of the title bar, with a virtual pointer (sway's seat cursor
# moves no window while a button is held).
focus_app foot
read -r tx ty <<<"$(title_at lab-edge)"
read -r lw lh <<<"$(swaymsg -t get_outputs -r | jq -r '"\(map(.rect.x + .rect.width) | max) \(map(.rect.y + .rect.height) | max)"')"
/tmp/vpointer "$lw" "$lh" "$tx" "$ty" $((tx - 200)) $((ty + 100)) 16
sleep 1.2
stays "a title bar dragged" $((tx - 200)) $((ty + 100))
swaymsg -q "[app_id=lab-edge] move absolute position 40 px 40 px"
# A middle click closes a window: the focus goes to another one.
swaymsg -q focus output HEADLESS-1
probe tmp1 server lab-tmp1
focus_app foot
focus_app lab-tmp1
read -r tx ty <<<"$(title_at lab-tmp1)"
click "$tx" "$ty" button2
check '[ "$(con lab-tmp1)" = null ]' "a middle click on the title bar closed lab-tmp1"
stays "middle click on a title bar (the window closes)" "$tx" "$ty"

echo "== What applications ask on a click of their own buttons"
# The window list's restore showed lab-csd on the focused display: back
# on HEADLESS-1, clear of the other windows.
swaymsg -q "[app_id=lab-csd] move container to output HEADLESS-1"
swaymsg -q "[app_id=lab-csd] move absolute position 300 px 200 px"
sleep 0.5
# Raised over lab-edge, which covers that part of HEADLESS-1.
focus_app lab-csd
read -r cx cy <<<"$(con lab-csd | jq -r '"\(.rect.x + 60) \(.rect.y + 60)"')"
focus_app foot
click "$cx" "$cy"
check '[ "$(focused_app)" = lab-csd ]' "a click in lab-csd focused it"
tell csd "main maximize"
# Only Basalt OS's SwayFX passes the request on (client_window_requests);
# Fedora's sway ignores it and the pointer is checked all the same.
if swaymsg -q client_window_requests enable 2>/dev/null; then
  check '[ "$(basalt-shell ctl toplevels 2>/dev/null | jq -r ".[] | select(.app_id == \"lab-csd\") | .state")" = maximized ]' "its maximize button: the shell maximized it"
else
  echo "skip  the shell acting on an application's own maximize: this sway has no client_window_requests"
fi
stays "an application's own maximize" "$cx" "$cy"
tell csd "main unmaximize"
stays "an application's own restore" "$cx" "$cy"
tell csd "main minimize"
stays "an application's own minimize" "$cx" "$cy"
ui window restore >/dev/null 2>&1
basalt-shell-ui ipc call shell close >/dev/null 2>&1
swaymsg -q "[app_id=lab-csd] scratchpad show" 2>/dev/null
sleep 0.6

echo "== Shell surfaces close and give the keyboard back"
for s in launcher quicksettings notifications commandbar; do
  focus_app foot
  at 400 300
  ui toggle "$s" >/dev/null; sleep 1
  wtype -k Escape; sleep 1
  stays "$s closed with Escape, the keyboard back to a window on HEADLESS-2" 400 300
  focus_app foot
  ui toggle "$s" >/dev/null; sleep 1
  click 120 $((h1 - 200))
  ui close >/dev/null; sleep 0.6
  stays "$s closed by a click outside it" 120 $((h1 - 200))
done

echo "== A window on the other display closes by itself"
swaymsg -q focus output HEADLESS-2
probe tmp2 server lab-tmp2
check '[ "$(output_of lab-tmp2)" = HEADLESS-2 ]' "lab-tmp2 is on HEADLESS-2"
focus_app lab-tmp2
at 500 500
tell tmp2 "main close"
check '[ "$(con lab-tmp2)" = null ]' "lab-tmp2 closed"
stays "a window on the other display closed itself" 500 500

echo "== The focus moved to the other display without the pointer"
# What a key binding of the person's (focus output right) does; not a
# check: with mouse_warping none the pointer stays, with sway's default
# it goes to the other display.
focus_app lab-edge
at 500 500
swaymsg -q focus output right; sleep 1
echo "   (focus output right: focus on $(focused_app), pointer at $(pos))"

echo
echo "pointer: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
