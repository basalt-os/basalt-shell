#!/bin/bash
# Inside the test container, after lab/keyboard/session.sh: the screenshot
# tool on a headless sway with two outputs, HEADLESS-1 2560x1600 at 150%
# and HEADLESS-2 2560x1080 at 100% to its right (a 16-inch laptop panel
# beside a wide monitor). Keys go through a virtual keyboard (wtype), the
# pointer through a virtual pointer (lab/screenshot/pointer), so both
# reach the shell as a person's would, through the compositor's bindings.
# Checks: Print opens the tool; a selection across both displays gives an
# image at the panel's density; an arrow, a text, a numbered step and a
# blur over a terminal's text; Shift+Return copies and saves; the file's
# size in pixels, the clipboard holds the same PNG, the blur hides the
# text; Shift+Print gives the display's native pixels; Alt+Print the
# focused window; an agent cannot start it; a new shortcut recorded in
# Settings, Keyboard works at once; nothing opens while the screen is
# locked. Screenshots go to /out/shot-*.png. Exit status 1 when a check
# fails.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
qml=/tmp/stage/usr/share/basalt-shell/qml
shots=$HOME/Pictures/Screenshots
frames=$XDG_RUNTIME_DIR/basalt-shell-headless/shot
audit=$HOME/.local/state/basalt-shell-headless/audit.jsonl
png() { python3 -I /src/lab/screenshot/png.py "$@"; }
pass=0
fail=0
keeper=""
SWAYSOCK=$(find "$XDG_RUNTIME_DIR" -maxdepth 1 -name 'sway-ipc.*.sock' | head -1)
export SWAYSOCK
trap '[ -n "$keeper" ] && kill $keeper 2>/dev/null' EXIT

ui() { qs -p "$qml" ipc --any-display call "$@" 2>/dev/null; }
st() { ui screenshot state | jq -r "$1"; }
# The control with the keyboard in Settings (a program of its own).
sf() { basalt-settings ipc call settings focused 2>/dev/null; }
check() {
  local i
  for i in $(seq 1 24); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
}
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
    sleep 0.35
  done
}
grab() { sleep 0.6; grim "$@"; }

# The pointer and keys, in layout coordinates (the layout starts at 0,0).
(cd /tmp/src && GOTOOLCHAIN=local go build -o /tmp/input ./lab/screenshot/input) || { echo "FAIL  the lab input helper does not build"; exit 1; }
layout_w=0 layout_h=0
P() { printf '%s\n' "$@" | /tmp/input "$layout_w" "$layout_h" 2>/dev/null; sleep 0.3; }

echo "== Two displays: 2560x1600 at 150% and 2560x1080 at 100%"
swaymsg create_output >/dev/null
sleep 1
swaymsg output HEADLESS-1 resolution 2560x1600 scale 1.5 position 0 0 >/dev/null
sleep 1
w1=$(swaymsg -t get_outputs -r | jq '.[] | select(.name == "HEADLESS-1") | .rect.width')
swaymsg output HEADLESS-2 resolution 2560x1080 scale 1 position "$w1" 0 >/dev/null
sleep 1
swaymsg -t get_outputs -r | jq -c '.[] | {name, rect, scale}'
layout_w=$(swaymsg -t get_outputs -r | jq '[.[] | .rect.x + .rect.width] | max')
layout_h=$(swaymsg -t get_outputs -r | jq '[.[] | .rect.y + .rect.height] | max')
check '[ "$(swaymsg -t get_outputs -r | jq ".[1].rect.x")" = "$w1" ]' "HEADLESS-2 right of HEADLESS-1 (x $w1), layout ${layout_w}x${layout_h}"
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
sleep 1

# A terminal with secrets in it, across the two displays: the blur will
# hide it. Its deviation of luminance (text on a dark background) is
# measured first, at the panel's density.
foot -e sh -c 'printf "\n  secret-password-1234 secret-token-abcdef\n  secret-password-1234 secret-token-abcdef\n  secret-password-1234 secret-token-abcdef\n"; sleep 900' >/dev/null 2>&1 &
sleep 2
swaymsg '[app_id="foot"] resize set 420 170' >/dev/null
swaymsg '[app_id="foot"] move absolute position 1480 330' >/dev/null
sleep 1
read -r fx fy fw fh < <(swaymsg -t get_tree | jq -r '.. | select(.app_id? == "foot") | .rect | "\(.x) \(.y) \(.width) \(.height)"')
echo "      terminal at $fx,$fy ${fw}x${fh}"
inner="$((fx + 4)),$((fy + 30)) $((fw - 8))x$((fh - 34))"
grim -g "$inner" /tmp/ref-text.png
ref=$(png std /tmp/ref-text.png 0 0 100000 100000)
echo "      the terminal's text, before: luminance deviation $ref"
# The selection: the terminal with room around it for the drawings.
sx0=$((fx - 150)) sy0=$((fy - 60)) sx1=$((fx + fw + 100)) sy1=$((fy + fh + 160))
want=$(python3 -c "print(f'{round($sx1*1.5)-round($sx0*1.5)}x{round($sy1*1.5)-round($sy0*1.5)}')")

echo "== Print: the screen freezes"
P "key print"
check '[ "$(st .phase)" = select ]' "Print opens the tool (phase select)"
check '[ "$(ls "$frames"/*/ 2>/dev/null | grep -c ppm)" = 2 ]' "one frozen frame per display in the daemon's directory"
nat1=$(head -c 40 "$frames"/*/0.ppm | sed -n 2p)
nat2=$(head -c 40 "$frames"/*/1.ppm | sed -n 2p)
echo "      frames: HEADLESS-1 $nat1, HEADLESS-2 $nat2 (native pixels)"
check '[ "$(stat -c %a "$frames"/*/ | head -1)" = 700 ]' "the frame directory is private (0700)"
grab /out/shot-01-select.png

echo "== A selection across both displays"
P "drag $sx0 $sy0 $sx1 $sy1"
check '[ "$(st .phase)" = edit ]' "the selection is made"
check '[ "$(st ".plan.width")x$(st ".plan.height")" = "$want" ]' "$((sx1 - sx0))x$((sy1 - sy0)) logical pixels from 150% into 100%: $want, the panel's density ($(st ".plan.width")x$(st ".plan.height"))"
x0=$(st .plan.x0) y0=$(st .plan.y0)

echo "== Arrow, text, numbered steps, blur"
k a
P "drag $((sx0 + 30)) $((sy1 - 20)) $((fx + 60)) $((fy + fh + 15))"
k t
P "click $((fx + 120)) $((fy + fh + 50))"
sleep 0.4
wtype "Login fails here"
sleep 0.3
k Return
k n
P "click $((fx + fw + 45)) $((fy + 25))" "click $((fx + fw + 45)) $((fy + 85))"
k b
P "drag $fx $fy $((fx + fw)) $((fy + fh))"
check '[ "$(st ".kinds | join(\",\")")" = "arrow,text,marker,marker,blur" ]' "drawings: $(st '.kinds | join(",")')"
grab /out/shot-02-annotated.png
grab -o HEADLESS-1 /out/shot-03-annotated-panel.png
k F1
grab -o HEADLESS-1 /out/shot-04-keys.png
k F1

echo "== Shift+Return: copy and save"
before=$(ls "$shots" 2>/dev/null | wc -l)
k shift+Return
check '[ "$(ls "$shots" 2>/dev/null | wc -l)" = $((before + 1)) ]' "a file in ~/Pictures/Screenshots"
f=$(ls -t "$shots"/*.png 2>/dev/null | head -1)
echo "      $(basename "$f")"
check '[[ $(basename "$f") =~ ^Screenshot\ from\ [0-9]{4}-[0-9]{2}-[0-9]{2}\ [0-9]{2}-[0-9]{2}-[0-9]{2}\.png$ ]]' "named like GNOME and niri"
check '[ "$(png size "$f" | tr " " x)" = "$want" ]' "the saved image is $want pixels ($(png size "$f"))"
check 'wl-paste --list-types | grep -qx image/png' "the clipboard offers image/png"
wl-paste --type image/png >/tmp/clip.png 2>/dev/null
check '[ "$(sha256sum </tmp/clip.png)" = "$(sha256sum <"$f")" ]' "the clipboard holds the same PNG as the file"
check '[ "$(png count "$f" 229 56 59 40)" -gt 400 ]' "the red drawings are in the image ($(png count "$f" 229 56 59 40) red pixels)"
# The blurred terminal: the same area, at 1.5 in the image.
read -r bx by bw bh < <(python3 -c "print(round(($fx + 4 - $x0) * 1.5), round(($fy + 30 - $y0) * 1.5), round(($fw - 8) * 1.5), round(($fh - 34) * 1.5))")
blurred=$(png std "$f" "$bx" "$by" "$bw" "$bh")
echo "      the terminal's text, blurred: luminance deviation $blurred"
check "python3 -c 'import sys; sys.exit(0 if $blurred < 0.35 * $ref and $ref > 4 else 1)'" "the blur hides the text (deviation $ref before, $blurred after)"
check 'tail -1 "$audit" | jq -e ".text == \"screenshot copied and saved\" and \"\(.data.width)x\(.data.height)\" == \"$want\" and .data.hidden == 1" >/dev/null' "the activity log: copied and saved, $want, one hidden area"
layer=$(tail -1 "$audit" | jq -r .data.layer)
check 'python3 -c "import sys; a=\"$layer\".split(\"x\"); b=\"$want\".split(\"x\"); sys.exit(0 if all(0 <= int(p) - int(q) <= 1 for p, q in zip(a, b)) else 1)"' "the drawings layer is on the image's own pixel grid ($layer for $want)"
check '[ -z "$(ls -A "$frames" 2>/dev/null)" ]' "the frozen frames are gone"
check '[ "$(st .phase)" = idle ]' "the tool closed"
cp "$f" /out/shot-05-result.png

echo "== Numbered steps that point: press, drag, release"
# A table on the 150% panel; step 1 points at one of its rows, as a
# person marks a line in a screenshot. Then, across both displays, a
# plain click (step 2) and a step drawn with Ctrl (the tip where the
# button went down, the circle where it came up) from the panel at 150%
# to the monitor at 100%. Checked in the saved image (and on the screens
# for the last one) by the colour of points around each step: inside
# the circle behind its number, past its back, the middle of the tail,
# beside it, short of the tip and just past it.
red="229 56 59 40"
rad=14     # the step's radius at the default thickness (shot.js SIZES.marker[1])
cat >/tmp/table.txt <<'TABLE'

  File                            Change
  ------------------------------  ------------------------------
  deploy/staging/web.yaml         image tag follows main
  deploy/production/web.yaml      image tag follows the releases
  apps/staging/web/**             images with the new tags
  apps/production/web/**          images with the new tags
  docs/deploy.md                  how each environment updates
TABLE
foot --app-id=table -e sh -c 'cat /tmp/table.txt; sleep 900' >/dev/null 2>&1 &
table=$!
sleep 2
swaymsg '[app_id="table"] resize set 640 240' >/dev/null
swaymsg '[app_id="table"] move absolute position 160 620' >/dev/null
sleep 1
read -r tx ty tw th < <(swaymsg -t get_tree | jq -r '.. | select(.app_id? == "table") | .rect | "\(.x) \(.y) \(.width) \(.height)"')
echo "      table at $tx,$ty ${tw}x${th}"
# probe SCALE X0 Y0 CX CY TX TY [W2X]: the image points around a step
# from its centre to its tip, in the order above; with W2X, points right
# of it are on the 100% display that starts there (on-screen check).
probe() {
  python3 -c '
import math, sys
k, x0, y0, cx, cy, tx, ty, r = map(float, sys.argv[1:9])
ux, uy = tx - cx, ty - cy
d = math.hypot(ux, uy); ux, uy = ux / d, uy / d
def img(x, y): return f"{(x - x0) * k:.1f},{(y - y0) * k:.1f}"
def at(s, n=0): return img(cx + ux * s - uy * n, cy + uy * s + ux * n)
tip = lambda s: f"{(tx - x0) * k + ux * s:.1f},{(ty - y0) * k + uy * s:.1f}"
# Short of the tip: where the tail is still a few pixels wide (a long
# tail is a hair near its point).
print(at(-0.6 * r), at(-1.5 * r), at((r + d) / 2), at((r + d) / 2, 1.2 * r), tip(-max(8, 0.15 * d * k)), tip(5))
' "$@" "$rad"
}
# box SCALE X0 Y0 CX CY: the inside of a step's circle, for its number.
box() { python3 -c 'import sys; k, x0, y0, cx, cy, r = map(float, sys.argv[1:]); h = 0.55 * r * k; print(round((cx - x0) * k - h), round((cy - y0) * k - h), round(2 * h), round(2 * h))' "$@" "$rad"; }
step() { st ".steps[$1] | [.n, .x1, .y1, .x2, .y2] | map(if . == null then null else round end) | @csv"; }

P "key print"
P "drag $((tx - 70)) $((ty - 60)) $((tx + tw + 60)) $((ty + th + 50))"
check '[ "$(st .phase)" = edit ]' "a selection around the table, on the panel at 150%"
x0=$(st .plan.x0) y0=$(st .plan.y0) ks=$(st .plan.scale)
k n
# Step 1: the circle left of the table, the tail down and right to the
# row apps/production/web/**.
row=121    # the row apps/production/web/**, from the window's top
c1x=$((tx - 30)) c1y=$((ty + row - 40)) t1x=$((tx + 12)) t1y=$((ty + row))
P "drag $c1x $c1y $t1x $t1y"
check '[ "$(step 0)" = "1,$c1x,$c1y,$t1x,$t1y" ]' "press at $c1x,$c1y, release at $t1x,$t1y: step 1, its circle where the button went down, its tip where it came up ($(step 0))"
grab -o HEADLESS-1 /out/shot-11-step-points-panel.png
before=$(ls "$shots" 2>/dev/null | wc -l)
k ctrl+s
check '[ "$(ls "$shots" 2>/dev/null | wc -l)" = $((before + 1)) ]' "Ctrl+S saves it"
f=$(ls -t "$shots"/*.png 2>/dev/null | head -1)
cp "$f" /out/shot-12-step-points.png
m=$(png match "$f" $red $(probe "$ks" "$x0" "$y0" $c1x $c1y $t1x $t1y))
check '[ "$m" = "1 0 1 0 1 0" ]' "in the image: the circle at the press, the tail, the tip at the release in the step's colour, nothing past it ($m)"
read -r bx by bw bh < <(box "$ks" "$x0" "$y0" $c1x $c1y)
white=$(png count "$f" 255 255 255 60 "$bx" "$by" "$bw" "$bh")
check '[ "$white" -gt 20 ]' "its number is drawn, white on the circle ($white white pixels)"

P "key print"
P "drag 1500 640 1960 1000"
check '[ "$(st .phase)" = edit ] && [ "$(st .plan.ref)" = HEADLESS-1 ]' "a selection across both displays, at the panel's density"
x0=$(st .plan.x0) y0=$(st .plan.y0) ks=$(st .plan.scale)
k n
P "click 1560 700"
check '[ "$(step 0)" = "1,1560,700,," ]' "a click is still a plain step ($(step 0))"
# Ctrl: press on the panel at the tip, release on the monitor at the circle.
P "keydown ctrl" "drag 1640 900 1830 820" "keyup ctrl"
check '[ "$(step 1)" = "2,1830,820,1640,900" ]' "with Ctrl, the tip at the press (150%) and the circle at the release (100%): $(step 1)"
P "drag 1600 760 1608 763"
check '[ "$(step 2)" = "3,1600,760,," ]' "a drag shorter than the tail's minimum is a plain step ($(step 2))"
grim -o HEADLESS-1 /tmp/h1.png; grim -o HEADLESS-2 /tmp/h2.png
cp /tmp/h1.png /out/shot-13-step-across-panel.png; cp /tmp/h2.png /out/shot-14-step-across-monitor.png
read -r p1 p2 p3 p4 p5 p6 < <(probe 1.5 0 0 1830 820 1640 900)
read -r q1 q2 q3 q4 q5 q6 < <(probe 1 "$w1" 0 1830 820 1640 900)
m=$(echo "$(png match /tmp/h2.png $red "$q1" "$q2") $(png match /tmp/h1.png $red "$p5" "$p6")")
check '[ "$m" = "1 0 1 0" ]' "on the screens: the circle on the 100% monitor, the tip on the 150% panel ($m)"
before=$(ls "$shots" 2>/dev/null | wc -l)
k ctrl+s
check '[ "$(ls "$shots" 2>/dev/null | wc -l)" = $((before + 1)) ]' "Ctrl+S saves it"
f=$(ls -t "$shots"/*.png 2>/dev/null | head -1)
cp "$f" /out/shot-15-steps-across.png
m=$(png match "$f" $red $(probe "$ks" "$x0" "$y0" 1830 820 1640 900))
check '[ "$m" = "1 0 1 0 1 0" ]' "in the image: the step drawn with Ctrl, across the two scales ($m)"
around() {
  python3 -c '
import math, sys
k, x0, y0, cx, cy, s, r = map(float, sys.argv[1:])
print(" ".join(f"{(cx + math.cos(a) * s * r - x0) * k:.1f},{(cy + math.sin(a) * s * r - y0) * k:.1f}" for a in [i * math.pi / 4 for i in range(8)]))
' "$@" "$rad"
}
m=$(png match "$f" $red $(around "$ks" "$x0" "$y0" 1560 700 0.7))
check '[ "$m" = "1 1 1 1 1 1 1 1" ]' "the plain step: its circle all around ($m)"
m=$(png match "$f" $red $(around "$ks" "$x0" "$y0" 1560 700 1.4))
check '[ "$m" = "0 0 0 0 0 0 0 0" ]' "and no tail anywhere around it ($m)"
read -r bx by bw bh < <(box "$ks" "$x0" "$y0" 1560 700)
white=$(png count "$f" 255 255 255 60 "$bx" "$by" "$bw" "$bh")
check '[ "$white" -gt 20 ]' "its number is drawn ($white white pixels)"
kill "$table" 2>/dev/null
sleep 0.5

echo "== Shift+Print: the whole display, native pixels"
swaymsg focus output HEADLESS-1 >/dev/null
P "key shift+print"
check '[ "$(st .phase)" = edit ]' "Shift+Print opens on the whole display"
grab -o HEADLESS-1 /out/shot-06-display.png
k Return
sleep 1.5
wl-paste --type image/png >/tmp/display.png 2>/dev/null
check '[ "$(png size /tmp/display.png)" = "${nat1}" ]' "the clipboard holds HEADLESS-1 at its native size ($(png size /tmp/display.png), frame $nat1)"

echo "== Alt+Print: the focused window"
swaymsg '[app_id="foot"] focus' >/dev/null
sleep 0.5
# The window's whole frame, as the daemon sees it (title bar included).
win=$(basalt-shell ctl desktop 2>/dev/null | jq -c '.windows[] | select(.focused) | .rect | {x, y, width, height}')
P "key alt+print"
check '[ -n "$win" ] && [ "$(st ".sel | {x, y, width, height}" | jq -c .)" = "$win" ]' "Alt+Print (Alt+Sys_Req from the keyboard) selects the focused window $win"
grab /out/shot-07-window.png
k Escape
check '[ "$(st .phase)" = idle ] && [ -z "$(ls -A "$frames" 2>/dev/null)" ]' "Escape cancels and removes the frames"

echo "== Under the frozen frame: the grid, the dock and the launcher keys wait"
# sway runs key bindings under the tool's overlay: a grid key would move
# the window under the frozen picture and draw its hint over the tool,
# the dock's key would start an app, the launcher would open over it.
swaymsg '[app_id="foot"] focus' >/dev/null
sleep 0.5
# The terminal by id: while the tool holds the keyboard no window has
# the focus.
wid=$(basalt-shell ctl desktop 2>/dev/null | jq -r '.windows[] | select(.focused) | .id')
wrect() { basalt-shell ctl desktop 2>/dev/null | jq -c --arg id "$wid" '.windows[] | select(.id == $id) | .rect'; }
before=$(wrect)
nwin=$(basalt-shell ctl desktop 2>/dev/null | jq '.windows | length')
P "key print"
check '[ "$(st .phase)" = select ]' "Print opens the tool"
P "key super+kp_home"
sleep 1
check '[ "$(basalt-shell ctl grid.state 2>/dev/null | jq -r .active)" != true ]' "Super+KP_Home: no grid hint over the tool"
check '[ "$(swaymsg -t get_binding_state -r | jq -r .name)" = default ]' "sway is back in the default mode"
check '[ -n "$before" ] && [ "$(wrect)" = "$before" ]' "the window under the frozen picture did not move ($before, now $(wrect))"
P "key super+space"
P "key super+alt+1"
sleep 1.5
check '[[ "$(ui shell surfaces)" != *launcher* ]]' "Super+Space: no launcher over the tool"
check '[ "$(basalt-shell ctl desktop 2>/dev/null | jq ".windows | length")" = "$nwin" ]' "Super+Alt+1: no dock app started"
check '[ "$(st .phase)" = select ]' "the tool is still open"
grab -o HEADLESS-1 /out/shot-10-keys-under-tool.png
k Escape
check '[ "$(st .phase)" = idle ]' "Escape closes it"
P "key super+kp_home"
check '[ "$(wrect)" != "$before" ]' "with the tool closed, Super+KP_Home places the window again ($(wrect))"
sleep 1.6
swaymsg -q '[app_id="foot"] focus'
ui shell window normal >/dev/null
sleep 0.5

echo "== Agents"
out=$(basalt-shell ctl shot.begin '{"mode":"region"}' 2>&1)
check '[[ $out == *"only the shell UI"* ]]' "basalt-shell ctl shot.begin (an agent's connection) is refused"
check '[ -z "$(ls -A "$frames" 2>/dev/null)" ]' "nothing was captured for it"
check '! basalt-shell ctl actions 2>/dev/null | grep -q "\"shot"' "no screenshot action among the agents' actions"

echo "== Settings, Keyboard, Shortcuts: record Ctrl+Print"
ui shell settingsPage keyboard >/dev/null
sleep 1.5
for _ in $(seq 1 60); do
  [ "$(sf)" = shortcut-keys-screenshot.region ] && break
  k Tab
done
check '[ "$(sf)" = shortcut-keys-screenshot.region ]' "Tab reaches the area shortcut's keys"
k Return
grab -o HEADLESS-1 /out/shot-08-shortcut-recording.png
k ctrl+Print
check 'grep -sqx "screenshot.region = Ctrl+Print" ~/.config/basalt/shortcuts.conf' "Ctrl+Print saved"
check 'grep -sq "^bindsym --no-warn Ctrl+Print exec basalt-shell-ui ipc call screenshot take region" ~/.config/basalt-shell/shortcuts/sway.conf' "sway's include rewritten"
grab -o HEADLESS-1 /out/shot-09-shortcuts.png
ui shell close >/dev/null
k ctrl+w
sleep 0.5
k ctrl+Print
check '[ "$(st .phase)" = select ]' "Ctrl+Print opens the tool at once"
k Escape
P "key print"
sleep 1
check '[ "$(st .phase)" = idle ]' "Print alone no longer does"
ui shell settingsPage keyboard >/dev/null
sleep 1.5
for _ in $(seq 1 60); do
  [ "$(sf)" = shortcut-default-screenshot.region ] && break
  k Tab
done
k Return
check 'grep -sqx "screenshot.region = Print" ~/.config/basalt/shortcuts.conf' "Default puts Print back"
k ctrl+w
sleep 0.5

echo "== The screen locked (swaylock): nothing opens"
swaylock -c 000000 >/dev/null 2>&1 &
lock=$!
sleep 2
P "key print"
ui screenshot take region >/dev/null
sleep 1.5
check '[ "$(st .phase)" = idle ] && [ -z "$(ls -A "$frames" 2>/dev/null)" ]' "Print and the shell's IPC both leave the locked screen alone"
check 'tail -3 "$audit" | grep -q "screenshot refused: The screen is locked."' "the activity log: refused, the screen is locked"
kill "$lock" 2>/dev/null

echo
echo "passed $pass, failed $fail"
[ "$fail" -eq 0 ]
