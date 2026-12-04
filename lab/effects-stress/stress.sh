#!/bin/bash
# Inside the effects-stress container, after session.sh: what a person
# does with the shell, in a random order, as fast as the shell takes it,
# until DURATION seconds pass or the compositor dies:
#   theme   the daemon applies the theme (corners, shadows, blur, the
#           panel's layer effects), sometimes twice at once
#   surface a shell surface opens and closes (launcher, quick settings,
#           notifications, activity, network, command bar)
#   shot    the screenshot overlay opens and is dismissed
#   settings  Settings opens on a page and closes
#   window  a terminal maps and is closed, sometimes during its fade
#   scale   the second output's scale changes
#   hotplug an output is added and unplugged, or the second is turned
#           off and on
# Writes /out/actions.log (one line per action, kept small) and
# /out/sway-gdb.log, and prints the result line.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
SWAYSOCK=$(ls "$XDG_RUNTIME_DIR"/sway-ipc.*.sock 2>/dev/null | head -1)
export SWAYSOCK
here=$(dirname "$(readlink -f "$0")")
duration=${DURATION:-1800}
log=/out/actions.log
: >"$log"
ipc="basalt-shell-ui ipc call"
start=$(date +%s)
n=0

# A compositor stopped in gdb still accepts connections: always a timeout.
sm() { timeout 5 swaymsg "$@"; }
sway_alive() { sm -t get_version >/dev/null 2>&1; }
act() { n=$((n + 1)); printf '%s %5d %s\n' "$(date +%T.%3N)" "$n" "$*" >>"$log"; }
# The Settings program: its own Quickshell, on settings.qml.
settings_pid() { pgrep -u "$(id -u)" -f '^/usr/bin/quickshell -p [^ ]*/settings\.qml' | head -1; }

theme() {
  if [ -n "$(settings_pid)" ]; then return; fi
  if [ $((RANDOM % 4)) = 0 ]; then
    act "theme x2"
    python3 -I "$here/theme-apply.py" & python3 -I "$here/theme-apply.py"; wait
  else
    act theme
    python3 -I "$here/theme-apply.py"
  fi
}
surface() {
  local s
  s=$(shuf -n1 -e launcher quicksettings notifications activity network commandbar)
  act "surface $s"
  timeout 10 $ipc shell open "$s" >/dev/null 2>&1
  sleep "0.$((RANDOM % 6))"
  [ $((RANDOM % 3)) = 0 ] && theme
  timeout 10 $ipc shell close >/dev/null 2>&1
}
shot() {
  act shot
  timeout 10 $ipc screenshot take region >/dev/null 2>&1
  sleep "0.$((RANDOM % 8 + 2))"
  wtype -k Escape 2>/dev/null
  timeout 10 $ipc shell close >/dev/null 2>&1
}
settings() {
  local p
  p=$(shuf -n1 -e appearance windows dock displays about)
  act "settings $p"
  timeout 10 $ipc shell settingsPage "$p" >/dev/null 2>&1
  sleep "1.$((RANDOM % 5))"
  p=$(settings_pid)
  [ -n "$p" ] && kill "$p"
}
window() {
  act window
  sm exec foot >/dev/null 2>&1
  sleep "0.$((RANDOM % 9 + 1))"
  [ $((RANDOM % 2)) = 0 ] && theme
  sm '[app_id="foot"] kill' >/dev/null 2>&1
}
scale() {
  local s
  s=$(shuf -n1 -e 1 1.25 1.5 2)
  act "scale HEADLESS-2 $s"
  sm output HEADLESS-2 scale "$s" >/dev/null 2>&1
}
hotplug() {
  if [ $((RANDOM % 2)) = 0 ]; then
    act "hotplug add"
    local before after new
    before=$(sm -t get_outputs -r | jq -r '.[].name' | sort)
    sm create_output >/dev/null 2>&1
    sleep 1.5
    after=$(sm -t get_outputs -r | jq -r '.[].name' | sort)
    new=$(comm -13 <(echo "$before") <(echo "$after") | head -1)
    [ $((RANDOM % 2)) = 0 ] && theme
    [ -n "$new" ] && { act "hotplug unplug $new"; sm output "$new" unplug >/dev/null 2>&1; }
  else
    act "hotplug HEADLESS-2 off/on"
    sm output HEADLESS-2 disable >/dev/null 2>&1
    sleep 1
    sm output HEADLESS-2 enable >/dev/null 2>&1
  fi
}

result=""
while :; do
  now=$(date +%s)
  if ! sway_alive; then result="crashed after $((now - start)) s ($n actions)"; break; fi
  if [ $((now - start)) -ge "$duration" ]; then result="clean after $((now - start)) s ($n actions)"; break; fi
  case $((RANDOM % 10)) in
    0 | 1 | 2) theme ;;
    3 | 4) surface ;;
    5) shot ;;
    6) settings ;;
    7) window ;;
    8) scale ;;
    9) hotplug ;;
  esac
  sleep "0.$((RANDOM % 5))"
done
sleep 2
cp /tmp/sway-gdb.log /out/sway-gdb.log 2>/dev/null
echo "$result" | tee /out/result.txt
