#!/bin/bash
# Inside the dev container, after lab/keyboard/session.sh: Settings as its
# own program. Opens it from the shell (as the panel's and the quick
# settings' buttons do), checks its daemon role, a second open (the same
# process goes to the new page), the toggle that closes it, and that its
# process is gone. Exit status 1 when a check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
qml=/tmp/stage/usr/share/basalt-shell/qml
ui() { qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null; }
st() { basalt-settings ipc call settings "$@" 2>/dev/null; }
pass=0 fail=0
ok() { echo "PASS $*"; pass=$((pass + 1)); }
bad() { echo "FAIL $*"; fail=$((fail + 1)); }
app_pid() {
  local p
  for p in $(pgrep -x quickshell); do
    tr '\0' '\n' <"/proc/$p/environ" 2>/dev/null | grep -qx BASALT_APP=settings && { echo "$p"; return; }
  done
}
wait_for() { local i; for i in $(seq 1 40); do eval "$1" && return 0; sleep 0.25; done; return 1; }

[ -z "$(app_pid)" ] && ok "no Settings process at rest" || bad "a Settings process runs at rest"
ui settingsPage keyboard >/dev/null
if wait_for '[ -n "$(app_pid)" ] && [ "$(st page)" = keyboard ]'; then ok "Settings started on the keyboard page"; else bad "Settings did not start ($(st page))"; tail -20 /tmp/session.log; fi
p1=$(app_pid)
[ "$(st role)" = settings ] && ok "its daemon role is settings" || bad "role: $(st role)"
[ "$(ui surfaces)" != "" ] || true
ui surfaces | grep -qw settings && ok "the shell sees Settings open" || bad "the shell does not see Settings open: $(ui surfaces)"
ui settingsPage displays >/dev/null
if wait_for '[ "$(st page)" = displays ]'; then ok "a second open goes to the displays page"; else bad "second open: page $(st page)"; fi
[ "$(app_pid)" = "$p1" ] && ok "the same process (single instance)" || bad "another process: $(app_pid) vs $p1"
basalt-settings about >/dev/null 2>&1
if wait_for '[ "$(st page)" = about ]'; then ok "basalt-settings about goes to About in the running one"; else bad "basalt-settings about: page $(st page)"; fi
[ "$(pgrep -x quickshell | wc -l)" -le 2 ] && ok "no third Quickshell" || bad "Quickshell processes: $(pgrep -x quickshell | tr '\n' ' ')"
ui toggle settings >/dev/null
if wait_for '[ -z "$(app_pid)" ]'; then ok "the toggle closed Settings, its process ended"; else bad "Settings still runs after the toggle"; fi
if wait_for '! ui surfaces | grep -qw settings'; then ok "the shell sees Settings closed"; else bad "the shell still sees Settings open"; fi
basalt-settings network >/dev/null 2>&1 &
if wait_for '[ "$(st page)" = network ]'; then ok "basalt-settings network starts it on Network"; else bad "basalt-settings network: $(st page)"; fi
st close >/dev/null
if wait_for '[ -z "$(app_pid)" ]'; then ok "closed through its IPC"; else bad "still running"; fi
echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
