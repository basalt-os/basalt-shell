#!/bin/bash
# Inside the test container, after sway.sh: the screenshot tool on niri.
# niri has no headless backend, so it runs nested in a headless sway (as
# scripts/dev/headless.sh does), with its output at 150%. Keys and the
# pointer go to the host sway (lab/screenshot/input, a standard keymap),
# which passes them to niri's window as a keyboard and a mouse: niri reads
# key codes with its own keymap, so wtype's generated keymap does not
# reach its bindings. Checks: the shipped shortcuts include binds Print,
# Shift+Print and Alt+Print in niri; the frozen frame has the output's
# native size; a drag selects at 150%; Space and Return copy the whole
# display; Shift+Print and Ctrl+S save it; Escape cancels. Screenshots go
# to /out/niri-*.png. Exit status 1 when a check fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
shots=$HOME/Pictures/Screenshots
png() { python3 -I /src/lab/screenshot/png.py "$@"; }
pass=0
fail=0
check() {
  local i
  for i in $(seq 1 24); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
}
running() { grep -qlx "$1" /proc/[0-9]*/comm 2>/dev/null; }
[ -x /tmp/input ] || (cd /tmp/src && GOTOOLCHAIN=local go build -o /tmp/input ./lab/screenshot/input) || { echo "FAIL  the lab input helper does not build"; exit 1; }

echo "== Stop the sway session, start niri nested in a headless sway"
export WAYLAND_DISPLAY=wayland-1
SWAYSOCK=$(find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' | head -1) swaymsg exit >/dev/null 2>&1
for _ in $(seq 1 60); do running sway || running basalt-shelld || running quickshell || break; sleep 0.25; done
rm -f "$XDG_RUNTIME_DIR"/wayland-* "$XDG_RUNTIME_DIR"/sway-ipc.*.sock
printf 'output HEADLESS-1 resolution 1920x1200\n' >/tmp/host.conf
WLR_BACKENDS=headless WLR_LIBINPUT_NO_DEVICES=1 WLR_HEADLESS_OUTPUTS=1 WLR_RENDERER=pixman nohup sway -c /tmp/host.conf >/tmp/host.log 2>&1 &
for _ in $(seq 1 40); do [ -S "$XDG_RUNTIME_DIR/wayland-1" ] && break; sleep 0.25; done
HOST=wayland-1
SWAYSOCK=$(find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' | head -1)
export SWAYSOCK QT_QUICK_BACKEND=software
nohup dbus-run-session -- basalt-session niri >/tmp/niri-session.log 2>&1 &
# niri's own display, then the shell UI on it (basalt-shell-ui ipc picks
# the Quickshell of this display, not one left from the sway session).
niri_display=""
for _ in $(seq 1 80); do
  niri_display=$(find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'wayland-*' ! -name '*.lock' ! -name "$HOST" -printf '%f\n' | head -1)
  [ -n "$niri_display" ] && break
  sleep 0.25
done
export WAYLAND_DISPLAY=$niri_display
up=no
for _ in $(seq 1 160); do
  if basalt-shell-ui ipc call screenshot state >/dev/null 2>&1; then up=yes; break; fi
  sleep 0.5
done
check '[ "$up" = yes ]' "the niri session and the shell came up (display $niri_display)"
NIRI_SOCKET=$(find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'niri.*.sock' | head -1)
export NIRI_SOCKET
out=$(niri msg -j outputs | jq -r 'keys[0]')
niri msg output "$out" scale 1.5 >/dev/null 2>&1
sleep 1
niri msg -j outputs | jq -c '.[] | {name, logical, mode: .modes[.current_mode]}'
check 'grep -q "Shift+Print" ~/.config/basalt-shell/niri/basalt-shortcuts.kdl' "basalt-session put the shortcuts include next to niri's config"
ui() { basalt-shell-ui ipc call "$@" 2>/dev/null; }
st() { ui screenshot state | jq -r "$1"; }
# Input through the host sway (its layout: the one 1920x1200 output).
H() { printf '%s\n' "$@" | WAYLAND_DISPLAY=$HOST /tmp/input 1920 1200 2>/dev/null; sleep 0.5; }
k() { local c; for c in "$@"; do H "key $c"; done; }
# A keyboard kept on the host for the whole run: niri's window gets the
# keyboard focus and a keymap once, before the first key.
WAYLAND_DISPLAY=$HOST wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
trap 'kill $keeper 2>/dev/null' EXIT
sleep 1
read -r nx ny < <(swaymsg -t get_tree | jq -r '.. | select(.app_id? == "niri") | .rect | "\(.x) \(.y)"')
echo "      niri's window at $nx,$ny in the host"

echo "== Print, a drag, Escape"
k print
check '[ "$(st .phase)" = select ]' "niri runs the Print binding from the include: the tool opens"
frame=$(head -c 40 "$XDG_RUNTIME_DIR"/basalt-shell/shot/*/0.ppm 2>/dev/null | sed -n 2p)
echo "      frame: $frame (native pixels of $out)"
H "drag $((nx + 400)) $((ny + 300)) $((nx + 1000)) $((ny + 700))"
check 'python3 -c "import sys; sys.exit(0 if 599 <= $(st .plan.width) <= 601 and 399 <= $(st .plan.height) <= 401 else 1)"' "600x400 pixels dragged at 150%: an image of $(st .plan.width)x$(st .plan.height) native pixels"
WAYLAND_DISPLAY=$HOST grim /out/niri-01-select.png
k escape
check '[ "$(st .phase)" = idle ]' "Escape cancels"

echo "== Print, Space, Return"
k print
check '[ "$(st .phase)" = select ]' "Print again"
[ -n "$frame" ] || frame=$(head -c 40 "$XDG_RUNTIME_DIR"/basalt-shell/shot/*/0.ppm 2>/dev/null | sed -n 2p)
k space
check '[ "$(st .phase)" = edit ]' "Space selects the whole display"
WAYLAND_DISPLAY=$HOST grim /out/niri-02-display.png
k return
sleep 1.5
wl-paste --type image/png >/tmp/niri-clip.png 2>/dev/null
check '[ -n "$frame" ] && [ "$(png size /tmp/niri-clip.png 2>/dev/null)" = "$frame" ]' "Return copies the display at its native size ($(png size /tmp/niri-clip.png 2>/dev/null))"

echo "== Shift+Print, Ctrl+S"
before=$(ls "$shots" 2>/dev/null | wc -l)
k shift+print
check '[ "$(st .phase)" = edit ]' "Shift+Print opens on the whole display"
k ctrl+s
check '[ "$(ls "$shots" 2>/dev/null | wc -l)" = $((before + 1)) ]' "Ctrl+S saves a file"
f=$(ls -t "$shots"/*.png 2>/dev/null | head -1)
check '[ -n "$frame" ] && [ "$(png size "$f" 2>/dev/null)" = "$frame" ]' "the file has the display's native size ($(png size "$f" 2>/dev/null))"

echo "== Alt+Print, Escape"
k alt+print
check '[ "$(st .phase)" = edit ]' "Alt+Print opens the tool (no window open: the whole display)"
k escape
check '[ "$(st .phase)" = idle ] && [ -z "$(ls -A "$XDG_RUNTIME_DIR"/basalt-shell/shot 2>/dev/null)" ]' "Escape cancels and removes the frames"

echo
echo "passed $pass, failed $fail"
[ "$fail" -eq 0 ]
