#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh: the dock on a
# headless sway. Its icons are clicked with sway's own seat cursor (ipc
# dockIcons gives their centers in the layout), keys are pressed with
# wtype, and sway's IPC and the daemon's dock.state say what happened:
# a click starts an app, minimizes its only focused window, brings it
# back, goes to its next window; a middle click opens another window; the
# menu pins an app; a pin dragged along the dock moves; Super+Alt+1
# presses the first icon; Ctrl+Alt+Tab reaches the dock after the panel;
# Settings, Dock sets auto hide (the dock hides under a window and comes
# back at the screen edge), the edges, and one display; a second output
# at another scale gets its own dock. Screenshots go to /out/dock-*.png.
# Exit status 1 when a check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
conf=$HOME/.config/basalt/dock.json
pass=0
fail=0
keeper=""

swaysock() { find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | head -1; }
# The shell's IPC; Settings is a program of its own, so what its pages
# hold (the focused control, the drivers page's view) is asked there
# first: a shell surface clicked last may still name its own control
# while Settings has the keyboard.
ui() {
  local r=""
  case $1 in focused | focusedRect | driversView) r=$(basalt-settings ipc call settings "$1" 2>/dev/null) ;; esac
  [ -z "$r" ] && r=$(qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null)
  [ -n "$r" ] && printf '%s\n' "$r"
  return 0
}
start_keeper() {
  wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
  keeper=$!
  sleep 1
}
# The session's log goes with the screenshots.
trap '[ -n "$keeper" ] && kill $keeper 2>/dev/null; cp /tmp/session.log /out/dock-session.log 2>/dev/null' EXIT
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
    sleep 0.45
  done
}
shot() { sleep 0.7; grim -o "${2:-HEADLESS-1}" "/out/dock-$1.png"; }
shot_all() { sleep 0.7; grim -s 1 "/out/dock-$1.png"; }
expect() {
  local got i
  for i in $(seq 1 20); do
    got=$(ui focused)
    # shellcheck disable=SC2053 # pattern on purpose
    [[ $got == $1 ]] && break
    sleep 0.25
  done
  # shellcheck disable=SC2053
  if [[ $got == $1 ]]; then pass=$((pass + 1)); echo "ok    ${2:-focus} = $got"
  else fail=$((fail + 1)); echo "FAIL  ${2:-focus}: want $1, got '$got' (surfaces: $(ui surfaces))"; fi
}
check() {
  local i
  for i in $(seq 1 24); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
}
reach() {
  local i
  for i in $(seq 1 30); do
    [[ $(ui focused) == "$1" ]] && return 0
    k "${2:-Tab}"
  done
  return 1
}
state() { basalt-shell ctl dock.state 2>/dev/null; }
items() { state | jq -r '[.items[].id] | join(" ")'; }
pins() { state | jq -r '.pins | join(" ")'; }
item() { state | jq -r --arg id "$1" ".items[] | select(.id == \$id) | $2"; }
# icon SCREEN ID: "X Y", the icon's center in the layout.
icon() { ui dockIcons | awk -v s="$1" -v id="$2" '$1 == s && $2 == id { print $3, $4; exit }'; }
pointer() { swaymsg -q "seat - cursor set $1 $2"; sleep 0.3; }
# click SCREEN ID [button1|button2|button3]
click() {
  local xy
  xy=$(icon "$1" "$2")
  if [ -z "$xy" ]; then echo "   (no icon $2 on $1: $(ui dockIcons | tr '\n' ';'))"; return 1; fi
  # shellcheck disable=SC2086 # "X Y"
  pointer $xy
  swaymsg -q "seat - cursor press ${3:-button1}"; sleep 0.1
  swaymsg -q "seat - cursor release ${3:-button1}"; sleep 0.9
}
tree() { swaymsg -t get_tree -r; }
focused_app() { tree | jq -r '[.. | objects | select(.focused? == true and (.app_id? != null or .window_properties? != null))][0] | (.app_id // .window_properties.class // "")'; }
focused_id() { tree | jq -r '[.. | objects | select(.focused? == true and .pid? != null)][0].id // ""'; }
wins() { tree | jq --arg a "$1" '[.. | objects | select(.app_id? == $a)] | length'; }
app_state() { basalt-shell ctl toplevels 2>/dev/null | jq -r --arg a "$1" '[.[] | select(.app_id == $a) | (.state // "normal")] | join(",")'; }
ws_rect() { swaymsg -t get_workspaces -r | jq -r --arg o "${1:-HEADLESS-1}" '.[] | select(.output == $o and .visible) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
out_rect() { swaymsg -t get_outputs -r | jq -r --arg o "$1" '.[] | select(.name == $o) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
# The person's activity log of the headless session, read as written:
# agents (basalt-shell ctl) read a coarse view of other records.
activity() { tail -n 60 "${BASALT_SHELL_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/basalt-shell-headless}/audit.jsonl" 2>/dev/null; }
open_dock_page() {
  ui settingsPage dock >/dev/null; sleep 1.5
  check '[[ $(ui surfaces) == *"page:dock"* ]]' "Settings opens on Dock"
}
close_settings() { k ctrl+w; sleep 0.6; }

export SWAYSOCK
SWAYSOCK=$(swaysock)
start_keeper
if ! ui surfaces >/dev/null; then
  echo "FAIL  the shell UI is not running"; tail -40 /tmp/session.log; exit 1
fi
# The dock's geometry at the defaults: 48 px icons, 8 px around each, a
# 4 px strip padding, 8 px from the edge: 80 px reserved; the panel 40.
zone=80
panel=40
# sway's gap around the work area (the config's inner gaps reach the edge).
read -r gap _ <<<"$(ws_rect)"

echo "== The defaults"
check '[ "$(ui docks)" = "HEADLESS-1:shown" ]' "one dock, shown"
check '[ "$(state | jq -r ".visibility + \" \" + .position + \" \" + (.icon_size|tostring) + \" \" + (.default_pins|tostring)")" = "always bottom 48 true" ]' "dock.state: always, bottom, 48 px, the default pins"
check '[[ " $(pins) " == *" foot "* ]]' "the default pins have the terminal (foot): $(pins)"
check '[ "$(ws_rect)" = "$gap $((panel + gap)) $((1600 - 2 * gap)) $((1000 - panel - zone - 2 * gap))" ]' "windows keep clear of the dock and the panel: work area $(ws_rect)"
check 'state | jq -e "has(\"frequent\") | not" >/dev/null' "an agent reads dock.state without the launch counts"
check '! basalt-shell ctl dock.pin "{\"app\":\"org.gnome.TextEditor\"}" >/dev/null 2>&1' "an agent cannot pin (dock.pin refused)"
shot 01-default

echo "== Click: start, minimize, bring back"
click HEADLESS-1 foot
check '[ "$(wins foot)" = 1 ]' "a click on the terminal starts it"
check '[ "$(item foot .running)" = true ] && [ "$(item foot ".windows | length")" = 1 ]' "dock.state: foot running, one window"
check '[ "$(focused_app)" = foot ]' "the new window has the focus"
click HEADLESS-1 foot
check '[ "$(app_state foot)" = minimized ]' "a click on the focused app's only window minimizes it"
click HEADLESS-1 foot
check '[ "$(app_state foot)" = normal ] && [ "$(focused_app)" = foot ]' "another click brings it back with the focus"
check 'jq -e ".usage.foot >= 1" "$conf" >/dev/null' "the launch is counted (frequently used, in dock.json)"
shot 02-running

echo "== A running app that is not pinned; a middle click; cycling"
swaymsg -q exec gnome-text-editor
check '[ "$(wins org.gnome.TextEditor)" -ge 1 ]' "Text Editor runs"
check '[ "$(items)" = "$(pins) org.gnome.TextEditor" ]' "items: the pins, then Text Editor ($(items))"
check '[ "$(item org.gnome.TextEditor .pinned)" = false ]' "Text Editor is not pinned"
click HEADLESS-1 foot
check '[ "$(focused_app)" = foot ]' "a click on the terminal focuses it again"
click HEADLESS-1 foot button2
check '[ "$(wins foot)" = 2 ]' "a middle click opens a second terminal"
check '[ "$(item foot ".windows | length")" = 2 ]' "dock.state: two foot windows"
sleep 1
before=$(focused_id)
click HEADLESS-1 foot
check '[ "$(focused_app)" = foot ] && [ "$(focused_id)" != "$before" ]' "a click on the focused app goes to its other window"
shot 03-two-windows

echo "== The menu: pin Text Editor"
click HEADLESS-1 org.gnome.TextEditor button3
check '[[ $(ui surfaces) == *dockmenu* ]]' "a right click opens the icon's menu"
expect "dock-menu-*" "the menu has the keyboard"
shot 04-menu
reach dock-menu-pin Down
expect dock-menu-pin "Down reaches Pin to the dock"
k Return; sleep 0.8
check '[ "$(item org.gnome.TextEditor .pinned)" = true ]' "Text Editor is pinned"
check 'jq -e ".pins | index(\"org.gnome.TextEditor\")" "$conf" >/dev/null' "dock.json keeps the pin"
check 'activity | grep -q "dock: pin org.gnome.TextEditor"' "the activity log: the pin"

echo "== Drag Text Editor before the terminal"
# A real pointer drag (a virtual pointer): sway's seat cursor commands
# send no motion while a button is held.
(cd /tmp/src && go build -o /tmp/vpointer ./lab/dock/vpointer) || echo "   (vpointer did not build)"
first=$(pins | awk '{print $1}')
read -r tx ty <<<"$(icon HEADLESS-1 org.gnome.TextEditor)"
read -r fx _ <<<"$(icon HEADLESS-1 "$first")"
/tmp/vpointer 1600 1000 "$tx" "$ty" "$((fx - 10))" "$ty" 16 &
vp=$!
sleep 0.75
shot 05-dragging
wait "$vp"
sleep 1
check '[ "$(pins | awk "{print \$1}")" = org.gnome.TextEditor ]' "dropped first: pins $(pins) (was $first first)"
check 'activity | grep -q "dock: move org.gnome.TextEditor"' "the activity log: the move"
shot 05-dragged

echo "== Super+Alt+1: the first icon"
swaymsg -q '[app_id="foot"] focus'
k logo+alt+1; sleep 0.8
check '[ "$(focused_app)" = org.gnome.TextEditor ]' "Super+Alt+1 focuses Text Editor"
k logo+alt+1; sleep 0.8
check '[ "$(app_state org.gnome.TextEditor)" = minimized ]' "Super+Alt+1 again minimizes it"
k logo+alt+1; sleep 0.8
check '[ "$(app_state org.gnome.TextEditor)" = normal ]' "and once more brings it back"

echo "== The keyboard: Ctrl+Alt+Tab, the panel, then the dock"
k ctrl+alt+Tab; sleep 0.6
expect panel-launcher "Ctrl+Alt+Tab: the panel"
k ctrl+alt+Tab; sleep 0.6
check '[[ $(ui surfaces) == *dock* ]]' "Ctrl+Alt+Tab again: the dock"
expect "dock-org.gnome.TextEditor" "the first icon has the keyboard"
k Right
expect "dock-$(pins | awk '{print $2}')" "Right: the next icon"
shot 06-keyboard
k shift+F10; sleep 0.6
check '[[ $(ui surfaces) == *dockmenu* ]]' "Shift+F10: the icon's menu"
k Escape; sleep 0.6
expect "dock-$(pins | awk '{print $2}')" "Escape: back on the icon"
k End
expect dock-apps "End: Show applications"
k Return; sleep 1
expect launcher-search "the launcher opens on its search field"
shot 07-launcher
k Escape; sleep 0.6
expect dock-apps "Escape: back on Show applications"
k Escape; sleep 0.5
check '[ -z "$(ui surfaces)" ]' "Escape: the keyboard goes back to the window"

echo "== Settings, Dock: auto hide"
open_dock_page
shot 08-settings
reach dock-vis-always
expect dock-vis-always "Tab reaches Visibility, on Always visible"
k Right
expect dock-vis-autohide "Right: Hide when a window covers it"
k Return; sleep 1
check '[ "$(state | jq -r .visibility)" = autohide ]' "dock.state: autohide"
check '[ "$(ws_rect)" = "$gap $((panel + gap)) $((1600 - 2 * gap)) $((1000 - panel - 2 * gap))" ]' "no space reserved: work area $(ws_rect)"
shot 08-settings-autohide
close_settings
# Nothing over the dock: shown.
swaymsg -q '[app_id="org.gnome.TextEditor"] move absolute position 100 100, resize set 700 400'
swaymsg -q '[app_id="foot"] move absolute position 300 150, resize set 600 300'
pointer 800 300
check '[ "$(ui docks)" = "HEADLESS-1:shown" ]' "no window over it: shown"
swaymsg -q '[app_id="org.gnome.TextEditor"] move absolute position 0 560, resize set 1600 440'
check '[ "$(ui docks)" = "HEADLESS-1:hidden" ]' "a window over it: hidden"
shot 09-autohide-hidden
cx=$(icon HEADLESS-1 dock-apps | awk '{print $1}')
pointer "$cx" 999
check '[ "$(ui docks)" = "HEADLESS-1:shown" ]' "the pointer at the screen edge under it: shown"
shot 10-autohide-revealed
pointer 800 300
check '[ "$(ui docks)" = "HEADLESS-1:hidden" ]' "the pointer away: hidden again"
swaymsg -q '[app_id="org.gnome.TextEditor"] move absolute position 100 100, resize set 700 400'
check '[ "$(ui docks)" = "HEADLESS-1:shown" ]' "the window moved away: shown"

echo "== Settings, Dock: left and right"
open_dock_page
reach dock-vis-autohide
k Left; k Return; sleep 0.8
check '[ "$(state | jq -r .visibility)" = always ]' "back to always visible"
reach dock-pos-bottom
expect dock-pos-bottom "Tab reaches Position, on Bottom"
k Right; k Return; sleep 1
check '[ "$(state | jq -r .position)" = left ]' "dock.state: left"
check '[ "$(ws_rect)" = "$((zone + gap)) $((panel + gap)) $((1600 - zone - 2 * gap)) $((1000 - panel - 2 * gap))" ]' "the left side is reserved: work area $(ws_rect)"
close_settings
shot 11-left
open_dock_page
reach dock-pos-left
k Right; k Return; sleep 1
check '[ "$(state | jq -r .position)" = right ]' "dock.state: right"
check '[ "$(ws_rect)" = "$gap $((panel + gap)) $((1600 - zone - 2 * gap)) $((1000 - panel - 2 * gap))" ]' "the right side is reserved: work area $(ws_rect)"
close_settings
shot 12-right
open_dock_page
reach dock-pos-right
k Left; k Left; k Return; sleep 1
check '[ "$(state | jq -r .position)" = bottom ]' "back to the bottom"
close_settings

echo "== Two displays at different scales"
swaymsg -q output HEADLESS-1 resolution 2560x1600 position 0 0 scale 1.5
swaymsg -q create_output
swaymsg -q output HEADLESS-2 resolution 2560x1080 position 1707 0 scale 1
check '[ "$(swaymsg -t get_outputs -r | jq length)" = 2 ]' "sway has HEADLESS-2"
check '[ "$(ui docks)" = "HEADLESS-1:shown HEADLESS-2:shown" ]' "a dock on each display"
read -r _ _ w1 h1 <<<"$(out_rect HEADLESS-1)"
read -r _ _ w2 h2 <<<"$(out_rect HEADLESS-2)"
check '[ "$(ws_rect HEADLESS-1)" = "$gap $((panel + gap)) $((w1 - 2 * gap)) $((h1 - panel - zone - 2 * gap))" ]' "HEADLESS-1 at 150 % (${w1}x${h1} logical): work area $(ws_rect HEADLESS-1)"
check '[ "$(ws_rect HEADLESS-2)" = "$((1707 + gap)) $((panel + gap)) $((w2 - 2 * gap)) $((h2 - panel - zone - 2 * gap))" ]' "HEADLESS-2 at 100 % (${w2}x${h2}): work area $(ws_rect HEADLESS-2)"
swaymsg -q '[app_id="org.gnome.TextEditor"] focus'
click HEADLESS-2 foot
check '[ "$(focused_app)" = foot ]' "a click on the second display's dock focuses the terminal"
shot_all 13-two-displays
shot 13-hidpi HEADLESS-1
shot 13-wide HEADLESS-2

echo "== Only one display"
open_dock_page
reach dock-display-all
expect dock-display-all "Tab reaches Show on, on Every display"
# The displays come by number (1, the main display, first): HEADLESS-2
# is one or two steps from Every display.
pos=$(basalt-shell ctl desktop 2>/dev/null | jq -r '.outputs[] | select(.name == "HEADLESS-2") | .number')
for _ in $(seq "$pos"); do k Right; done
expect dock-display-HEADLESS-2 "Right to HEADLESS-2, display $pos"
k Return; sleep 1
check '[ "$(ui docks)" = "HEADLESS-2:shown" ]' "the dock only on HEADLESS-2"
check '[ "$(ws_rect HEADLESS-1)" = "$gap $((panel + gap)) $((w1 - 2 * gap)) $((h1 - panel - 2 * gap))" ]' "HEADLESS-1 keeps no space for it"
close_settings
shot_all 14-one-display
check 'jq -e ".display == \"HEADLESS-2\" and .position == \"bottom\" and .visibility == \"always\"" "$conf" >/dev/null' "dock.json: HEADLESS-2, bottom, always"

echo "== Small icons and the edge gap, on both displays"
open_dock_page
reach dock-display-HEADLESS-2
for _ in $(seq "$pos"); do k Left; done
k Return; sleep 1
check '[ "$(ui docks)" = "HEADLESS-1:shown HEADLESS-2:shown" ]' "every display again"
# Sizes: 20 24 32 40 48 56 64. A 20 px icon has a 28 px cell (4 px around
# it), the strip 4 px more on each side: 36 px, 44 with the 8 px gap.
reach dock-size-48
expect dock-size-48 "Tab reaches Icon size, on 48 px"
k Left Left Left Left Return; sleep 1
check '[ "$(state | jq -r .icon_size)" = 20 ]' "dock.state: 20 px icons"
check '[ "$(ws_rect HEADLESS-2)" = "$((1707 + gap)) $((panel + gap)) $((w2 - 2 * gap)) $((h2 - panel - 44 - 2 * gap))" ]' "20 px: 44 px reserved on HEADLESS-2: work area $(ws_rect HEADLESS-2)"
check '[ "$(ws_rect HEADLESS-1)" = "$gap $((panel + gap)) $((w1 - 2 * gap)) $((h1 - panel - 44 - 2 * gap))" ]' "20 px: 44 px reserved on HEADLESS-1 at 150 %"
close_settings
shot_all 15-20px
open_dock_page
reach dock-size-20
k Right Return; sleep 1
check '[ "$(state | jq -r .icon_size)" = 24 ]' "dock.state: 24 px icons"
reach dock-gap-8
expect dock-gap-8 "Tab reaches the distance from the edge, on 8 px"
k Left Left Return; sleep 1
check '[ "$(state | jq -r .edge_gap)" = 0 ]' "dock.state: flush with the edge"
check 'jq -e ".edge_gap == 0 and .icon_size == 24" "$conf" >/dev/null' "dock.json keeps 24 px and 0 (flush)"
check '[ "$(ws_rect HEADLESS-2)" = "$((1707 + gap)) $((panel + gap)) $((w2 - 2 * gap)) $((h2 - panel - 40 - 2 * gap))" ]' "24 px flush: 40 px reserved: work area $(ws_rect HEADLESS-2)"
close_settings
shot_all 16-24px-flush
shot 16-24px-flush-wide HEADLESS-2
open_dock_page
reach dock-vis-always
k Right Return; sleep 1
check '[ "$(state | jq -r .visibility)" = autohide ]' "auto hide at 24 px, flush"
check '[ "$(ws_rect HEADLESS-2)" = "$((1707 + gap)) $((panel + gap)) $((w2 - 2 * gap)) $((h2 - panel - 2 * gap))" ]' "auto hide reserves nothing"
close_settings
check '[[ $(ui docks) == *"HEADLESS-1:"* && $(ui docks) == *"HEADLESS-2:"* ]]' "both displays have their dock: $(ui docks)"
shot_all 17-24px-autohide
open_dock_page
reach dock-vis-autohide
k Left Return; sleep 0.8
reach dock-gap-0
k Right Right Return; sleep 0.8
reach dock-size-24
k Right Right Right Return; sleep 1
check '[ "$(state | jq -r ".visibility + \" \" + (.icon_size|tostring) + \" \" + (.edge_gap|tostring)")" = "always 48 8" ]' "back to always, 48 px, 8 px"
close_settings

echo
echo "passed $pass, failed $fail"
[ "$fail" -eq 0 ]
