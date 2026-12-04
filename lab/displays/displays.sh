#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh: Settings,
# Displays with the keyboard alone, on a headless sway. A scale is
# applied and left alone until the daemon puts the previous one back; a
# scale is applied and kept; a new session must bring it back; a second
# output (sway's create_output, standing in for a monitor plugged in) is
# arranged above the first; turning it off is reverted from the sheet.
# After each step sway's own IPC says what the outputs use. Screenshots go
# to /out/displays-*.png. Exit status 1 when a check fails.
#
# What a headless sway cannot show: its outputs report no make, model,
# serial, modes or physical size, so the readable default scale (it needs
# the EDID) and the choice of resolution and refresh rate are covered by
# the unit tests (internal/display, internal/shell), not here.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
conf=$HOME/.config/basalt/displays.json
swayconf=$HOME/.config/basalt-shell/displays/sway.conf
pass=0
fail=0
keeper=""

swaysock() { find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | head -1; }
# The shell's IPC; Settings is a program of its own, so what its pages
# hold (the focused control, the drivers page's view) is asked there
# first: a shell surface clicked last may still name its own control
# while Settings has the keyboard.
ui() {
  local r=""
  case $1 in focused | focusedRect | driversView) r=$(basalt-settings ipc call settings "$1" 2>/dev/null) ;; esac
  [ -z "$r" ] && r=$(qs -p "$qml" ipc --any-display call shell "$@" 2>/dev/null)
  [ -n "$r" ] && printf '%s\n' "$r"
  return 0
}
start_keeper() {
  wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
  keeper=$!
  sleep 1
}
trap '[ -n "$keeper" ] && kill $keeper 2>/dev/null' EXIT
k() {
  local spec
  for spec in "$@"; do
    local mods=() key=$spec
    while [[ $key == *+* ]]; do mods+=("${key%%+*}"); key=${key#*+}; done
    local args=()
    for m in "${mods[@]}"; do args+=(-M "$m"); done
    args+=(-k "$key")
    for m in "${mods[@]}"; do args+=(-m "$m"); done
    wtype "${args[@]}"
    sleep 0.45
  done
}
shot() { sleep 0.6; grim -o HEADLESS-1 "/out/displays-$1.png"; }
shot_all() { sleep 0.6; grim "/out/displays-$1.png"; }
expect() {
  local got i
  for i in $(seq 1 20); do
    got=$(ui focused)
    # shellcheck disable=SC2053 # pattern on purpose
    [[ $got == $1 ]] && break
    sleep 0.25
  done
  # shellcheck disable=SC2053
  if [[ $got == $1 ]]; then pass=$((pass + 1)); echo "ok    ${2:-focus} = $got"
  else fail=$((fail + 1)); echo "FAIL  ${2:-focus}: want $1, got '$got' (surfaces: $(ui surfaces))"; fi
}
check() {
  local i
  for i in $(seq 1 20); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
}
# reach KEY [KEYS]: press Tab (or the given key) until the control KEY
# holds the keyboard, at most 25 times.
reach() {
  local i
  for i in $(seq 1 25); do
    [[ $(ui focused) == "$1" ]] && return 0
    k "${2:-Tab}"
  done
  return 1
}
# out NAME FIELD: a field of an output in GET_OUTPUTS (jq path after the output).
out() { swaymsg -t get_outputs -r | jq -r --arg n "$1" ".[] | select(.name == \$n) | $2"; }
# to_apply: from a control below it, Shift+Tab to the Apply bar (its
# group's stop is Reset, or Apply once it was used), Right to Apply.
to_apply() {
  local i f
  for i in $(seq 1 25); do
    f=$(ui focused)
    [[ $f == displays-reset || $f == displays-apply ]] && break
    k shift+Tab
  done
  [[ $(ui focused) == displays-reset ]] && k Right
}
# The person's activity log of the headless session, read as written:
# agents (basalt-shell ctl) read a coarse view of other records.
activity() { tail -n 40 "${BASALT_SHELL_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/basalt-shell-headless}/audit.jsonl" 2>/dev/null; }
open_page() {
  ui settingsPage displays >/dev/null; sleep 1.5
  check '[[ $(ui surfaces) == *"page:displays"* ]]' "Settings opens on Displays"
}
close_settings() { k ctrl+w; sleep 0.6; }

export SWAYSOCK
SWAYSOCK=$(swaysock)
start_keeper

echo "== The page, one display"
open_page
shot 01-page
state=$(basalt-shell ctl displays.state 2>/dev/null)
check '[ "$(jq ".displays | length" <<<"$state")" = 1 ] && [ "$(jq -r ".live" <<<"$state")" = true ]' "displays.state: one display, live"
k Tab
expect "displays-scale-0-100" "Tab into the page: Scale, on 100%"

echo "== 125%, Apply, then nothing: the previous scale comes back"
k Right
expect "displays-scale-0-125" "Right: 125%"
k Return; sleep 0.5
check '[ "$(out HEADLESS-1 .scale)" = 1.0 ]' "choosing does not apply yet (scale still 1)"
to_apply
expect displays-apply "Shift+Tab to the Apply bar, Right: Apply"
shot 02-choice
k Return; sleep 1.5
check '[ "$(out HEADLESS-1 .scale)" = 1.25 ]' "Apply: sway runs HEADLESS-1 at scale 1.25 at once"
check '[ "$(out HEADLESS-1 .rect.width)" = 1280 ]' "the logical width is 1600 / 1.25 = 1280"
expect displays-revert "the sheet opens on Revert"
shot 03-keep-sheet
t0=$(date +%s)
echo "   waiting for the timeout (20 s), no key pressed"
for _ in $(seq 1 60); do
  [ "$(out HEADLESS-1 .scale)" = 1.0 ] && break
  sleep 0.5
done
t1=$(date +%s)
check '[ "$(out HEADLESS-1 .scale)" = 1.0 ]' "not kept: scale 1 is back after $((t1 - t0)) s"
check '[ $((t1 - t0)) -ge 17 ] && [ $((t1 - t0)) -le 25 ]' "the previous scale came back after about 20 s ($((t1 - t0)) s from the sheet)"
check 'activity | grep -q "display settings reverted: not kept in time"' "the activity log: reverted, not kept in time"
check '[ ! -e "$conf" ]' "nothing saved"
shot 04-timed-out
close_settings

echo "== 125%, Apply, Settings closed during the countdown: the daemon reverts"
# Settings is a program of its own; the keep-or-revert timer is the
# daemon's, so closing (or losing) Settings does not keep a change.
open_page
reach displays-scale-0-100
k Right; k Return; sleep 0.5
to_apply
k Return; sleep 1.5
check '[ "$(out HEADLESS-1 .scale)" = 1.25 ]' "Apply: scale 1.25"
expect displays-revert "the sheet opens on Revert"
t0=$(date +%s)
# The window's close (its title bar, Super+Q): the sheet holds the
# keyboard, so Ctrl+W does not reach the window here.
for p in $(pgrep -u "$(id -u)" -x quickshell); do
  { tr '\0' '\n' <"/proc/$p/environ"; } 2>/dev/null | grep -qx BASALT_APP=settings && swaymsg "[pid=$p] kill" >/dev/null
done
check '! basalt-settings ipc call settings page >/dev/null 2>&1' "Settings closed (its process ended) during the countdown"
for _ in $(seq 1 60); do
  [ "$(out HEADLESS-1 .scale)" = 1.0 ] && break
  sleep 0.5
done
t1=$(date +%s)
check '[ "$(out HEADLESS-1 .scale)" = 1.0 ] && [ $((t1 - t0)) -ge 15 ] && [ $((t1 - t0)) -le 25 ]' "the daemon reverted without Settings after $((t1 - t0)) s"
check '[ ! -e "$conf" ]' "nothing saved"

echo "== 150%, Apply, Keep"
open_page
reach displays-scale-0-100
expect "displays-scale-0-100" "Tab reaches Scale, on 100%"
k Right Right
expect "displays-scale-0-150" "Right, Right: 150%"
k Return; sleep 0.5
to_apply
k Return; sleep 1.5
expect displays-revert "the sheet opens on Revert"
check '[ "$(out HEADLESS-1 .scale)" = 1.5 ]' "scale 1.5 applied"
k shift+Tab
expect displays-keep "Shift+Tab: Keep changes"
k Return; sleep 1
check 'jq -e ".layouts[-1].displays[0] | .key == \"Unknown Unknown Unknown @HEADLESS-1\" and .scale == 1.5" "$conf" >/dev/null' "displays.json: HEADLESS-1 (no identity: by connector) at 1.5"
check 'grep -q "^# Managed by basalt-shell (Settings, Displays)" "$swayconf"' "sway's start-up file written"
check '! grep -q "^output" "$swayconf"' "no output line for a display without an identity (start-up file)"
check 'activity | grep -q "display settings kept"' "the activity log: kept"
sleep 21
check '[ "$(out HEADLESS-1 .scale)" = 1.5 ]' "still 1.5 after the timeout (kept)"
shot 05-kept
close_settings

echo "== A new session: 150% comes back"
kill "$keeper" 2>/dev/null
keeper=""
running() { grep -qlx "$1" /proc/[0-9]*/comm 2>/dev/null; }
swaymsg exit >/dev/null 2>&1
for _ in $(seq 1 60); do running sway || break; sleep 0.25; done
for _ in $(seq 1 60); do running basalt-shelld || break; sleep 0.25; done
rm -f "$XDG_RUNTIME_DIR"/wayland-1 "$XDG_RUNTIME_DIR"/wayland-1.lock
BASALT_HEADLESS_SIZE=1600x1000 nohup dbus-run-session -- basalt-session headless >/tmp/session2.log 2>&1 &
up=no
for _ in $(seq 1 120); do
  if [ -S "$XDG_RUNTIME_DIR/wayland-1" ] && ui surfaces >/dev/null 2>&1 && basalt-shell ctl displays.state >/dev/null 2>&1; then up=yes; break; fi
  sleep 0.5
done
check '[ "$up" = yes ]' "the new session came up"
SWAYSOCK=$(swaysock)
check '[ "$(out HEADLESS-1 .scale)" = 1.5 ]' "the new session's HEADLESS-1 runs at 1.5 (the headless session starts it at 1)"
check 'activity | grep -q "display settings restored"' "the activity log: restored"
start_keeper
open_page
shot 06-restored
close_settings

echo "== A second display connected"
swaymsg create_output >/dev/null
check '[ "$(swaymsg -t get_outputs -r | jq length)" = 2 ]' "sway has HEADLESS-2"
check '[ "$(basalt-shell ctl displays.state 2>/dev/null | jq ".displays | length")" = 2 ]' "displays.state lists two displays"
check '[ "$(out HEADLESS-1 .scale)" = 1.5 ]' "HEADLESS-1 keeps its 1.5"
open_page
shot_all 07-two-displays
shot 07-two-displays-page

echo "== One above the other (an arrangement alone: saved at once)"
reach displays-dir-row
expect displays-dir-row "Tab reaches the arrangement, on Next to each other"
k Right
expect displays-dir-column "Right: One above the other"
k Return; sleep 0.5
to_apply
k Return; sleep 1.5
check '[ "$(ui surfaces)" != *sheet* ] && [ "$(basalt-shell ctl displays.state 2>/dev/null | jq -r ".pending")" = null ]' "no sheet: nothing waits to be kept"
check '[ "$(out HEADLESS-1 .rect.y)" = 0 ] && [ "$(out HEADLESS-2 .rect.y)" = "$(out HEADLESS-1 .rect.height)" ]' "HEADLESS-2 is right below HEADLESS-1 (y = $(out HEADLESS-2 .rect.y))"
check '[ "$(out HEADLESS-1 .rect.x)" = $(( ($(out HEADLESS-2 .rect.width) - $(out HEADLESS-1 .rect.width)) / 2 )) ]' "HEADLESS-1 is centered above it (x = $(out HEADLESS-1 .rect.x))"
check 'jq -e "[.layouts[-1].displays[].key] | length == 2" "$conf" >/dev/null' "displays.json: a layout for the two displays"
check 'activity | grep -q "display arrangement"' "the activity log: display arrangement"
shot_all 08-column

echo "== Turn the second display off, then Revert"
# The cards come by number (1 is the main display: neither output is a
# built-in panel here, so the larger one), not in sway's order: find
# HEADLESS-2's card, and check the numbering on the way.
nums=$(basalt-shell ctl displays.state 2>/dev/null | jq -r '[.displays[] | "\(.number):\(.name)"] | join(" ")')
check '[[ "$nums" == "1:"*" 2:"* ]] && [ "$(basalt-shell ctl displays.state 2>/dev/null | jq -r "[.displays[] | select(.main)] | length")" = 1 ]' "the displays by number, one main display ($nums)"
idx=$(basalt-shell ctl displays.state 2>/dev/null | jq -r '[.displays[].name] | index("HEADLESS-2")')
reach "displays-enable-$idx"
expect "displays-enable-$idx" "Tab reaches Use HEADLESS-2"
k Return; sleep 0.5
to_apply
k Return; sleep 1.5
check '[ "$(out HEADLESS-2 .active)" = false ]' "HEADLESS-2 is off"
expect displays-revert "the sheet opens on Revert"
shot 09-off-sheet
k Return; sleep 1.5
check '[ "$(out HEADLESS-2 .active)" = true ] && [ "$(out HEADLESS-2 .rect.y)" = "$(out HEADLESS-1 .rect.height)" ]' "Revert: HEADLESS-2 is on again, below HEADLESS-1"
check 'activity | grep -q "display settings reverted"' "the activity log: reverted"
shot_all 10-reverted
close_settings

echo
echo "passed $pass, failed $fail"
[ "$fail" -eq 0 ]
