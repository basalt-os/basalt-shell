#!/bin/bash
# Mouse and touchpad in a lab VM with SELinux enforcing and the
# basalt_shell module loaded (the VM of lab/network: run-net-vm.sh,
# vm-prep.sh, dev-install.sh, a desktop session of the person "basalt"
# on sway). Run as root in the VM:  bash vm.sh OUTDIR VINPUT
# VINPUT is lab/pointer/vinput built for the VM: it makes a real uinput
# touchpad and mouse, which libinput and sway see as devices.
# Checks the tile, the keys (XF86TouchpadToggle through sway's binding),
# Settings, Mouse and touchpad, what sway applies, the way back (a
# notice when no mouse is left, the session start keeping the touchpad
# on), what agents read, and the AVC denials of the run. Screenshots go
# to OUTDIR. Exit status 1 when a check fails.
set -uo pipefail
out=${1:-/tmp/pointer-vm}
vinput=${2:?vinput binary}
mkdir -p "$out"
uid=$(id -u basalt)
rt=/run/user/$uid
start=$(date '+%x %H:%M:%S')
jstart=$(date '+%F %T')
pass=0 fail=0
ok() { echo "PASS $*"; pass=$((pass + 1)); }
bad() { echo "FAIL $*"; fail=$((fail + 1)); }
check() { if eval "$1"; then ok "$2"; else bad "$2"; fi; }
swaysock() { echo "$rt/sway-ipc.$uid.$(pgrep -u basalt -x sway | head -1).sock"; }
P() { runuser -u basalt -- env XDG_RUNTIME_DIR="$rt" WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" DBUS_SESSION_BUS_ADDRESS="unix:path=$rt/bus" HOME=/home/basalt LANG=en_US.UTF-8 "$@"; }
ui() { P timeout 5 basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
st() { P timeout 5 basalt-settings ipc call settings "$@" 2>/dev/null; }
wait_for() { local i; for i in $(seq 1 60); do eval "$1" && return 0; sleep 0.25; done; return 1; }
shot() { sleep 0.8; P grim "/tmp/pointer-$1.png" && cp "/tmp/pointer-$1.png" "$out/"; }
# What sway says the lab touchpad does: enabled, disabled, ...
pad_events() { P swaymsg -t get_inputs -r | jq -r '.[] | select(.name == "Basalt Lab Touchpad") | .libinput.send_events' | head -1; }
pad_prop() { P swaymsg -t get_inputs -r | jq -r --arg k "$1" '.[] | select(.name == "Basalt Lab Touchpad") | .libinput[$k]' | head -1; }
mouse_prop() { P swaymsg -t get_inputs -r | jq -r --arg k "$1" '.[] | select(.name == "Basalt Lab Mouse") | .libinput[$k]' | head -1; }
agent_status() { P basalt-shell ctl pointer.status 2>/dev/null | tr -d ' \n'; }
conf=/home/basalt/.config/basalt/pointer.json
daemon_log() { journalctl "_UID=$uid" --since "$jstart" --no-pager 2>/dev/null; }
mouse_pid=""
mouse_on() { "$vinput" mouse >/dev/null 2>&1 & mouse_pid=$!; wait_for '[ -n "$(mouse_prop send_events)" ]'; }
mouse_off() { [ -n "$mouse_pid" ] && kill "$mouse_pid"; wait "$mouse_pid" 2>/dev/null; mouse_pid=""; wait_for '[ -z "$(mouse_prop send_events)" ]'; }
modprobe uinput
# From the person's defaults: no pointer.json (an earlier run's), the
# shell restarted so the daemon reads it again.
# sway keeps an earlier run's input settings for its whole session:
# back to the shipped config's.
if [ -e "$conf" ]; then
  rm -f /home/basalt/.config/basalt/pointer.json
  P swaymsg -q input type:touchpad tap enabled, input type:touchpad events enabled, input type:pointer accel_profile adaptive
  P basalt-shell-ui restart >/dev/null 2>&1
  sleep 4
fi
"$vinput" touchpad >/dev/null 2>&1 &
pad_pid=$!
trap 'kill $pad_pid $mouse_pid 2>/dev/null' EXIT

echo "== a laptop: its touchpad, no mouse"
check 'wait_for "[ \"\$(pad_events)\" = enabled ]"' "sway sees the lab touchpad, on"
check 'wait_for "[ \"\$(ui touchpadTile)\" = \"present on\" ]"' "quick settings' tile shows: $(ui touchpadTile)"
check '[ "$(agent_status)" = "{\"touchpad\":true,\"touchpad_on\":true}" ]' "an agent reads only that there is a touchpad and it is on: $(agent_status)"
check '[[ $(P basalt-shell ctl pointer.touchpad "{\"op\":\"off\"}" 2>&1) == *"only the shell UI"* ]]' "an agent cannot turn it off"
check '[[ $(P basalt-shell ctl pointer.state 2>&1) == *"only the shell UI"* ]]' "an agent cannot read the devices"
ui toggle quicksettings >/dev/null
shot 01-quick-tile
ui close >/dev/null

echo "== the touchpad key (sway's binding of XF86TouchpadToggle)"
P wtype -k XF86TouchpadToggle
check 'wait_for "[ \"\$(pad_events)\" = disabled ]"' "the key turns the touchpad off ($(pad_events))"
check 'wait_for "[ \"\$(ui touchpadTile)\" = \"present off\" ]"' "the tile follows"
check 'jq -e ".touchpad.off == true" "$conf" >/dev/null' "the choice is kept in pointer.json"
check 'wait_for "daemon_log | grep -c \"no mouse is left\" >/dev/null"' "the person is told how to turn it on (a notice, in the screenshot)"
shot 02-off-alone-notice
P wtype -k XF86TouchpadToggle
check 'wait_for "[ \"\$(pad_events)\" = enabled ]"' "the key turns it on again"

echo "== a mouse comes and goes"
mouse_on
check '[ -n "$(mouse_prop accel_speed)" ]' "sway sees the lab mouse"
ui touchpad off >/dev/null
check 'wait_for "[ \"\$(pad_events)\" = disabled ]"' "off with a mouse connected"
mouse_off
check 'wait_for "[ \"\$(pad_events)\" = disabled ]"' "the mouse is unplugged: the touchpad stays off (the person's choice)"
check 'wait_for "[ \$(daemon_log | grep -c \"no mouse is left\") -ge 2 ]"' "and the person is told how to turn it on"
shot 03-unplugged-notice
ui touchpad on >/dev/null
check 'wait_for "[ \"\$(pad_events)\" = enabled ]"' "on again"

echo "== the session starts with the touchpad off and no mouse"
ui touchpad off >/dev/null
check 'wait_for "[ \"\$(pad_events)\" = disabled ]"' "off"
P basalt-shell-ui restart >/dev/null 2>&1
sleep 4
check 'wait_for "ui surfaces >/dev/null"' "the shell restarted"
check 'wait_for "[ \"\$(pad_events)\" = enabled ]"' "the daemon's start left the touchpad on: no mouse"
check 'jq -e ".touchpad.off == true" "$conf" >/dev/null' "the saved choice is unchanged"
check 'wait_for "daemon_log | grep -c \"left on for this session\" >/dev/null"' "and the person is told why"
shot 04-kept-on
mouse_on
P basalt-shell-ui restart >/dev/null 2>&1
sleep 4
check 'wait_for "ui surfaces >/dev/null && [ \"\$(pad_events)\" = disabled ]"' "with a mouse, the start applies off"
ui touchpad on >/dev/null
check 'wait_for "[ \"\$(pad_events)\" = enabled ]"' "on"

echo "== Settings, Mouse and touchpad"
ui settingsPage pointer >/dev/null
check 'wait_for "[ \"\$(st page)\" = pointer ]"' "Settings opens on Mouse and touchpad"
shot 05-settings
# The page's controls send pointer.set; the same change through the
# Settings role's op is what a click does (checked on sway's side).
P python3 - "$rt/basalt-shell/shell.sock" <<'PY' >/tmp/ptr-set.out 2>&1 || true
import json, socket, sys
s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1])
s.sendall(b'{"id":1,"op":"pointer.set","args":{"touchpad":{"tap":false}}}\n')
print(s.makefile().readline())
PY
check 'grep -q "only the shell UI" /tmp/ptr-set.out' "a process of the person that is not Settings cannot change it"
check '[ "$(pad_prop tap)" = enabled ]' "tap to click is on (the shipped config)"
st open pointer >/dev/null
for key in Tab Tab Tab; do P wtype -k "$key"; sleep 0.3; done
reach() { local i; for i in $(seq 1 40); do [ "$(st focused)" = "$1" ] && return 0; P wtype -k Tab; sleep 0.3; done; return 1; }
check 'reach pointer-tap' "Tap to click is reached with Tab"
P wtype -k space
check 'wait_for "[ \"\$(pad_prop tap)\" = disabled ]"' "Space turns tap to click off (sway: $(pad_prop tap))"
check 'jq -e ".touchpad.tap == false" "$conf" >/dev/null' "kept in pointer.json"
check 'reach pointer-accel-flat || reach pointer-accel-adaptive' "the mouse's acceleration is reached"
[ "$(st focused)" = pointer-accel-adaptive ] && { P wtype -k Right; sleep 0.3; }
P wtype -k Return
check 'wait_for "[ \"\$(mouse_prop accel_profile)\" = flat ]"' "flat acceleration reaches the mouse (sway: $(mouse_prop accel_profile))"
shot 06-settings-changed
check '! grep -rqs "Basalt Lab\|pointer" /home/basalt/.config/basalt-shell/sway.d/ ' "nothing was written into the person's sway config"
st close >/dev/null
mouse_off

echo "== activity log"
check 'grep -q "\"kind\":\"pointer.touchpad\"" /home/basalt/.local/state/basalt-shell/audit.jsonl' "the touchpad's changes are recorded"
check '! P basalt-shell ctl activity "{\"n\":200}" | grep -c "Basalt Lab" >/dev/null' "agents read the records without device names"

echo "== denials"
den=$(ausearch --input-logs -m avc -ts $start </dev/null 2>/dev/null | grep -E 'basalt_(settings|shell)' | grep -v 'denied  { dyntransition }')
check '[ -z "$den" ]' "no AVC denials for the shell's domains during the run"
[ -n "$den" ] && echo "$den" | head -20
echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
