#!/bin/bash
# Memory of the shell UI, surface by surface (docs/performance.md). Runs
# inside a Basalt session as the person (the dev container's headless
# session from run.sh, or a VM's desktop session over SSH): opens each
# surface through the shell's IPC, waits, reads the memory, closes it,
# waits, reads again. Prints one table on stdout.
#
#   lab/perf/measure.sh                    every step
#   STEPS="rest launcher settings20" lab/perf/measure.sh
#   SETTLE=3 lab/perf/measure.sh           seconds to wait after each change
#   LOCK_PASS=... STEPS="rest lock" lab/perf/measure.sh   the lock screen,
#                                          unlocked by typing the password
#
# Needs: the shell's IPC (basalt-shell-ui ipc, or UI_IPC="qs -p QML ipc
# --any-display"), python3, and for some steps foot and wtype. Columns:
# lab/perf/mem.py. "app" rows are the Settings program (basalt-settings),
# when it runs as its own process.
set -uo pipefail
here=$(dirname "$(readlink -f "$0")")
settle=${SETTLE:-3}
ipc=${UI_IPC:-basalt-shell-ui ipc}
steps=${STEPS:-rest launcher quicksettings notifications activity network commandbar windowmenu screenshot settings settings20 rest}
pages="appearance tokens motion windows dock displays keyboard pointer network bluetooth ai voice updates drivers about"

ui() { $ipc call shell "$@" 2>/dev/null; }
# The shell UI: a Quickshell process on this display that is not the
# Settings program (BASALT_APP=settings in its environment).
pid_of() {
  local want=$1 p env
  for p in $(pgrep -u "$(id -u)" -x quickshell; pgrep -u "$(id -u)" -x qs); do
    env=$( { tr '\0' '\n' <"/proc/$p/environ"; } 2>/dev/null) || continue
    [ -n "$env" ] || continue
    grep -qx "WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-wayland-1}" <<<"$env" || continue
    # A fork of the UI (the PAM helper of the lock screen) is not the UI.
    [ "$(cat "/proc/$(awk '{print $4}' "/proc/$p/stat")/comm" 2>/dev/null)" = quickshell ] && continue
    if grep -qx BASALT_APP=settings <<<"$env"; then [ "$want" = app ] && echo "$p"; else [ "$want" = ui ] && echo "$p"; fi
  done | head -1
}
row() {
  local label=$1 p a
  p=$(pid_of ui)
  if [ -z "$p" ]; then printf '%-30s %s\n' "$label" "no shell UI"; return; fi
  printf '%-30s %s\n' "$label" "$(python3 -I "$here/mem.py" "$p")"
  a=$(pid_of app)
  [ -n "$a" ] && printf '%-30s %s\n' "  app: $label" "$(python3 -I "$here/mem.py" "$a")"
  return 0
}
wait_settle() { sleep "$settle"; }
outputs() { swaymsg -t get_outputs -r 2>/dev/null | python3 -I -c 'import json,sys; print(len([o for o in json.load(sys.stdin) if o.get("active")]))' 2>/dev/null || echo "?"; }
surface() {
  ui open "$1" >/dev/null; wait_settle; row "$1 open"
  ui close >/dev/null; wait_settle; row "$1 closed"
}
# Close Settings: the window's own Ctrl+W (the program or the window ends).
settings_close() {
  ui toggle settings >/dev/null
  wait_settle
}

printf '%-30s %s\n' "step (outputs: $(outputs))" "$(python3 -I "$here/mem.py" --header)"
for s in $steps; do
  case $s in
    rest) wait_settle; row "at rest" ;;
    launcher|quicksettings|notifications|activity|network|bluetooth|commandbar) surface "$s" ;;
    windowmenu)
      if command -v foot >/dev/null; then
        swaymsg exec foot >/dev/null 2>&1; sleep 2
        ui window menu >/dev/null; wait_settle; row "window menu open"
        ui close >/dev/null; wait_settle; row "window menu closed"
        swaymsg '[app_id="foot"] kill' >/dev/null 2>&1; wait_settle
      fi ;;
    screenshot)
      $ipc call screenshot take region >/dev/null 2>&1; wait_settle; row "screenshot open"
      wtype -k Escape 2>/dev/null; wait_settle; row "screenshot closed" ;;
    settings)
      for p in $pages; do
        ui settingsPage "$p" >/dev/null; wait_settle; row "settings $p"
      done
      settings_close; row "settings closed" ;;
    lock)
      [ -n "${LOCK_PASS:-}" ] || { echo "lock: LOCK_PASS is not set" >&2; continue; }
      $ipc call lock lock >/dev/null 2>&1; wait_settle; row "lock screen shown"
      wtype "$LOCK_PASS"; wtype -k Return; wait_settle; wait_settle; row "lock screen unlocked" ;;
    settings20)
      for _ in $(seq 1 20); do
        ui settingsPage appearance >/dev/null; sleep 1.5
        ui toggle settings >/dev/null; sleep 1
      done
      wait_settle; row "settings x20 closed" ;;
    *) echo "unknown step $s" >&2 ;;
  esac
done
