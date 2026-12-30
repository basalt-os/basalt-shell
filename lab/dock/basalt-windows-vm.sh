#!/bin/bash
# Basalt's own Quickshell windows in the dock, in a lab VM: the live
# desktop image (the installer GUI installed, "Install Basalt OS" pinned)
# or any Basalt desktop with basalt-installer-gui, SELinux enforcing, a
# desktop session of the person "basalt" (the live user).
# Run as root in the VM:  bash basalt-windows-vm.sh OUTDIR
#
# Opens the installer (a click on its dock icon) and Settings (the shell's
# Settings button) together, then checks for each: its own icon holds its
# window (dock.state: running, the window), the daemon's window list
# names its application (app), the name beside the icon under the
# pointer (ipc dockTip), and a click on the icon focuses that window
# (not the other one, and no second program). Both windows say
# "org.quickshell" (Quickshell 0.2.1); see docs/design.md, the dock.
# Screenshots go to OUTDIR. Exit status 1 when a check fails.
set -uo pipefail
out=${1:-/tmp/basalt-windows-vm}
mkdir -p "$out"
uid=$(id -u basalt)
rt=/run/user/$uid
start=$(date '+%x %H:%M:%S')
pass=0 fail=0
ok() { echo "PASS $*"; pass=$((pass + 1)); }
bad() { echo "FAIL $*"; fail=$((fail + 1)); }
check() { if eval "$1"; then ok "$2"; else bad "$2"; fi; }
wait_for() { local i; for i in $(seq 1 60); do eval "$1" && return 0; sleep 0.25; done; return 1; }
swaysock() { echo "$rt/sway-ipc.$uid.$(pgrep -u basalt -x sway | head -1).sock"; }
# P CMD: as the person, in the desktop session.
P() { runuser -u basalt -- env XDG_RUNTIME_DIR="$rt" WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" DBUS_SESSION_BUS_ADDRESS="unix:path=$rt/bus" HOME=/home/basalt LANG=en_US.UTF-8 "$@"; }
ui() { P timeout 5 basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
shot() { sleep 0.8; P grim "/tmp/basalt-windows-$1.png" && cp "/tmp/basalt-windows-$1.png" "$out/"; }
# The Quickshell process of a program: Settings by its environment, the
# installer by its configuration path.
settings_pid() {
  local p
  for p in $(pgrep -u basalt -x quickshell); do
    tr '\0' '\n' <"/proc/$p/environ" 2>/dev/null | grep -qx BASALT_APP=settings && { echo "$p"; return; }
  done
}
installer_pid() { pgrep -u basalt -f '^(/usr/bin/)?quickshell -p /usr/share/basalt-installer/gui' | head -1; }
nproc_installer() { pgrep -u basalt -fc '^(/usr/bin/)?quickshell -p /usr/share/basalt-installer/gui'; }
# py EXPR: evaluates EXPR on the JSON on stdin (j).
py() { python3 -c "import json,sys; j=json.load(sys.stdin); print($1)"; }
dock_state() { P basalt-shell ctl dock.state; }
# item_windows ID: the titles of the windows the dock gives the item.
item_windows() { dock_state | py "'|'.join(w['title'] for i in j['items'] if i['id']=='$1' for w in i['windows'])"; }
item_running() { dock_state | py "[i['running'] for i in j['items'] if i['id']=='$1'] == [True]"; }
# window_app PID: the app the daemon names for the window of that process.
window_app() { P basalt-shell ctl desktop | py "' '.join(w.get('app','') for w in j['windows'] if w.get('pid')==$1)"; }
focused_pid() { P swaymsg -t get_tree -r | python3 -c "
import json,sys
def walk(n):
    if n.get('focused') and n.get('pid'): print(n['pid']); sys.exit()
    for c in n.get('nodes',[])+n.get('floating_nodes',[]): walk(c)
walk(json.load(sys.stdin))"; }
# icon ID: "SCREEN X Y", the center of the dock icon.
icon() { ui dockIcons | awk -v id="$1" '$2 == id { print $1, $3, $4; exit }'; }
# hover ID: the seat cursor glides onto the icon from above, in steps
# (one jump leaves the icon it came from hovered).
hover() {
  local s x y i
  read -r s x y <<<"$(icon "$1")"
  [ -n "${y:-}" ] || return 1
  for i in 120 90 60 30 15 0; do P swaymsg -q "seat - cursor set $x $((y - i))"; sleep 0.08; done
  sleep 0.6
}
click() {
  hover "$1" || { echo "   (no icon $1: $(ui dockIcons | tr '\n' ';'))"; return 1; }
  P swaymsg -q "seat - cursor press button1"; sleep 0.1
  P swaymsg -q "seat - cursor release button1"; sleep 1
}
away() { P swaymsg -q "seat - cursor set 400 300"; sleep 0.4; }

echo "== at rest"
check '[ "$(getenforce)" = Enforcing ]' "SELinux enforcing"
check '[ -n "$(icon basalt-installer)" ]' "the installer's icon is in the dock ($(ui dockIcons | awk '{print $2}' | tr '\n' ' '))"
check '[ -z "$(installer_pid)" ] && [ -z "$(settings_pid)" ]' "neither the installer nor Settings runs"
shot 00-rest

echo "== the installer from its dock icon, Settings from the shell"
click basalt-installer
check 'wait_for "[ -n \"\$(installer_pid)\" ]"' "a click on the installer's icon starts it"
ip=$(installer_pid)
check 'wait_for "[ \"\$(window_app $ip)\" = basalt-installer ]"' "the daemon names its window basalt-installer ($(window_app "$ip"))"
ui settingsPage appearance >/dev/null
check 'wait_for "[ -n \"\$(settings_pid)\" ]"' "the shell opens Settings"
sp=$(settings_pid)
check 'wait_for "[ \"\$(window_app $sp)\" = org.basalt.Settings ]"' "the daemon names its window org.basalt.Settings ($(window_app "$sp"))"
check 'grep -q app-basalt-basalt-installer- /proc/$ip/cgroup && grep -q app-basalt-org.basalt.Settings- /proc/$sp/cgroup' "each runs in its own service of the user manager"
check '[ "$(P swaymsg -t get_tree -r | grep -c "\"app_id\": \"org.quickshell\"")" -ge 2 ]' "both windows say org.quickshell (the case under test)"

echo "== indicators: each icon holds its own window"
check 'wait_for "[ \"\$(item_windows basalt-installer | tr \"|\" \"\\n\" | wc -l)\" = 1 ] && [ \"\$(item_running basalt-installer)\" = True ]"' "Install Basalt OS: running, one window ($(item_windows basalt-installer))"
check '[ "$(item_windows org.basalt.Settings)" = Settings ] && [ "$(item_running org.basalt.Settings)" = True ]' "Settings: running, its one window ($(item_windows org.basalt.Settings))"
check '! dock_state | py "[i[\"id\"] for i in j[\"items\"]]" | grep -q "window:org.quickshell"' "no icon of its own for an unnamed Quickshell window"

echo "== names beside the icons"
hover basalt-installer
check '[ "$(ui dockTip | cut -d" " -f2-)" = "Install Basalt OS" ]' "the installer's icon: $(ui dockTip)"
shot 01-hover-installer
away
hover org.basalt.Settings
check '[ "$(ui dockTip | cut -d" " -f2-)" = Settings ]' "the Settings icon: $(ui dockTip)"
shot 02-hover-settings
away

echo "== activation"
P swaymsg -q "[pid=$sp] focus"
check 'wait_for "[ \"\$(focused_pid)\" = $sp ]"' "Settings has the focus"
click basalt-installer
check 'wait_for "[ \"\$(focused_pid)\" = $ip ]"' "a click on the installer's icon focuses the installer's window"
check '[ "$(nproc_installer)" = 1 ]' "and starts no second installer"
shot 03-installer-focused
click org.basalt.Settings
check 'wait_for "[ \"\$(focused_pid)\" = $sp ]"' "a click on the Settings icon focuses Settings"
check '[ "$(pgrep -u basalt -x quickshell | while read -r p; do tr "\0" "\n" <"/proc/$p/environ" | grep -qx BASALT_APP=settings && echo "$p"; done | wc -l)" = 1 ]' "one Settings process"
check '[ -n "$(installer_pid)" ] && P swaymsg -t get_tree -r | grep -q "\"pid\": $ip,"' "the installer's window is still there (not minimized away by the Settings icon)"
shot 04-settings-focused
away

echo "== AVC denials of the run"
n=$(ausearch -m AVC,USER_AVC,SELINUX_ERR -ts "$start" 2>/dev/null | grep -c 'type=')
check '[ "$n" = 0 ]' "no AVC denial since $start ($n)"

echo "DONE pass=$pass fail=$fail"
[ "$fail" = 0 ]
