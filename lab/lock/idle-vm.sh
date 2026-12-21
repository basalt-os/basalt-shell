#!/bin/bash
# Screen lock on idle (Settings, Screen lock), in a lab VM with SELinux
# enforcing and a desktop session of the person PERSON (default basalt) on
# sway, with this checkout's packages installed (scripts/build-rpm.sh).
# Run as root in the VM:
#
#   lab/lock/idle-vm.sh [PERSON]
#
# It changes the person's times the way the person's own file does (the
# daemon reads it, the unit's script applies it), never through
# Settings: the clicks in Settings are steps for the person (README.md).
# It needs no input device: idle is real idle, so leave the VM alone while
# it runs (about eight minutes). Each check prints PASS or FAIL; the
# machine policy file is removed at the end, the person's times are
# restored. Nothing is stopped by name: swayidle is stopped by the unit's
# own main PID.
set -u
person=${1:-basalt}
uid=$(id -u "$person") || exit 1
rt=/run/user/$uid
conf=$(getent passwd "$person" | cut -d: -f6)/.config/basalt/screen-lock.conf
policy=/etc/basalt/screen-lock.conf
fails=0
ok() { echo "PASS  $1"; }
bad() { echo "FAIL  $1"; fails=$((fails + 1)); }
check() { if eval "$1"; then ok "$2"; else bad "$2"; fi; }
# as the person, in the session's environment
as() {
  local sock
  sock=$(ls "$rt"/sway-ipc.*.sock 2>/dev/null | head -1)
  runuser -u "$person" -- env XDG_RUNTIME_DIR="$rt" WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$sock" \
    DBUS_SESSION_BUS_ADDRESS=unix:path="$rt"/bus "$@"
}
power() { as swaymsg -t get_outputs | grep -o '"power": [a-z]*' | sort -u | tr '\n' ' '; }
main_pid() { as systemctl --user show -p MainPID --value basalt-idle.service; }
args() { tr '\0' ' ' <"/proc/$(main_pid)/cmdline" 2>/dev/null; }
set_times() {
  printf 'lock_minutes = %s\nscreen_off_minutes = %s\n' "$1" "$2" | as tee "$conf" >/dev/null
  as systemctl --user restart basalt-idle.service
  sleep 2
}
lock_state() { as basalt-shell-ui ipc call lock state 2>/dev/null; }

[ "$(getenforce)" = Enforcing ] && ok "SELinux enforcing" || bad "SELinux is not enforcing"
start=$(date '+%Y-%m-%d %H:%M:%S')
saved=$(cat "$conf" 2>/dev/null)
rm -f "$policy"

# The unit and the readout.
check '[ "$(as systemctl --user is-active basalt-idle.service)" = active ]' "basalt-idle.service runs in the session"
out=$(as basalt-shell idle)
check 'grep -q "Idle process:         running (swayidle, pid $(main_pid))" <<<"$out"' "basalt-shell idle names the unit's swayidle"

# Agents cannot change the times.
for a in '{"lock_minutes":0}' '{"lock_minutes":30}' '{"screen_off_minutes":1}'; do
  check '! as basalt-shell ctl idle.set "$a" >/dev/null 2>&1' "an agent's idle.set $a is refused"
done

# One minute: locks at one minute, not before.
set_times 1 never
check 'grep -q "timeout 60 basalt-lock" <<<"$(args)"' "lock 1 minute: swayidle runs timeout 60 basalt-lock"
check 'as basalt-shell idle | grep -q "Lock after idle:      1 min"' "the readout says 1 min"
sleep 45
check '[ "$(lock_state)" = unlocked ]' "not locked after 45 s"
sleep 25
check '[ "$(lock_state)" = locked ]' "locked after 70 s"
echo "      (unlock the session with the person's password, then press Return here)"
read -r _
check '[ "$(lock_state)" = unlocked ]' "unlocked by the person"

# Never: no idle lock, the lock before sleep stays.
set_times never 1
check '! grep -q "timeout [0-9]* basalt-lock" <<<"$(args)" && grep -q "before-sleep basalt-lock" <<<"$(args)"' "never: no idle timeout, before-sleep stays"
sleep 70
check '[ "$(lock_state)" = unlocked ]' "never: not locked after 70 s"
check '[ "$(power)" = "\"power\": false " ]' "screen off after 1 minute"
pid=$(main_pid)
kill "$pid"
sleep 3
check '[ "$(power)" = "\"power\": true " ]' "swayidle stopped (pid $pid) while the screens were off: they are on again"
check '[ "$(main_pid)" != "$pid" ] && [ "$(main_pid)" != 0 ]' "systemd started swayidle again"

# The machine policy: a maximum of 10 minutes.
printf 'max_lock_minutes = 10\n' >"$policy"
restorecon "$policy" 2>/dev/null
out=$(as basalt-shell idle)
check 'grep -q "Lock after idle:      10 min" <<<"$out"' "the policy brings never down to 10 min (read and restarted)"
check 'grep -q "^lock_minutes = 10" "$conf"' "the saved time was rewritten"
check 'grep -q "maximum lock time 10 min, never allowed: no" <<<"$out"' "the readout names the policy"
printf 'lock_minutes = 30\n' | as tee "$conf" >/dev/null
check 'grep -q "^lock=10 " <<<"$(as /usr/libexec/basalt-shell/basalt-idle print)"' "the unit's script applies the policy to a time edited by hand"
rm -f "$policy"

# Back to what it was.
if [ -n "$saved" ]; then printf '%s\n' "$saved" | as tee "$conf" >/dev/null; else rm -f "$conf"; fi
as systemctl --user restart basalt-idle.service
n=$(ausearch -m AVC,USER_AVC -ts "${start% *}" "${start#* }" 2>/dev/null | grep -c 'avc:')
check '[ "$n" = 0 ]' "no AVC denial during the run ($n)"
echo "$fails failed"
exit $((fails > 0))
