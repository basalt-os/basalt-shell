#!/bin/bash
# Bluetooth with a real bluetoothd in a lab VM with SELinux enforcing and
# the basalt_shell module loaded (the VM of lab/network: run-net-vm.sh,
# vm-prep.sh, dev-install.sh, a desktop session of the person "basalt" on
# sway). There is no radio: the kernel's virtual controller (hci_vhci)
# with BlueZ's emulator, btvirt, makes two controllers that hear each
# other, hci0 (the computer's) and hci1 (the other device).
# Run as root in the VM:  bash vm.sh OUTDIR BTVIRT
# BTVIRT is BlueZ's emulator/btvirt, built from BlueZ's sources (Fedora
# does not package it): see lab/bluetooth/README.md.
# Checks the service starting, power, airplane mode, scanning, pairing
# with numeric comparison through the shell's sheet (both controllers ask
# the session's agent), what connecting says without a profile, forget,
# what agents read, and the AVC denials of the run. Screenshots go to
# OUTDIR. Exit status 1 when a check fails.
set -uo pipefail
out=${1:-/tmp/bluetooth-vm}
btvirt=${2:?btvirt binary}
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
wait_for() { local i; for i in $(seq 1 ${2:-80}); do eval "$1" && return 0; sleep 0.25; done; return 1; }
shot() { sleep 0.8; P grim "/tmp/bt-vm-$1.png" && cp "/tmp/bt-vm-$1.png" "$out/"; }
k() { local key; for key in "$@"; do P wtype -k "$key"; sleep 0.35; done; }
# reach NAME: Tab in Settings until NAME has the keyboard.
reach() { local i; for i in $(seq 1 50); do [ "$(st focused)" = "$1" ] && return 0; k Tab; done; return 1; }
status() { P basalt-shell ctl bluetooth.status 2>/dev/null | tr -d ' \n'; }
prop() { busctl get-property org.bluez "$1" "$2" "$3" 2>/dev/null | awk '{print $2}'; }
addr_of() { prop "/org/bluez/$1" org.bluez.Adapter1 Address | tr -d '"'; }
devpath() { echo "/org/bluez/$1/dev_$(echo "$2" | tr : _)"; }
answer_questions() {
  # Each controller asks the session's agent: the person compares the
  # number and pairs (Right to Pair, after the sheet's 0.7 s).
  local i n=0
  for i in $(seq 1 40); do
    if [ -n "$(ui btQuestion)" ]; then
      shot "q$n"; sleep 0.9; k Right Return; n=$((n + 1)); sleep 1
    fi
    [ "$(prop "$(devpath hci0 "$peer")" org.bluez.Device1 Paired)" = true ] && [ -z "$(ui btQuestion)" ] && break
    sleep 0.5
  done
  echo "     answered $n question(s)"
}

echo "== the service"
modprobe hci_vhci
"$btvirt" -l2 >/tmp/btvirt.log 2>&1 &
vpid=$!
trap 'kill $vpid 2>/dev/null' EXIT
check 'wait_for "[ -e /sys/class/bluetooth/hci1 ]"' "two virtual controllers (hci0, hci1)"
# A controller appearing starts bluetooth.target (Fedora's preset enables
# bluetoothd), and a client of the session's audio asks D-Bus to start it
# again as soon as it stops: mask it for this boot only to see the shell
# without it, then let it start.
sleep 2
systemctl mask --runtime --quiet bluetooth
systemctl stop bluetooth
jstart=$(date '+%F %T')
check 'wait_for "[ \"\$(status | jq -r .available 2>/dev/null)\" = false ]"' "without bluetoothd, agents read Bluetooth unavailable"
ui settingsPage bluetooth >/dev/null
check 'wait_for "[ \"\$(st page)\" = bluetooth ]"' "Settings, Bluetooth says the service is not running (screenshot)"
shot 00-no-service
st close >/dev/null
systemctl unmask --runtime --quiet bluetooth
systemctl start bluetooth
check 'wait_for "[ \"\$(status | jq -r .adapter)\" = true ]"' "bluetoothd started: the daemon follows it ($(status))"
check 'wait_for "journalctl _UID=$uid --since \"$jstart\" --no-pager | grep -c \"pairing agent registered\" >/dev/null"' "the shell's pairing agent registered with bluetoothd"

echo "== power"
ui toggle bluetooth >/dev/null
check 'wait_for "[[ \$(ui surfaces) == *bluetooth* ]]"' "the popover opens"
[ "$(ui btState | cut -d' ' -f1)" = on ] || k Return
check 'wait_for "[[ \$(ui btState) == on* ]] && [ \"\$(prop /org/bluez/hci0 org.bluez.Adapter1 Powered)\" = true ]"' "the switch turns hci0 on (BlueZ: Powered $(prop /org/bluez/hci0 org.bluez.Adapter1 Powered))"
shot 01-popover-on
k Escape
check '[ "$(status | jq -r .on)" = true ]' "agents read it on"

echo "== airplane mode and Bluetooth"
modprobe mac80211_hwsim radios=1 2>/dev/null
rfkill block all
check 'wait_for "[[ \$(ui btState) == off* ]]"' "airplane mode (every radio blocked): the shell shows Bluetooth off"
check '[ "$(status | jq -r .blocked)" = true ]' "agents read it blocked"
ui toggle bluetooth >/dev/null
sleep 1
shot 02-airplane
k Return
check 'wait_for "[[ \$(ui btState) == on* ]]"' "the switch turns Bluetooth on again"
check '! rfkill list bluetooth | grep -c "Soft blocked: yes" >/dev/null' "only the Bluetooth radios were unblocked"
check '! rfkill list wlan | grep -c "Soft blocked: no" >/dev/null || [ -z "$(rfkill list wlan)" ]' "the Wi-Fi radio stays blocked ($(rfkill list wlan | grep -c 'Soft blocked: yes') blocked)"
rfkill unblock all
k Escape

echo "== pairing with numeric comparison, through the shell's sheet"
# The other device: hci1, on, visible, pairable.
busctl set-property org.bluez /org/bluez/hci1 org.bluez.Adapter1 Powered b true
busctl set-property org.bluez /org/bluez/hci1 org.bluez.Adapter1 Alias s "Lab Peer"
busctl set-property org.bluez /org/bluez/hci1 org.bluez.Adapter1 Discoverable b true
peer=$(addr_of hci1)
echo "     the other device is $peer"
ui settingsPage bluetooth >/dev/null
check 'wait_for "[ \"\$(st page)\" = bluetooth ]"' "Settings opens on Bluetooth (it scans while shown)"
check 'wait_for "busctl introspect org.bluez $(devpath hci0 "$peer") >/dev/null 2>&1" 120' "the scan finds the other device"
shot 03-settings-nearby
k Return
check 'reach "bt-settings-pair:dev_$(echo "$peer" | tr : _)"' "its Pair button is reached with Tab"
k Return
check 'wait_for "[[ \$(ui btQuestion) == confirm* ]]" 60' "the shell's sheet asks to compare the number ($(ui btQuestion))"
check '[ "$(P timeout 5 basalt-shell-ui ipc call shell focused)" = bt-question-no ]' "it opens on Cancel"
answer_questions
check 'wait_for "[ \"\$(prop $(devpath hci0 "$peer") org.bluez.Device1 Paired)\" = true ]"' "BlueZ says the device is paired"
check '[ "$(prop "$(devpath hci0 "$peer")" org.bluez.Device1 Trusted)" = true ]' "paired at the person's request, it is trusted"
check 'wait_for "[[ \$(ui btState) == *paired=1* ]]"' "the shell lists it ($(ui btState))"
shot 04-paired
check '! journalctl --since "$jstart" --no-pager | grep -cE "passkey [0-9]{6}|code [0-9]{6}" >/dev/null' "the number is in no log"
check '[ "$(jq -c "select(.kind == \"bluetooth.pairing\") | .data | keys" /home/basalt/.local/state/basalt-shell/audit.jsonl | sort -u | tr -d "\n")" = "[\"incoming\",\"question\"]" ]' "the activity records of the questions carry no code (only the kind of question and whether the device asked)"

echo "== what agents read and do"
check '! status | grep -ciE "lab peer|$peer|dev_" >/dev/null' "agents read no name or address: $(status)"
check '[[ $(P basalt-shell ctl bluetooth.forget "{\"device\":\"dev_$(echo "$peer" | tr : _)\"}" 2>&1) == *"only the shell UI"* ]]' "an agent cannot forget it"
check '[[ $(P basalt-shell ctl bluetooth.state 2>&1) == *"only the shell UI"* ]]' "an agent cannot read the devices"

echo "== forget"
st open bluetooth >/dev/null
check 'reach "bt-settings-connect:dev_$(echo "$peer" | tr : _)"' "the device's row is reached"
was=$(ui btState)
k Return
check 'wait_for "[ \"\$(ui btState)\" != \"$was\" ]" 60' "the row's button connects or disconnects ($was, then $(ui btState))"
shot 05-connect
k Right Return
check 'reach "bt-settings-trust:dev_$(echo "$peer" | tr : _)"' "More shows trust and forget"
k Right Return Right Return
check 'wait_for "! busctl introspect org.bluez $(devpath hci0 "$peer") org.bluez.Device1 2>/dev/null | grep -c \"Paired.*true\" >/dev/null"' "forgotten (BlueZ no longer has it paired)"
st close >/dev/null

echo "== denials"
den=$(ausearch --input-logs -m avc -ts $start </dev/null 2>/dev/null | grep -E 'basalt_(settings|shell)|bluetooth_t' | grep -v 'denied  { dyntransition }')
check '[ -z "$den" ]' "no AVC denials for the shell's domains or bluetoothd during the run"
[ -n "$den" ] && echo "$den" | head -20
echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
