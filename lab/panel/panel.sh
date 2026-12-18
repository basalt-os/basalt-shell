#!/bin/bash
# Inside the container of lab/panel/run.sh (systemd as init, the user
# basalt's manager running). As root: builds the shell from /src (and the
# older one from /src-old when mounted), installs it into / the way a
# package does (a new file over the old one), and drives a desktop
# session of basalt (sway with its headless backend, started like a login
# session, not basalt-session headless). No MALLOC_PERTURB_: filling freed
# memory hid the notification crash (the freed object then looked like one
# already being deleted, which Qt skips). Qt Quick renders with OpenGL
# (Mesa's llvmpipe), as on the owner's laptop: with Qt's software renderer
# the crash did not show in the lab. through sway's IPC, the shell's
# IPC and systemctl --user. Screenshots go to /out/panel-*.png.
# Exit status 1 when a check fails.
set -uo pipefail
export LANG=C.UTF-8 GOTOOLCHAIN=local GOCACHE=/tmp/gocache GOFLAGS=-mod=mod
uid=1000
rt=/run/user/$uid
pass=0
fail=0

say() { printf '%s\n' "$*"; }
ok() { pass=$((pass + 1)); say "ok    $*"; }
bad() { fail=$((fail + 1)); say "FAIL  $*"; }
check() {
  local i
  for i in $(seq 1 "${3:-40}"); do
    if eval "$1"; then ok "$2"; return 0; fi
    sleep 0.25
  done
  bad "$2"
  return 1
}

# As basalt, with its manager and bus.
U() { runuser -u basalt -- env XDG_RUNTIME_DIR=$rt DBUS_SESSION_BUS_ADDRESS=unix:path=$rt/bus HOME=/home/basalt LANG=en_US.UTF-8 "$@"; }
swaysock() { find "$rt" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | sort | head -1; }
# Inside the desktop session (its display and sway socket).
S() { U env WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" "$@"; }
ui() { S basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
sw() { S swaymsg "$@"; }
ctl() { S basalt-shell ctl "$@" 2>/dev/null; }
uctl() { U systemctl --user "$@"; }
mainpid() { uctl show -p MainPID --value "$1" 2>/dev/null; }
active() { [ "$(uctl is-active "$1" 2>/dev/null)" = active ]; }
foots() { sw -t get_tree -r | jq '[.. | objects | select(.app_id? == "foot")] | length'; }
ws_rect() { sw -t get_workspaces -r | jq -r --arg o "$1" '.[] | select(.output == $o and .visible) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
out_rect() { sw -t get_outputs -r | jq -r --arg o "$1" '.[] | select(.name == $o) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
shot() { sleep 1; S grim -o "${2:-HEADLESS-1}" "/tmp/panel-$1.png" && cp "/tmp/panel-$1.png" /out/; }
# Every output (the Settings window stays on the output it opened on).
shot_all() { sleep 1; S grim -s 1 "/tmp/panel-$1.png" && cp "/tmp/panel-$1.png" /out/; }
# (environ is read as basalt: root in the container may not read it)
qs_pids() { for p in $(pgrep -u $uid -x quickshell; pgrep -u $uid -x qs); do U cat "/proc/$p/environ" 2>/dev/null | tr '\0' '\n' | grep -qx "WAYLAND_DISPLAY=${1:-wayland-1}" && echo "$p"; done; }
cgroup_of() { sed -n 's/^0:://p' "/proc/$1/cgroup" 2>/dev/null; }

# An app's notification with a button, which the app then closes (as a
# mail client or a download does): Quickshell deletes the notification
# and its action objects, the notification center keeps the entry.
notify_closed() {
  local id
  id=$(S gdbus call --session --dest org.freedesktop.Notifications --object-path /org/freedesktop/Notifications \
    --method org.freedesktop.Notifications.Notify lab 0 "" "Build finished" "A notification with a button, closed by its app" \
    '["open","Open"]' '{}' 0 2>/dev/null | grep -o '[0-9]\+' | tail -1)
  sleep 1
  S gdbus call --session --dest org.freedesktop.Notifications --object-path /org/freedesktop/Notifications \
    --method org.freedesktop.Notifications.CloseNotification "${id:-0}" >/dev/null 2>&1
  sleep 1
  [ -n "$id" ]
}
# click_clock BUTTON [OUTPUT]: the panel's clock (the middle of the panel
# at the top of the output), with a virtual pointer (vclick: the headless
# backend has no pointer device for sway's seat cursor).
layout() { sw -t get_outputs -r | jq -r '[.[] | select(.active)] | "\(map(.rect.x + .rect.width) | max) \(map(.rect.y + .rect.height) | max)"'; }
click_clock() {
  local x w
  read -r x _ w _ <<<"$(out_rect "${2:-HEADLESS-1}")"
  # shellcheck disable=SC2046 # "W H"
  S /tmp/vclick $(layout) $((x + w / 2)) 18 "$1"
  sleep 2
}
# click_bell BUTTON [OUTPUT]: the panel's bell, third from the right end
# (power, quick settings, notifications). The clock now opens the
# calendar and the bell the notification center; the older shell's clock
# opened the center (crash_old below).
click_bell() {
  local x w
  read -r x _ w _ <<<"$(out_rect "${2:-HEADLESS-1}")"
  # shellcheck disable=SC2046 # "W H"
  S /tmp/vclick $(layout) $((x + w - 97)) 18 "$1"
  sleep 2
}

# The same steps as the crash, with this change: the UI keeps running.
crash_fixed() {
  local uip
  echo "== The reported crash, fixed: notifications their app closed, then the bell"
  check 'active basalt-shell-ui.service' "the UI runs as a unit" 80
  uip=$(mainpid basalt-shell-ui.service)
  for r in 1 2 3 4 5; do
    notify_closed || say "      (no notification id)"
    click_clock right
    [ "$(mainpid basalt-shell-ui.service)" = "$uip" ] || break
    click_bell left
    [[ $(ui surfaces) == *notifications* ]] || say "      round $r: the notification center did not open ($(ui surfaces))"
    [ $r = 1 ] && shot 02b-notification-center-closed-entry
    ui close >/dev/null; sleep 1
  done
  check '[ "$(mainpid basalt-shell-ui.service)" = "$uip" ] && ui surfaces >/dev/null' "five rounds of a closed notification, a right click on the clock and a click on the bell: the UI runs (pid $uip)"
  check '[ "$(uctl show -p NRestarts --value basalt-shell-ui.service)" = 0 ]' "and it never restarted"
}

# click_at OUTPUT DX Y [BUTTON]: a click at DX from the output's left edge
# (negative: from its right edge), Y from its top.
click_at() {
  local x w dx=$2
  read -r x _ w _ <<<"$(out_rect "$1")"
  [ "$dx" -lt 0 ] && dx=$((w + dx))
  # shellcheck disable=SC2046 # "W H"
  S /tmp/vclick $(layout) $((x + dx)) "$3" "${4:-left}"
  sleep 1.5
}
# settings_scroll N: the wheel over the Settings window's page.
settings_scroll() {
  local r
  r=$(sw -t get_tree -r | jq -r '[.. | objects | select(.name? == "Settings" and .pid? != null)][0].rect | "\(.x + .width * 2 / 3 | floor) \(.y + .height / 2 | floor)"')
  # shellcheck disable=SC2046,SC2086 # "W H" and "X Y"
  [ -n "$r" ] && [ "$r" != "null null" ] && S /tmp/vclick $(layout) $r "scroll:$1"
  sleep 1
}
# on OUTPUT SURFACE: the surface's card is on OUTPUT, inside its rectangle.
on() {
  local got name x y w h ox oy ow oh
  got=$(ui surfaceAt "$2")
  read -r name x y w h <<<"$got"
  read -r ox oy ow oh <<<"$(out_rect "$1")"
  [ "$name" = "$1" ] && [ "$x" -ge "$ox" ] && [ $((x + w)) -le $((ox + ow)) ] && [ "$y" -ge "$oy" ] && [ $((y + h)) -le $((oy + oh)) ]
}

# build SRC VERSION STAGE: make build and install into STAGE.
build() {
  local src=$1 ver=$2 stage=$3 w=/tmp/build-${3##*/}
  rm -rf "$w" "$stage"
  cp -r "$src" "$w"
  echo "$ver" >"$w/VERSION"
  make -s -C "$w" build >/dev/null && make -s -C "$w" install DESTDIR="$stage" PREFIX=/usr SYSCONFDIR=/etc >/dev/null
}
# install STAGE: every file put in place as rpm does (a new file renamed
# over the old one: a running program keeps its old, now deleted, file).
install_stage() {
  local stage=$1 f
  (cd "$stage" && find . -type f -printf '%P\n') | while read -r f; do
    install -D -m "$(stat -c %a "$stage/$f")" "$stage/$f" "/$f.basalt-new" && mv -f "/$f.basalt-new" "/$f"
  done
  ldconfig 2>/dev/null || true
}

start_session() {
  U systemd-run --user --quiet --unit=basalt-panel-session --collect \
    -E WLR_BACKENDS=headless -E WLR_RENDERER=pixman -E WLR_LIBINPUT_NO_DEVICES=1 -E WLR_HEADLESS_OUTPUTS=1 \
    -E LIBGL_ALWAYS_SOFTWARE=1 -E BASALT_SHELL_WEAK=1 -E LANG=en_US.UTF-8 \
    /usr/bin/basalt-session sway
  check '[ -S $rt/wayland-1 ] && ui surfaces >/dev/null' "the desktop session is up (sway, headless backend)" 160
  sw -q output HEADLESS-1 resolution 1600x1000 position 0 0 scale 1
}

echo "== Build"
[ -d /src-old ] && { build /src-old 0.10.6 /tmp/stage-old || { bad "build of the older shell"; exit 1; }; }
build /src 0.10.6 /tmp/stage-a || { bad "build 0.10.6"; exit 1; }
build /src 0.10.7 /tmp/stage-b || { bad "build 0.10.7"; exit 1; }
(cd /tmp/build-stage-a && go build -o /tmp/vclick ./lab/panel/vclick) || { bad "vclick"; exit 1; }
chmod 755 /tmp/vclick
ok "built 0.10.6 and 0.10.7 of this checkout"

if [ -d /src-old ]; then
  echo "== A session started before this change: the older shell as plain processes"
  install_stage /tmp/stage-old
  start_session
  old_ui=$(qs_pids); old_d=$(pgrep -u $uid -x basalt-shelld | head -1)
  check '[ -n "$old_ui" ] && ! active basalt-shell-ui.service' "the older UI runs as a plain process (pid $old_ui)"
  # No window open yet: the same conditions for the older UI and the new
  # one (the use after free crashes or not depending on what reuses the
  # freed memory; with windows open it often did not).
  echo "== The reported crash, with the older shell: a notification its app closed, then the clock"
  # A use after free crashes when the freed memory was not reused yet:
  # up to five rounds (the older UI crashed in the first one or two in the
  # lab; the new one must survive all five, in crash_fixed).
  rounds=0
  for r in 1 2 3 4 5; do
    rounds=$r
    notify_closed || say "      (no notification id)"
    click_clock right
    kill -0 "$old_ui" 2>/dev/null || { say "info  round $r: a right click on the clock and the older UI crashed"; break; }
    click_clock left
    kill -0 "$old_ui" 2>/dev/null || break
    ui close >/dev/null; sleep 1
  done
  check '[ -n "$old_ui" ] && ! kill -0 $old_ui 2>/dev/null' "reproduced: a closed notification, then the notification center (clock), crashes the older UI (round $rounds)" 20
  check '! active basalt-shell-ui.service && [ -z "$(qs_pids)" ]' "and nothing brings it back (plain process)"
  echo "== Started again by hand, twice (the owner's case): the older launcher has no check"
  before=$(qs_pids | wc -l)
  S setsid -f /usr/bin/basalt-shell-ui </dev/null >/dev/null 2>&1; S setsid -f /usr/bin/basalt-shell-ui </dev/null >/dev/null 2>&1
  check '[ "$(qs_pids | wc -l)" = $((before + 2)) ]' "two more older UIs on one display ($before before)" 60
  old_ui=$(qs_pids | tr '\n' ' ')
  echo "== dnf installs this change under it"
  install_stage /tmp/stage-a
  sleep 6
  # The older UI watched its files: it loaded the new QML by itself (the
  # reported bug); the new QML answers ipc version.
  v=$(ui version)
  case $v in
    ui=*) say "info  an older UI reloaded the new QML by itself (the reported bug): $v" ;;
    *) say "info  the older UIs did not load the new QML here (ipc version: ${v:-no answer}); $(qs_pids | wc -l) of them still run" ;;
  esac
  shot 01-old-ui-after-upgrade
  out=$(S basalt-shell-ui restart 2>&1)
  say "      basalt-shell-ui restart: $out"
  check 'active basalt-shelld.service && active basalt-shell-ui.service' "restart moved the shell into the user units" 80
  check 'for p in $old_ui $old_d; do kill -0 $p 2>/dev/null && exit 1; done; true' "the older UIs ($old_ui) and daemon ($old_d) stopped"
  check '[ "$(ui version)" = "ui=0.10.6 daemon=0.10.6" ]' "the new UI and daemon run: $(ui version)" 80
  shot 02-after-first-restart
  crash_fixed
  sw -q exec foot; sw -q exec foot
  check '[ "$(foots)" = 2 ]' "two foot windows"
else
  echo "== A new session"
  install_stage /tmp/stage-a
  start_session
  crash_fixed
  sw -q exec foot; sw -q exec foot
  check '[ "$(foots)" = 2 ]' "two foot windows"
fi

[ "${PANEL_SETUP_ONLY:-0}" = 1 ] && { echo "setup only"; exit 0; }
echo "== The shell runs as user units"
check 'active basalt-shelld.service && active basalt-shell-ui.service' "basalt-shelld.service and basalt-shell-ui.service active" 80
uip=$(mainpid basalt-shell-ui.service); dp=$(mainpid basalt-shelld.service)
check '[[ $(cgroup_of $uip) == *basalt-shell-ui.service ]] && [ "$(qs_pids)" = "$uip" ]' "the one UI on wayland-1 is the unit's (pid $uip)"
check '[ -f $rt/basalt-session/shell.env ] && grep -q "^SWAYSOCK=" $rt/basalt-session/shell.env && grep -q "^WAYLAND_DISPLAY=\"wayland-1\"" $rt/basalt-session/shell.env' "the units have the session's environment (WAYLAND_DISPLAY, SWAYSOCK)"
check '[ "$(ui version)" = "ui=0.10.6 daemon=0.10.6" ]' "versions: $(ui version)"
check '[ "$(ui updateNotice)" = hidden ]' "no update notice"

echo "== An upgrade under the running session"
install_stage /tmp/stage-b
sleep 3
check '[ "$(ui version)" = "ui=0.10.6 daemon=0.10.6" ] && [ "$(mainpid basalt-shell-ui.service)" = "$uip" ]' "no reload: the running UI keeps its QML and process ($(ui version))"
check '[ "$(ctl update.state | jq -r ".pending, .reason, .installed" | tr "\n" " ")" = "true installed 0.10.7 " ]' "the daemon sees 0.10.7 installed: $(ctl update.state | jq -c .)" 80
check '[ "$(ui updateNotice)" = shown ]' "the update notice is shown"
shot 03-update-notice
echo "== Restart from the notice's button (Ui.restartShell)"
ui restartShell >/dev/null
check '[ "$(ui version)" = "ui=0.10.7 daemon=0.10.7" ]' "the new pair runs: $(ui version)" 120
check '[ "$(mainpid basalt-shell-ui.service)" != "$uip" ] && [ "$(mainpid basalt-shelld.service)" != "$dp" ]' "new UI and daemon processes"
check '[ "$(ui updateNotice)" = hidden ]' "the notice is gone"
check '[ "$(foots)" = 2 ]' "the two foot windows are still open"
check '[ "$(qs_pids | wc -l)" = 1 ]' "one UI on the display"
shot 04-after-restart

echo "== After the restart: the screenshot shortcuts include, Print and the grid's key mode"
# The seat has no keyboard (WLR_LIBINPUT_NO_DEVICES): a virtual one stays
# for this part, so the screenshot overlay holds a keyboard when the keys
# come (each wtype alone adds one only for its own key).
S wtype -s 600000 -k XF86WakeUp >/dev/null 2>&1 &
kbdkeeper=$!
sleep 1
shotphase() { S basalt-shell-ui ipc call screenshot state 2>/dev/null | jq -r .phase; }
bindmode() { sw -t get_binding_state -r | jq -r .name; }
check '[ -s /home/basalt/.config/basalt-shell/shortcuts/sway.conf ] && grep -q "^bindsym --no-warn Print " /home/basalt/.config/basalt-shell/shortcuts/sway.conf' "the shortcuts include is in place"
S wtype -k Print
check '[ "$(shotphase)" = select ]' "Print opens the screenshot tool"
sleep 1.5
S wtype -k Escape
check '[ "$(shotphase)" = idle ]' "Escape closes it"
sw -q '[app_id="foot"] focus'
S wtype -M logo -k KP_Home -m logo
check '[ "$(bindmode)" = basalt-grid ]' "Super+KP_Home: sway in the grid mode" 8
check '[ "$(bindmode)" = default ]' "the restarted daemon ends it after the sequence" 20
echo "== The daemon stops in the middle of a grid sequence (a crash its unit brings back)"
dp=$(mainpid basalt-shelld.service)
S wtype -M logo -k KP_Home -m logo
if [ "$(bindmode)" = basalt-grid ]; then
  kill -KILL "$dp"
  check 'active basalt-shelld.service && [ "$(mainpid basalt-shelld.service)" != "$dp" ]' "the daemon came back (pid $dp, then $(mainpid basalt-shelld.service))" 80
  check '[ "$(bindmode)" = default ]' "the new daemon left the grid mode the old one left behind" 40
else
  bad "Super+KP_Home did not enter the grid mode before the kill"
fi
# The UI connects to the new daemon again within its 1.5 s retry.
sleep 4
S wtype -k Print
check '[ "$(shotphase)" = select ]' "and Print works again without pressing Super" 40
sleep 1.5
S wtype -k Escape
check '[ "$(shotphase)" = idle ]' "Escape closes the tool"
kill "$kbdkeeper" 2>/dev/null

echo "== The UI crashes (SIGSEGV)"
uip=$(mainpid basalt-shell-ui.service)
kill -SEGV "$uip"
check '[ "$(mainpid basalt-shell-ui.service)" != "$uip" ] && [ "$(mainpid basalt-shell-ui.service)" != 0 ] && active basalt-shell-ui.service' "the UI came back (pid $uip, then $(mainpid basalt-shell-ui.service))" 80
check 'ui surfaces >/dev/null' "and answers"
check '[ "$(foots)" = 2 ]' "windows untouched"
echo "== A crash loop stops"
for n in 1 2 3 4 5 6 7; do
  p=$(mainpid basalt-shell-ui.service)
  [ -n "$p" ] && [ "$p" != 0 ] && kill -SEGV "$p" 2>/dev/null
  for _ in $(seq 1 30); do q=$(mainpid basalt-shell-ui.service); { [ "$q" != "$p" ] && [ "$q" != 0 ]; } && break; [ "$(uctl is-failed basalt-shell-ui.service)" = failed ] && break; sleep 0.2; done
done
check '[ "$(uctl is-failed basalt-shell-ui.service)" = failed ]' "after 5 crashes in a minute the UI stays down ($(uctl show -p NRestarts --value basalt-shell-ui.service) restarts)"
S basalt-shell-ui restart >/dev/null 2>&1
check 'active basalt-shell-ui.service && ui surfaces >/dev/null' "basalt-shell-ui restart brings it back" 80

echo "== One UI per display"
before=$(qs_pids | wc -l)
out=$(S timeout 20 /usr/bin/basalt-shell-ui 2>&1); st=$?
say "      second start: status $st: $out"
check '[ $st = 3 ] && [[ $out == *"already running on this display"* ]]' "a second basalt-shell-ui is refused with a plain message"
check '[ "$(qs_pids | wc -l)" = "$before" ]' "still one UI on wayland-1"
uctl start basalt-headless.service
check '[ -S $rt/wayland-2 ] && U env WAYLAND_DISPLAY=wayland-2 basalt-shell-ui ipc call shell surfaces >/dev/null 2>&1' "a headless session of the same user starts its own UI next to it" 160
check '[ "$(qs_pids wayland-2 | wc -l)" = 1 ] && [ "$(qs_pids wayland-1 | wc -l)" = 1 ]' "one UI on each display"
check 'U env BASALT_SHELL_SOCKET=$rt/basalt-shell-headless/shell.sock basalt-shell ctl state >/dev/null 2>&1' "the headless daemon answers on its own socket"
uctl stop basalt-headless.service

echo "== The panel on chosen displays"
sw -q create_output
sw -q output HEADLESS-2 resolution 2560x1080 position 1600 0 scale 1
check '[ "$(sw -t get_outputs -r | jq length)" = 2 ]' "a second display (HEADLESS-2)"
check '[[ $(ui panels) == "panels=HEADLESS-1,HEADLESS-2 "* ]]' "a panel on each display by default: $(ui panels)"
echo "== A click opens on the display that was clicked, not the one with the focused window"
sw -q '[app_id=foot]' move container to output HEADLESS-2
sw -q '[app_id=foot]' focus
check '[[ $(ui panels) == *"focused=HEADLESS-2"* ]]' "a window on HEADLESS-2 has the focus"
# The panel's items on HEADLESS-1, from its right end: power, quick
# settings, notifications; the clock in the middle (the calendar); the
# launcher button at the left end; Ask before the status icons.
for item in "quicksettings -61" "drawer -97" "calendar 800" "power -25" "launcher 24" "commandbar -225"; do
  read -r surf dx <<<"$item"
  click_at HEADLESS-1 "$dx" 18
  check "on HEADLESS-1 $surf" "a click on HEADLESS-1's panel opens $surf on HEADLESS-1: $(ui surfaceAt "$surf")" 12
  [ "$surf" = quicksettings ] && shot 05a-click-opens-where-clicked HEADLESS-1
  ui close >/dev/null; sleep 0.8
done
# The network item (network branch) sits left of the status icons; its
# place depends on the icons shown, so the clicks walk left from quick
# settings until the network popover opens.
netpos=""
for dx in $(seq -85 -8 -260); do
  click_at HEADLESS-1 "$dx" 18
  if [ -n "$(ui surfaceAt network)" ]; then netpos=$dx; break; fi
  ui close >/dev/null; sleep 0.5
done
check '[ -n "$netpos" ] && on HEADLESS-1 network' "a click on HEADLESS-1's network item (at $netpos from the right) opens the network popover on HEADLESS-1: $(ui surfaceAt network)" 12
ui close >/dev/null; sleep 0.8
click_at HEADLESS-2 24 18
check "on HEADLESS-2 launcher" "a click on HEADLESS-2's launcher button opens the launcher on HEADLESS-2"
ui close >/dev/null; sleep 0.8
ui toggle quicksettings >/dev/null; sleep 1.5
check "on HEADLESS-2 quicksettings" "Super+S (a key binding) opens quick settings on the focused display, HEADLESS-2"
ui close >/dev/null; sleep 0.8
ui toggle launcher >/dev/null; sleep 1.5
check "on HEADLESS-2 launcher" "Super+Space opens the launcher on the focused display, HEADLESS-2"
ui close >/dev/null; sleep 0.8

echo "== A new window opens on the workspace clicked on the other display's panel"
# As on a laptop with a monitor: the windows on HEADLESS-1 (focused), an
# empty workspace on HEADLESS-2. A click on that workspace's chip in
# HEADLESS-2's panel, then an app started from the launcher, the dock and
# a key binding: each window maps on that workspace.
sw -q '[app_id=foot]' move container to output HEADLESS-1
sw -q focus output HEADLESS-1
sleep 1
focused_ws() { sw -t get_workspaces -r | jq -r '.[] | select(.focused) | .num'; }
ws_of() { sw -t get_tree -r | jq -r --argjson id "$1" '.. | objects | select(.type? == "workspace") | select([.. | objects | .id?] | index($id)) | .num' | head -1; }
foot_ids() { sw -t get_tree -r | jq -r '[.. | objects | select(.app_id? == "foot") | .id] | sort | join(" ")'; }
new_foot() { comm -13 <(tr ' ' '\n' <<<"$1" | sort) <(foot_ids | tr ' ' '\n' | sort) | head -1; }
ws2=$(sw -t get_workspaces -r | jq -r '.[] | select(.output == "HEADLESS-2" and .visible) | .num')
check '[ -n "$ws2" ] && [ "$(focused_ws)" != "$ws2" ]' "workspace $ws2 is on HEADLESS-2, empty; the focus on HEADLESS-1 (workspace $(focused_ws))"
# click_chip: a click on workspace ws2's chip of HEADLESS-2's panel.
click_chip() {
  local xy
  xy=$(ui panelChips | awk -v n="$ws2" '$1 == "HEADLESS-2" && $2 == n { print $3, $4; exit }')
  [ -n "$xy" ] || { say "      (no chip $ws2 on HEADLESS-2: $(ui panelChips | tr '\n' ';'))"; return 1; }
  # shellcheck disable=SC2046,SC2086 # "W H" and "X Y"
  S /tmp/vclick $(layout) $xy left
  sleep 1
}
# launched HOW: a new terminal from HOW maps on workspace ws2.
launched() {
  local before id
  before=$(foot_ids)
  case $1 in
    launcher)
      click_at HEADLESS-2 24 18
      S wtype foot; sleep 1; S wtype -k Return ;;
    dock)
      local xy
      xy=$(ui dockIcons | awk '$1 == "HEADLESS-2" && $2 ~ /foot/ { print $3, $4; exit }')
      [ -n "$xy" ] || say "      (no foot icon in HEADLESS-2's dock: $(ui dockIcons | tr '\n' ';'))"
      # shellcheck disable=SC2046,SC2086 # "W H" and "X Y"
      [ -n "$xy" ] && S /tmp/vclick $(layout) $xy middle ;;
    key)
      # Super+Return (exec foot in the shipped config).
      S wtype -M logo -k Return -m logo ;;
  esac
  check '[ -n "$(new_foot "$before")" ]' "$1: a new terminal" 40
  id=$(new_foot "$before")
  check '[ "$(ws_of "$id")" = "$ws2" ]' "$1: it maps on workspace $ws2, the one clicked on HEADLESS-2's panel (it is on $(ws_of "$id"))"
  [ -n "$id" ] && sw -q "[con_id=$id] kill"
  sleep 0.5
  sw -q focus output HEADLESS-1
  sleep 0.5
}
for how in launcher dock key; do
  click_chip
  check '[ "$(focused_ws)" = "$ws2" ]' "a click on workspace $ws2 in HEADLESS-2's panel focuses it ($(focused_ws))"
  [ "$how" = launcher ] && shot 05b-workspace-clicked HEADLESS-2
  launched "$how"
done
sw -q '[app_id=foot]' move container to output HEADLESS-2
sw -q '[app_id=foot]' focus
say "      names: displays page $(ctl displays.state | jq -c '[.displays[] | [.number, .label]]'), panel choices $(ctl panel.state | jq -c '[.choices[] | [.number, .label]]'), desktop outputs $(ctl desktop | jq -c '[.outputs[] | [.number, .label]]')"
# The same names and the same numbers: the Displays page and the panel's
# choice list by number, the desktop state carries each output's number.
check '[ "$(ctl displays.state | jq -c "[.displays[] | [.number, .label]]")" = "$(ctl panel.state | jq -c "[.choices[] | [.number, .label]]")" ] && [ "$(ctl panel.state | jq -c "[.choices[] | [.number, .label]]")" = "$(ctl desktop | jq -c "[.outputs | sort_by(.number)[] | [.number, .label]]")" ]' "the Displays page, the panel's choice and the dock's displays use the same names and numbers"
check '! ctl panel.set "{\"display\":\"HEADLESS-2\"}" >/dev/null' "an agent cannot move the panel"
ui settingsPage appearance >/dev/null; sleep 2
settings_scroll 12
shot_all 05-appearance-panel-choice
ui setPanelDisplay HEADLESS-2 >/dev/null
check '[[ $(ui panels) == "panels=HEADLESS-2 "* ]]' "the panel only on HEADLESS-2: $(ui panels)"
check 'jq -e ".display == \"HEADLESS-2\"" /home/basalt/.config/basalt/panel.json >/dev/null' "panel.json keeps HEADLESS-2"
read -r _ y1 _ _ <<<"$(ws_rect HEADLESS-1)"
read -r _ y2 _ _ <<<"$(ws_rect HEADLESS-2)"
check '[ "$(ws_rect HEADLESS-1 | cut -d" " -f2)" -lt "$(ws_rect HEADLESS-2 | cut -d" " -f2)" ]' "windows on HEADLESS-1 use the top edge, HEADLESS-2 keeps the panel's space ($(ws_rect HEADLESS-1) / $(ws_rect HEADLESS-2))"
sw -q focus output HEADLESS-1
check '[[ $(ui panels) == *"focused=HEADLESS-1 popovers=HEADLESS-2" ]]' "focus on HEADLESS-1: panel popovers open under the panel on HEADLESS-2"
ui toggle quicksettings >/dev/null; sleep 1.5
check "on HEADLESS-2 quicksettings" "Super+S with the focus on HEADLESS-1, which has no panel: quick settings under the panel on HEADLESS-2"
shot 06-quicksettings-other-display HEADLESS-2
ui close >/dev/null
ui toggle commandbar >/dev/null; sleep 1.5
check "on HEADLESS-1 commandbar" "Super+A: the command bar on the focused display, HEADLESS-1, without a panel's gap ($(ui surfaceAt commandbar))"
shot 07-commandbar-focused-display HEADLESS-1
ui close >/dev/null
ui settingsPage dock >/dev/null; sleep 2
shot_all 08-dock-page-names
ui settingsPage displays >/dev/null; sleep 2
shot_all 09-displays-page-names
ui close >/dev/null
echo "== Two displays, the panel on HEADLESS-2: a closed notification, then its bell"
uip=$(mainpid basalt-shell-ui.service)
check 'notify_closed' "another closed notification"
click_clock right HEADLESS-2
click_bell left HEADLESS-2
check '[[ $(ui surfaces) == *notifications* ]] && [ "$(mainpid basalt-shell-ui.service)" = "$uip" ]' "the notification center opens from HEADLESS-2's bell, the UI runs"
ui close >/dev/null
echo "== The chosen display is removed"
sw -q output HEADLESS-2 unplug
check '[[ $(ui panels) == "panels=HEADLESS-1 "* ]]' "the panel moves to HEADLESS-1: $(ui panels)"
check '[ "$(ctl panel.state | jq -r ".fallback, .display" | tr "\n" " ")" = "true HEADLESS-2 " ]' "the choice is kept (fallback to every display)"
check '[ "$(ws_rect HEADLESS-1 | cut -d" " -f2)" -gt 0 ]' "HEADLESS-1 reserves the panel's space again: $(ws_rect HEADLESS-1)"
check 'active basalt-shell-ui.service && [ "$(foots)" = 2 ]' "nothing lost: the UI runs, the windows are open"
shot 10-after-unplug
sw -q '[title="Settings"]' focus 2>/dev/null
ui settingsPage appearance >/dev/null; sleep 2
settings_scroll 12
shot_all 11-appearance-fallback-note
ui close >/dev/null

echo "== The person's sway.d: a duplicate binding is quiet, a real error is a notification"
dconf=/home/basalt/.config/basalt-shell
nag() { pgrep -u $uid -x swaynag >/dev/null; }
# The shell's own notifications (ipc notifications never shows their
# text: what they say is checked in the daemon's journal).
notes() { ui notifications | grep -c 'name="Basalt"'; }
dlog() { U journalctl --user -u basalt-shelld.service --no-pager -o cat 2>/dev/null; }
U mkdir -p "$dconf/sway.d"
n0=$(notes)
# A personal file written before the shell handled the touchpad key, and
# one of the shell's own keys taken for something else.
U sh -c "printf '%s\n' '# mine' 'bindsym XF86TouchpadToggle exec touch /tmp/lab-mine-touchpad' 'bindsym Mod4+n exec touch /tmp/lab-mine-n' >$dconf/sway.d/50-lab-dup.conf"
sw -q reload
sleep 4
check '! nag' "a duplicate of the shell's bindings in sway.d: no error bar (swaynag not running)"
check '[ "$(notes)" = "$n0" ] && ! dlog | grep -q "sway config:"' "and no notification"
S wtype -k XF86TouchpadToggle
S wtype -M logo -k n -m logo
check '[ -e /tmp/lab-mine-touchpad ] && [ -e /tmp/lab-mine-n ]' "the person's bindings win (XF86TouchpadToggle and Super+N run theirs)"
# A managed include from an older shell (no --no-warn) that rebinds one
# of the shell's keys.
cp "$dconf/shortcuts/sway.conf" /tmp/lab-shortcuts.bak
U sh -c "printf '%s\n' 'bindsym Mod4+d exec true' >>$dconf/shortcuts/sway.conf"
sw -q reload
sleep 4
check '! nag && [ "$(notes)" = "$n0" ] && ! dlog | grep -q "sway config:"' "a duplicate in the managed shortcuts include: no bar, no notification"
cp /tmp/lab-shortcuts.bak "$dconf/shortcuts/sway.conf"
# A line sway cannot read.
U sh -c "printf '%s\n' '# broken' 'nonsense_command here' >$dconf/sway.d/60-lab-error.conf"
sw -q reload
check '[ "$(notes)" -gt "$n0" ] && dlog | grep -q "sway config: error on line 2 of .*/sway.d/60-lab-error.conf: Unknown/invalid command"' "a real error: a notification, for line 2 of the file ($(dlog | grep "sway config:" | tail -1))" 60
check '! nag' "and sway's error bar does not show"
shot 12-config-error-notification
U rm -f "$dconf/sway.d/50-lab-dup.conf" "$dconf/sway.d/60-lab-error.conf"
sw -q reload
sleep 3
check '! nag' "the files removed: sway reloads clean"
U journalctl --user -t basalt-shell-ui --no-pager 2>/dev/null | grep -i "config has problems" | tail -3 >/out/panel-config-errors.log

echo
echo "passed $pass, failed $fail"
U journalctl --user -u basalt-shell-ui.service -u basalt-shelld.service --no-pager -o short-monotonic 2>/dev/null | tail -60 >/out/panel-units.log
[ "$fail" = 0 ]
