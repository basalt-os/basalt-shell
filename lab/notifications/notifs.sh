#!/bin/bash
# Inside the container of lab/notifications/run.sh (systemd as init, the
# user basalt's manager running). As root: builds the shell from /src
# (and the older one from /src-old when mounted), installs it the way a
# package does, installs the lab's app (labchat.py, org.example.LabChat),
# and drives a desktop session of basalt in Portuguese (sway on its
# headless backend, two outputs, the desktop portal with its GTK backend)
# through real clients: the notification portal as a Flatpak app's
# libnotify uses it (Slack's path) and as GApplication does,
# org.freedesktop.Notifications directly, notify-send with and without
# actions. Clicks are a virtual pointer's (vclick), keys wtype's, the
# agent's a real `basalt-shell mcp` in a control session the person
# granted. Screenshots go to /out/notifs-*.png. Exit status 1 when a
# check fails.
set -uo pipefail
export LANG=C.UTF-8 GOCACHE=/tmp/gocache GOFLAGS=-mod=mod
uid=1000
rt=/run/user/$uid
pass=0
fail=0

say() { printf '%s\n' "$*"; }
ok() { pass=$((pass + 1)); say "ok    $*"; }
bad() { fail=$((fail + 1)); say "FAIL  $*"; }
check() {
  for _ in $(seq 1 "${3:-40}"); do
    if eval "$1"; then ok "$2"; return 0; fi
    sleep 0.25
  done
  bad "$2"
  return 1
}

SLANG=${SESSION_LANG:-pt_BR.UTF-8}
U() { runuser -u basalt -- env XDG_RUNTIME_DIR=$rt DBUS_SESSION_BUS_ADDRESS=unix:path=$rt/bus HOME=/home/basalt LANG=$SLANG "$@"; }
swaysock() { find "$rt" -maxdepth 1 -name 'sway-ipc.*.sock' 2>/dev/null | sort | head -1; }
S() { U env WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" "$@"; }
ui() { S basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
sw() { S swaymsg "$@"; }
uctl() { U systemctl --user "$@"; }
layout() { sw -t get_outputs -r | jq -r '[.[] | select(.active)] | "\(map(.rect.x + .rect.width) | max) \(map(.rect.y + .rect.height) | max)"'; }
out_rect() { sw -t get_outputs -r | jq -r --arg o "$1" '.[] | select(.name == $o) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
shot() { sleep 1; S grim -o "${2:-HEADLESS-1}" "/tmp/notifs-$1.png" && cp "/tmp/notifs-$1.png" /out/; }
# shellcheck disable=SC2046 # "W H"
click() { S /tmp/vclick $(layout) "$1" "$2" "${3:-left}"; sleep 1.5; }
key() { S wtype -k "$1"; sleep 0.4; }

# What sway says: the focused window's app id, the workspace and output
# with the focus, where a window is (its workspace's name, __i3_scratch
# when minimized).
focused_app() { sw -t get_tree -r | jq -r '[.. | objects | select(.focused? == true and (.type? == "con" or .type? == "floating_con"))][0].app_id // ""'; }
focused_ws() { sw -t get_workspaces -r | jq -r '.[] | select(.focused) | .name'; }
focused_out() { sw -t get_outputs -r | jq -r '.[] | select(.focused) | .name'; }
ws_of() { sw -t get_tree -r | jq -r --arg a "$1" '[.. | objects | select(.type? == "workspace") | select([.. | objects | .app_id?] | index($a))][0].name // ""'; }
labchat_log() { cat /tmp/labchat-run/labchat.log 2>/dev/null; }
log_has() { labchat_log | grep -q -- "$1"; }
audit() { U sh -c 'cat "${XDG_STATE_HOME:-$HOME/.local/state}"/basalt-shell/audit.jsonl' 2>/dev/null; }

LC=org.example.LabChat
LN=org.example.LabNote
# The lab's app, as the person: a client of the session bus and the
# compositor. LABCHAT_ID names a second one (Lab Note) for the other
# window on screen.
labchat() { S env LABCHAT_LOG=/tmp/labchat-run/labchat.log /usr/local/bin/labchat "$@"; }
labnote() { S env LABCHAT_ID=$LN LABCHAT_TITLE="Lab Note" LABCHAT_LOG=/tmp/labchat-run/labnote.log /usr/local/bin/labchat; }

# park: Lab Chat on workspace 3 of the second output, not shown (workspace
# 4 is), and Lab Note with the focus on the first output.
park() {
  sw -q "focus output HEADLESS-2; workspace 3"
  sw -q "[app_id=$LC] move container to workspace 3"
  sw -q "workspace 4; focus output HEADLESS-1; workspace 1; [app_id=$LN] focus"
  sleep 0.5
  [ "$(focused_app)" = "$LN" ] && [ "$(ws_of $LC)" = 3 ]
}

# The newest notification's line (ipc notifications), its key, and a
# wait for one newer than KEY.
nline() { ui notifications | head -1; }
nkey() { nline | cut -d' ' -f1; }
newer() { local k; k=$(nkey); [ -n "$k" ] && [ "$k" -gt "${1:-0}" ]; }
field() {
  if [ "$1" = name ]; then nline | grep -o 'name="[^"]*"' | sed 's/^name=//'; return; fi
  nline | tr ' ' '\n' | sed -n "s/^$1=//p"
}
# A popup's rectangle and its buttons: "KEY SCREEN X Y W H action:x,y ...".
prect() { ui popupRects | awk -v k="$1" '$1 == k'; }
# click_popup KEY [body|action|close|expand]
click_popup() {
  local line x y w p px py
  line=$(prect "$1")
  [ -n "$line" ] || { say "      (no popup $1: $(ui popupRects | tr '\n' '|'))"; return 1; }
  read -r _ _ x y w _ <<<"$line"
  if [ "${2:-body}" = body ]; then
    # The summary line: under the header, left of the header's buttons.
    click $((x + w / 2)) $((y + 44))
    return 0
  fi
  p=$(tr ' ' '\n' <<<"$line" | sed -n "s/^$2://p" | head -1)
  [ -n "$p" ] || { say "      (popup $1 has no $2 button: $line)"; return 1; }
  px=${p%,*}; py=${p#*,}
  click $((x + px)) $((y + py))
}

build() {
  local src=$1 ver=$2 stage=$3 w=/tmp/build-${3##*/}
  rm -rf "$w" "$stage"
  cp -r "$src" "$w"
  echo "$ver" >"$w/VERSION"
  make -s -C "$w" build >/dev/null && make -s -C "$w" install DESTDIR="$stage" PREFIX=/usr SYSCONFDIR=/etc >/dev/null
}
install_stage() {
  local stage=$1 f
  (cd "$stage" && find . -type f -printf '%P\n') | while read -r f; do
    install -D -m "$(stat -c %a "$stage/$f")" "$stage/$f" "/$f.basalt-new" && mv -f "/$f.basalt-new" "/$f"
  done
}
start_session() {
  U systemd-run --user --quiet --unit=basalt-notifs-session --collect \
    -E WLR_BACKENDS=headless -E WLR_RENDERER=pixman -E WLR_LIBINPUT_NO_DEVICES=1 -E WLR_HEADLESS_OUTPUTS=1 \
    -E LIBGL_ALWAYS_SOFTWARE=1 -E BASALT_SHELL_WEAK=1 -E LANG=$SLANG \
    /usr/bin/basalt-session sway
  check '[ -S $rt/wayland-1 ] && ui surfaces >/dev/null' "the desktop session is up (sway, headless backend, $SLANG)" 160
  sw -q output HEADLESS-1 resolution 1600x1000 position 0 0 scale 1
  sw -q create_output
  sw -q output HEADLESS-2 resolution 1280x900 position 1600 0 scale 1
  check '[ "$(sw -t get_outputs -r | jq length)" = 2 ]' "two outputs"
  # A keyboard that stays for the whole session (lab/keyboard does the
  # same): the headless backend has none, and each wtype adds one of its
  # own only while it runs, so no surface would hold the keyboard between
  # keys.
  S wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
  sleep 1
}
stop_session() {
  uctl stop basalt-notifs-session.service >/dev/null 2>&1
  for _ in $(seq 1 40); do [ -S $rt/wayland-1 ] || break; sleep 0.25; done
  uctl stop basalt-shelld.service basalt-shell-ui.service xdg-desktop-portal.service xdg-desktop-portal-gtk.service >/dev/null 2>&1
  uctl reset-failed >/dev/null 2>&1
  sleep 1
}
start_apps() {
  rm -rf /tmp/labchat-run && mkdir -p /tmp/labchat-run && chown basalt /tmp/labchat-run
  labnote & labchat &
  check '[ -n "$(ws_of '$LC')" ] && [ -n "$(ws_of '$LN')" ]' "Lab Chat and Lab Note have their windows" 80
  check 'park' "Lab Chat on workspace 3 of HEADLESS-2 (not shown), Lab Note focused on HEADLESS-1"
}

echo "== Build"
build /src 0.10.6 /tmp/stage-new || { bad "build of this checkout"; exit 1; }
if [ -d /src-old ]; then build /src-old 0.10.6 /tmp/stage-old || { bad "build of the older shell"; exit 1; }; fi
(cd /tmp/build-stage-new && go build -o /tmp/vclick ./lab/panel/vclick) || { bad "vclick"; exit 1; }
chmod 755 /tmp/vclick
install -D -m755 /src/lab/notifications/labchat.py /usr/local/bin/labchat
install -D -m644 /src/lab/notifications/$LC.desktop /usr/share/applications/$LC.desktop
install -D -m644 /src/lab/notifications/$LC.svg /usr/share/icons/hicolor/scalable/apps/$LC.svg
ok "built this checkout; the lab's app installed ($LC, Name[pt_BR]=Bate-papo do lab)"

if [ -d /src-old ]; then
  echo "== The shell before this change"
  install_stage /tmp/stage-old
  start_session
  start_apps
  labchat portal-libnotify
  sleep 2
  shot old-portal-popup
  read -r ox _ ow _ <<<"$(out_rect HEADLESS-1)"
  # The popup hangs from the top right corner, under the panel: a click on
  # its text.
  click $((ox + ow - 200)) 90
  sleep 1
  if log_has "portal-signal"; then bad "older shell: a click on the notification reached the app"; else ok "reproduced: a click on the notification does nothing (the app is not told: $(labchat_log | grep -c portal-signal) ActionInvoked)"; fi
  [ "$(focused_app)" = "$LN" ] && ok "reproduced: Lab Chat stays where it was (focused: $(focused_app), Lab Chat on workspace $(ws_of $LC))" || bad "older shell: the focus moved to $(focused_app)"
  ui open notifications >/dev/null; sleep 1.5
  shot old-notification-center
  ui close >/dev/null
  stop_session
fi

echo "== This change"
install_stage /tmp/stage-new
start_session
check 'U busctl --user get-property org.freedesktop.portal.Desktop /org/freedesktop/portal/desktop org.freedesktop.portal.Notification version >/dev/null 2>&1' "the desktop portal answers, with its Notification interface ($(U busctl --user get-property org.freedesktop.portal.Desktop /org/freedesktop/portal/desktop org.freedesktop.portal.Notification version 2>/dev/null))" 40
caps=$(U busctl --user call org.freedesktop.Notifications /org/freedesktop/Notifications org.freedesktop.Notifications GetCapabilities 2>/dev/null)
say "info  the notification server's capabilities: $caps"
[[ $caps == *'"actions"'* && $caps != *inline-reply* && $caps != *body-markup* && $caps != *action-icons* ]] && ok "it advertises actions, and no inline reply, markup or action icons (not implemented)" || bad "capabilities: $caps"
start_apps
# What goes over the session bus for notifications, for the record.
U dbus-monitor --session "interface='org.freedesktop.Notifications'" "interface='org.freedesktop.impl.portal.Notification'" \
  "interface='org.freedesktop.portal.Notification'" "interface='org.freedesktop.Application'" >/out/notifs-dbus.log 2>&1 &
monpid=$!
if [ -n "${SETUP_ONLY:-}" ]; then
  say "SETUP_ONLY: the session and the apps are up"
  exit 0
fi

echo "== A Flatpak app's notification through the portal (libnotify, Slack's path)"
k0=$(nkey); k0=${k0:-0}
labchat portal-libnotify
check 'newer $k0' "the notification arrives (through xdg-desktop-portal and its GTK backend)" 40
say "info  $(nline)"
check '[ "$(field app)" = "'$LC'" ]' "its app is the desktop entry the portal names ($(field app))"
check '[ "$(field name)" = "\"Bate-papo do lab\"" ]' "named by the entry's translated name, not \"App\" ($(field name))"
[ "$(field icon)" = yes ] && ok "an icon" || bad "no icon"
[ "$(field buttons)" = 0 ] && [ "$(field empty)" = 0 ] && ok "no button: the default action (empty label) is not one" || bad "buttons: $(nline)"
[ "$(field default)" = yes ] && [ "$(field clickable)" = yes ] && ok "a default action: clickable" || bad "not clickable: $(nline)"
k=$(nkey)
shot portal-popup
click_popup "$k" expand && shot portal-popup-expanded
check 'prect '$k' | grep -q expand:' "a long body has the chevron, and it unfolds the body (not an activation)" 8
log_has portal-signal && bad "the chevron told the app" || ok "the chevron does not open it"
click_popup "$k" body
check 'log_has "portal-signal default"' "a click on it: the app is told (portal ActionInvoked \"default\")" 20
check '[ "$(focused_app)" = "'$LC'" ]' "Lab Chat has the focus ($(focused_app))" 20
check '[ "$(focused_out)" = HEADLESS-2 ] && [ "$(focused_ws)" = 3 ]' "on its own output and workspace, shown (output $(focused_out), workspace $(focused_ws))"
check '! ui notifications | grep -q "^$k "' "and the notification is closed"
grep -q '"notification.action"' <<<"$(audit)" && ok "the click is in the activity log" || bad "no notification.action record"
audit | grep '"notification.action"' | tail -1 | grep -q 'Ana in' && bad "the activity log holds the notification's text" || ok "the activity log names the app, not the text"

echo "== The portal as GApplication uses it: default-action app.open-chat(\"general\"), a button, the window minimized"
park || bad "park"
sw -q "[app_id=$LC] move scratchpad"
check '[ "$(ws_of '$LC')" = __i3_scratch ]' "Lab Chat minimized (in sway's scratchpad)"
k0=$(nkey); labchat portal-gapp
check 'newer $k0' "the notification arrives"
say "info  $(nline)"
[ "$(field buttons)" = 1 ] && [ "$(field empty)" = 0 ] && [ "$(field default)" = yes ] && ok "one button (Mark as read); the default action is not one" || bad "$(nline)"
k=$(nkey)
shot gapp-popup
click_popup "$k" body
check 'log_has "action open-chat general"' "a click on it: the app's action open-chat(\"general\") (ActivateAction through the portal)" 20
check '[ "$(focused_app)" = "'$LC'" ] && [ "$(ws_of '$LC')" != __i3_scratch ]' "Lab Chat brought back from minimized and focused (workspace $(ws_of $LC))" 20
say "info  $(labchat_log | grep 'action open-chat' | tail -1)"

echo "== A button"
park || bad "park"
k0=$(nkey); labchat portal-gapp
check 'newer $k0' "the notification arrives"
k=$(nkey)
click_popup "$k" action
check 'log_has "action mark-read"' "the button runs the app's action (mark-read)" 20
check '[ "$(focused_app)" = "'$LN'" ]' "and moves no window (focused: $(focused_app))" 8
check '! ui notifications | grep -q "^$k "' "and closes the notification"

echo "== org.freedesktop.Notifications directly: desktop-entry hint, empty app name, a default action, a button"
park || bad "park"
k0=$(nkey); labchat fdo
check 'newer $k0' "the notification arrives"
say "info  $(nline)"
[ "$(field app)" = $LC ] && [ "$(field name)" = '"Bate-papo do lab"' ] && [ "$(field buttons)" = 1 ] && ok "named by its desktop entry, one button" || bad "$(nline)"
k=$(nkey)
click_popup "$k" body
check 'log_has "fdo-action default"' "a click: ActionInvoked \"default\" reaches the app" 20
check '[ "$(focused_app)" = "'$LC'" ] && [ "$(focused_out)" = HEADLESS-2 ]' "Lab Chat focused on its output ($(focused_app), $(focused_out))" 20
say "info  $(labchat_log | grep 'fdo-action' | tail -1) (no activation token: Quickshell sends no ActivationToken)"

echo "== notify-send: no action, the app named only by its untranslated name"
park || bad "park"
k0=$(nkey); S notify-send -a "Lab Chat" "Backup done" "No action here"
check 'newer $k0' "the notification arrives"
say "info  $(nline)"
[ "$(field app)" = $LC ] && [ "$(field name)" = '"Bate-papo do lab"' ] && ok "\"Lab Chat\" is the entry Bate-papo do lab" || bad "$(nline)"
[ "$(field default)" = no ] && [ "$(field clickable)" = yes ] && ok "no default action, but its app has a window: clickable" || bad "$(nline)"
k=$(nkey)
click_popup "$k" body
check '[ "$(focused_app)" = "'$LC'" ]' "a click brings Lab Chat forward ($(focused_app))" 20

echo "== notify-send --action=default=Open --action=later=Later --wait"
park || bad "park"
k0=$(nkey)
S notify-send -a "Lab Chat" --action=default=Open --action=later=Later -w "Pick one" "two actions" >/tmp/ns1.out 2>&1 &
check 'newer $k0' "the notification arrives"
say "info  $(nline)"
[ "$(field buttons)" = 1 ] && [ "$(field default)" = yes ] && ok "one button (Later): the default action, even with a label, is not one" || bad "$(nline)"
k=$(nkey)
shot notify-send-popup
click_popup "$k" action
check 'grep -qx later /tmp/ns1.out' "the button: notify-send prints later" 20
k0=$(nkey)
S notify-send -a "Lab Chat" --action=default=Open --action=later=Later -w "Pick one" "again" >/tmp/ns2.out 2>&1 &
check 'newer $k0' "another one"
k=$(nkey)
click_popup "$k" body
check 'grep -qx default /tmp/ns2.out' "a click on it: notify-send prints default" 20

echo "== A sender the shell cannot name, an app that is not running"
park || bad "park"
k0=$(nkey); S notify-send -a "Gone app" "From an app that left" "no window"
check 'newer $k0' "the notification arrives"
say "info  $(nline)"
[ "$(field name)" = '"Gone app"' ] && [ "$(field app)" = - ] && [ "$(field clickable)" = no ] && ok "its own name, not clickable" || bad "$(nline)"
k=$(nkey)
click_popup "$k" body
check 'ui notifications | grep -q "^$k " && [ "$(focused_app)" = "'$LN'" ]' "a click does nothing (it stays, the focus stays)" 8
k0=$(nkey)
S gdbus call --session --dest org.freedesktop.Notifications --object-path /org/freedesktop/Notifications \
  --method org.freedesktop.Notifications.Notify "" 0 "" "Nameless" "no app name, no hints" '[]' '{}' 0 >/dev/null
check 'newer $k0' "a notification with no name at all"
[ "$(field name)" = '""' ] && ok "no generic \"App\": the name is left out" || bad "$(nline)"
ui dismissPopups >/dev/null

echo "== Keyboard, in the notification center"
park || bad "park"
k0=$(nkey); labchat fdo
check 'newer $k0' "a notification"
kopen=$(nkey)
k0=$(nkey); labchat portal-gapp
check 'newer $k0' "and another"
kdel=$(nkey)
ui dismissPopups >/dev/null
ui open notifications >/dev/null; sleep 1.5
for _ in $(seq 1 12); do [ "$(ui focused)" = "notification-$kdel" ] && break; key Tab; done
check '[ "$(ui focused)" = "notification-$kdel" ]' "Tab reaches a notification ($(ui focused))" 8
shot center-focus
key Delete
check '! ui notifications | grep -q "^$kdel "' "Delete dismisses it"
for _ in $(seq 1 12); do [ "$(ui focused)" = "notification-$kopen" ] && break; key Tab; done
check '[ "$(ui focused)" = "notification-$kopen" ]' "Tab reaches the other ($(ui focused))" 8
# shellcheck disable=SC2034 # read by the check's eval
n0=$(labchat_log | grep -c "fdo-action default")
key Return
check '[ "$(labchat_log | grep -c "fdo-action default")" -gt "$n0" ]' "Return opens it: the app is told" 20
check '[ "$(focused_app)" = "'$LC'" ] && [[ $(ui surfaces) != *notifications* ]]' "Lab Chat focused, the notification center closed ($(ui surfaces))" 20

echo "== Agents may not click a notification"
park || bad "park"
cat >/tmp/agent.py <<'PY'
import json, subprocess, sys, time
p = subprocess.Popen(["basalt-shell", "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
n = 0
def rpc(m, params):
    global n
    n += 1
    p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": n, "method": m, "params": params}) + "\n"); p.stdin.flush()
    return json.loads(p.stdout.readline())
def tool(name, args):
    r = rpc("tools/call", {"name": name, "arguments": args})
    return r["result"]["content"][0].get("text", "")
rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "lab", "version": "1"}})
print("control:", tool("agent_control_request", {"reason": "lab: notifications", "minutes": 3})[:80], flush=True)
open("/tmp/agent.ready", "w").close()
while True:
    line = sys.stdin.readline()
    if not line or line.strip() == "stop":
        break
    x, y = line.split()
    print("click:", tool("input_pointer_click", {"x": int(x), "y": int(y)})[:120], flush=True)
    open("/tmp/agent.clicked", "w").close()
print("stop:", tool("agent_control_stop", {})[:60], flush=True)
PY
rm -f /tmp/agent.ready /tmp/agent.clicked /tmp/agent.in; mkfifo /tmp/agent.in; chmod 666 /tmp/agent.in
S env BASALT_SHELL_MCP_WAIT=60 python3 /tmp/agent.py </tmp/agent.in >/tmp/agent.out 2>&1 &
exec 7>/tmp/agent.in
# The person grants the session on the sheet (it opens on Decline).
check '[ "$(ui focused)" = confirm-decline ]' "the control session's sheet asks the person" 80
sleep 1.2; key Right; key Return
check '[ -e /tmp/agent.ready ]' "the person granted it" 40
sleep 2.5
k0=$(nkey); labchat portal-libnotify
check 'newer $k0' "a notification"
k=$(nkey)
read -r _ _ x y w _ <<<"$(prect "$k")"
before=$(labchat_log | grep -c portal-signal)
echo "$((x + w / 2)) $((y + 44))" >&7
check '[ -e /tmp/agent.clicked ]' "the agent clicks it" 40
say "info  the agent: $(grep -E '^(control|click):' /tmp/agent.out | tr '\n' ' ')"
sleep 1.5
[ "$(labchat_log | grep -c portal-signal)" = "$before" ] && ok "the app is not told" || bad "the agent's click reached the app"
[ "$(focused_app)" = "$LN" ] && ok "no window moved (focused: $(focused_app))" || bad "the agent's click moved the focus to $(focused_app)"
ui notifications | grep -q "^$k " && ok "the notification stays" || bad "the agent's click closed it"
audit | grep -q 'notification.activate refused right after agent input' && ok "the refusal is in the activity log" || bad "no refusal in the activity log"
echo stop >&7; exec 7>&-
sleep 3
click_popup "$k" body
check 'log_has "portal-signal default" && [ "$(labchat_log | grep -c portal-signal)" -gt "$before" ]' "the person's own click a moment later opens it" 20

kill "$monpid" 2>/dev/null

echo "== Results"
say "pass $pass, fail $fail"
U journalctl --user -b --no-pager -u basalt-shell-ui.service -u basalt-shelld.service -u xdg-desktop-portal.service -u xdg-desktop-portal-gtk.service >/out/notifs-units.log 2>&1 || true
[ "$fail" = 0 ]
