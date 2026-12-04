#!/bin/bash
# Settings as its own program, in a lab VM with SELinux enforcing and the
# basalt_shell module loaded (the VM of lab/network: run-net-vm.sh,
# vm-prep.sh, dev-install.sh, a desktop session of the person "basalt").
# Run as root in the VM:  bash vm.sh OUTDIR
# Checks each entry point, the program's domain and daemon role, one
# Settings per display, closing ends the process, what agents and other
# processes of the person cannot do, and the AVC denials of the run.
# Screenshots go to OUTDIR. Exit status 1 when a check fails.
set -uo pipefail
out=${1:-/tmp/settings-vm}
mkdir -p "$out"
uid=$(id -u basalt)
rt=/run/user/$uid
start=$(date '+%x %H:%M:%S')
pass=0 fail=0
ok() { echo "PASS $*"; pass=$((pass + 1)); }
bad() { echo "FAIL $*"; fail=$((fail + 1)); }
check() { if eval "$1"; then ok "$2"; else bad "$2"; fi; }
# The running sway's socket (an earlier session may have left its own).
swaysock() { echo "$rt/sway-ipc.$uid.$(pgrep -u basalt -x sway | head -1).sock"; }
# P CMD: as the person, in the desktop session.
P() { runuser -u basalt -- env XDG_RUNTIME_DIR="$rt" WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" DBUS_SESSION_BUS_ADDRESS="unix:path=$rt/bus" HOME=/home/basalt LANG=en_US.UTF-8 "$@"; }
ui() { P timeout 5 basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
st() { P timeout 5 basalt-settings ipc call settings "$@" 2>/dev/null; }
app_pid() {
  local p
  for p in $(pgrep -u basalt -x quickshell); do
    tr '\0' '\n' <"/proc/$p/environ" 2>/dev/null | grep -qx BASALT_APP=settings && { echo "$p"; return; }
  done
}
domain() { ps -o label= -p "$1" 2>/dev/null | cut -d: -f3; }
wait_for() { local i; for i in $(seq 1 60); do eval "$1" && return 0; sleep 0.25; done; return 1; }
shot() { sleep 0.8; P grim "/tmp/settings-$1.png" && cp "/tmp/settings-$1.png" "$out/"; }
# mapped PID: the program's window is on screen (sway lists it).
mapped() { P swaymsg -t get_tree -r 2>/dev/null | grep -q "\"pid\": $1,"; }
close_app() {
  local p; p=$(app_pid)
  [ -n "$p" ] || return 0
  wait_for "mapped $p"
  P swaymsg "[pid=$p] kill" >/dev/null
  wait_for '[ -z "$(app_pid)" ]'
}

echo "== at rest"
check '[ -z "$(app_pid)" ]' "no Settings process at rest"
check '[ "$(getenforce)" = Enforcing ]' "SELinux enforcing"

echo "== from the shell (panel and quick settings buttons, Super+comma, notifications, ipc)"
ui settingsPage displays >/dev/null
check 'wait_for "[ -n \"\$(app_pid)\" ] && [ \"\$(st page)\" = displays ]"' "the shell opens Settings on Displays"
p=$(app_pid)
check '[ "$(domain "$p")" = basalt_settings_t ]' "Settings runs in basalt_settings_t ($(domain "$p"))"
check '[ "$(st role)" = settings ]' "its daemon role is settings"
check 'grep -q "app-basalt-org.basalt.Settings-" /proc/$p/cgroup' "it runs in its own service of the user manager ($(cut -d/ -f5- /proc/$p/cgroup))"
check '[[ $(ui surfaces) == *"settings page:displays"* ]]' "the shell sees it open on Displays ($(ui surfaces))"
shot 01-displays
ui settingsPage keyboard >/dev/null
check 'wait_for "[ \"\$(st page)\" = keyboard ]"' "a second open from the shell goes to Keyboard"
check '[ "$(app_pid)" = "$p" ]' "the same process"
P basalt-settings about >/dev/null 2>&1
check 'wait_for "[ \"\$(st page)\" = about ]"' "basalt-settings about (the launcher, a terminal) goes to About in the running one"
check '[ "$(app_pid)" = "$p" ] && [ "$(pgrep -u basalt -x quickshell | wc -l)" -le 2 ]' "still one Settings"
shot 02-about
ui toggle settings >/dev/null
check 'wait_for "[ -z \"\$(app_pid)\" ]"' "the Super+comma toggle closes it, the process ends"
ui toggle settings >/dev/null
check 'wait_for "[ -n \"\$(app_pid)\" ]"' "the toggle opens it again"
close_app
check '[ -z "$(app_pid)" ]' "closing the window (sway kill, the title bar's close) ends the process"
check 'wait_for "! ui surfaces | grep -qw settings"' "the shell sees it closed"

echo "== Settings open across a restart of the shell"
ui settingsPage network >/dev/null
check 'wait_for "[ \"\$(st page)\" = network ]"' "Settings open on Network"
p=$(app_pid)
P basalt-shell-ui restart >/dev/null 2>&1
sleep 3
check 'wait_for "ui surfaces >/dev/null && [[ \$(ui surfaces) == *\"settings page:network\"* ]]"' "the restarted shell sees Settings open on Network ($(ui surfaces))"
check '[ "$(app_pid)" = "$p" ] && [ "$(st role)" = settings ]' "the same Settings, back with the settings role"
ui settingsPage displays >/dev/null
check 'wait_for "[ \"\$(st page)\" = displays ]"' "the restarted shell sends it to Displays"
close_app

echo "== from the launcher's desktop entry and a terminal"
P setsid -f basalt-settings network >/dev/null 2>&1
check 'wait_for "[ \"\$(st page)\" = network ]"' "basalt-settings network starts it on Network"
check '[ "$(domain "$(app_pid)")" = basalt_settings_t ]' "started from the person's domain, it still runs in basalt_settings_t"
close_app
P setsid -f gtk-launch org.basalt.Settings >/dev/null 2>&1 || P setsid -f sh -c "$(grep '^Exec=' /usr/share/applications/org.basalt.Settings.desktop | cut -d= -f2-)"
check 'wait_for "[ -n \"\$(app_pid)\" ]"' "the desktop entry (Exec=basalt-settings) opens it"
close_app

echo "== an agent's settings_open (MCP), confirmed by the person"
P basalt-shell propose settings.open '{"page":"voice"}' >/tmp/propose.out 2>&1 &
sleep 2.5
# The sheet focuses Decline; Right then Return confirms once it is armed.
P wtype -k Right; sleep 0.3; P wtype -k Return
check 'wait_for "[ \"\$(st page)\" = voice ]"' "the confirmed settings.open starts Settings on Voice"
wait
grep -q '"status": "applied"' /tmp/propose.out || cat /tmp/propose.out
close_app

echo "== what others cannot do"
cat >/tmp/hello.py <<'PY'
import json, socket, sys
s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1])
s.sendall(b'{"id":1,"op":"hello","args":{"role":"settings"}}\n')
print(json.loads(s.makefile().readline()).get("error", "granted"))
PY
check '[[ $(P python3 /tmp/hello.py "$rt/basalt-shell/shell.sock") == *"reserved for the Settings program"* ]]' "a process of the person (unconfined_t) is refused the settings role"
check '[ -z "$(app_pid)" ]' "no Settings running"
P env BASALT_APP=settings setsid -f quickshell -p /usr/share/basalt-shell/qml/settings.qml >/dev/null 2>&1
check 'wait_for "[ -n \"\$(app_pid)\" ]"' "Settings' QML started directly with Quickshell (not through its launcher)"
d=$(app_pid)
check 'wait_for "[ \"\$(P timeout 5 quickshell ipc --pid $d call settings role 2>/dev/null)\" = agent ]"' "it runs in $(domain "$d") and gets the agent role only"
close_app
check '[[ $(P basalt-shell ctl settings.launch "{\"page\":\"about\"}" 2>&1) == *"only the shell UI"* ]]' "an agent (basalt_agent_mcp_t) cannot open Settings without a confirmation"
check '[[ $(P basalt-shell ctl settings.confirm "{\"kind\":\"assistant\",\"id\":\"p-000000\"}" 2>&1) == *"only Settings"* ]]' "an agent cannot ask the shell for Settings' confirmations"
if command -v sesearch >/dev/null; then
  check '[ -z "$(sesearch -A -s basalt_agent_domain -t basalt_settings_exec_t -c file -p execute 2>/dev/null)" ]' "no agent domain may execute Settings' launcher"
  check '[ -z "$(sesearch -A -s basalt_agent_domain -t basalt_settings_t -c process -p transition 2>/dev/null)$(sesearch -A -s basalt_agent_domain -t basalt_settings_t -c process -p ptrace 2>/dev/null)" ]' "no agent domain may become or trace basalt_settings_t"
  echo "     entered from: $(sesearch -T -t basalt_settings_exec_t -c process 2>/dev/null | awk '{print $2}' | sort -u | tr '\n' ' ')"
fi

echo "== denials"
den=$(ausearch --input-logs -m avc -ts $start </dev/null 2>/dev/null | grep -E 'basalt_(settings|shell)' | grep -v 'denied  { dyntransition }' )
check '[ -z "$den" ]' "no AVC denials for the shell's domains during the run"
[ -n "$den" ] && echo "$den" | head -20
echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
