#!/bin/bash
# Inside the dev container, after lab/keyboard/session.sh: what each part
# of the always-on shell weighs. For each variant, shell.qml is rewritten
# in the staged tree without some components, the shell UI is restarted,
# and its memory at rest is read (one output). Development aid for
# docs/performance.md; it changes only the container's staged copy.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
here=$(dirname "$(readlink -f "$0")")
qml=/tmp/stage/usr/share/basalt-shell/qml
cp "$qml/shell.qml" /tmp/shell.qml.orig
# The session UI's own environment (renderer and platform variables), kept
# for each restart.
# The shell UI: this user's Quickshell that is not Settings nor a fork of
# the UI (the lock screen's PAM helper).
ui_pid() {
  local p env
  for p in $(pgrep -u "$(id -u)" -x quickshell); do
    env=$( { tr '\0' '\n' <"/proc/$p/environ"; } 2>/dev/null) || continue
    grep -qx BASALT_APP=settings <<<"$env" && continue
    [ "$(cat "/proc/$(awk '{print $4}' "/proc/$p/stat")/comm" 2>/dev/null)" = quickshell ] && continue
    echo "$p"; return
  done
}
uienv=()
measure() {
  local label=$1 p
  p=$(ui_pid)
  if [ ${#uienv[@]} = 0 ] && [ -n "$p" ]; then mapfile -d '' uienv <"/proc/$p/environ"; fi
  # Only the UI this script started or the session's, by its pid.
  [ -n "$p" ] && kill "$p"
  for _ in $(seq 1 20); do [ -z "$(ui_pid)" ] && break; sleep 0.25; done
  ( setsid env -i "${uienv[@]}" quickshell -p "$qml" >/tmp/ui-bisect.log 2>&1 & )
  for _ in $(seq 1 60); do qs -p "$qml" ipc --any-display call shell surfaces >/dev/null 2>&1 && break; sleep 0.5; done
  sleep "${SETTLE:-8}"
  printf '%-34s %s\n' "$label" "$(python3 -I "$here/mem.py" "$(ui_pid)")"
}
variant() {
  local label=$1; shift
  cp /tmp/shell.qml.orig "$qml/shell.qml"
  local c
  for c in "$@"; do
    sed -i "/^    $c {}\$/d" "$qml/shell.qml"
  done
  measure "$label"
}
printf '%-34s %s\n' "variant" "$(python3 -I "$here/mem.py" --header)"
variant "full"
variant "no Lock" Lock
variant "no Launcher" Launcher
variant "no CommandBar" CommandBar
variant "no QuickSettings" QuickSettings
variant "no Drawer" Drawer
variant "no PowerMenu" PowerMenu
variant "no WindowMenu DockMenu" WindowMenu DockMenu
variant "no ModelCard VoiceHud" ModelCard VoiceHud
variant "no Polkit Secret Confirm Chooser" PolkitDialog SecretDialog ConfirmSheet ChooserSheet
variant "no NetworkPopover" NetworkPopover
variant "no Lock, menus, cards, sheets" Lock WindowMenu DockMenu ModelCard VoiceHud PolkitDialog SecretDialog ConfirmSheet ChooserSheet
variant "none of the above" Lock Launcher CommandBar QuickSettings Drawer PowerMenu WindowMenu DockMenu ModelCard VoiceHud PolkitDialog SecretDialog ConfirmSheet ChooserSheet NetworkPopover GridOverlay AgentFrame Popups UpdateNotice
cp /tmp/shell.qml.orig "$qml/shell.qml"
measure "full again"
