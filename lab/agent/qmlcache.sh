#!/bin/bash
# The shell UI's start with and without Qt's QML disk cache: the time from
# the end of the UI process (its unit starts it again after 1 s) until it
# answers on its IPC, N times each. As the person, in the session:
#   qmlcache.sh [N]
set -uo pipefail
n=${1:-3}
ui_pid() {
  # (a process may end while it is looked at)
  local p
  for p in $(pgrep -u "$(id -u)" -x quickshell); do
    tr "\0" "\n" <"/proc/$p/environ" 2>/dev/null | grep -qx BASALT_APP=settings || { echo "$p"; return; }
  done
}
once() {
  local old t0
  old=$(ui_pid)
  t0=$(date +%s%N)
  kill -9 "$old"
  until p=$(ui_pid) && [ -n "$p" ] && [ "$p" != "$old" ] && timeout 2 basalt-shell-ui ipc call shell version >/dev/null 2>&1; do sleep 0.02; done
  echo $(( ($(date +%s%N) - t0) / 1000000 ))
}
for mode in cache nocache; do
  if [ "$mode" = nocache ]; then systemctl --user set-environment QML_DISABLE_DISK_CACHE=1; fi
  once >/dev/null; sleep 12 # the first start after the change (systemd allows 5 starts in 10 s)
  ms=()
  for _ in $(seq "$n"); do ms+=("$(once)"); sleep 12; done
  echo "$mode: ${ms[*]} ms (includes the unit's 1 s restart delay)"
done
systemctl --user unset-environment QML_DISABLE_DISK_CACHE
once >/dev/null
