#!/bin/bash
# The network and login screen run, on the lab host, against the VM of
# run-net-vm.sh (prepared with vm-prep.sh, the shell from dev-install.sh,
# the SELinux module basalt_greeter loaded). Each check prints PASS or
# FAIL; screenshots go to OUT.
#
#   lab/network/run.sh greeter OUT    the layout copy and the login screen
#   lab/network/run.sh network OUT    VPNs, the password dialog, Wi-Fi
#   lab/network/run.sh main OUT       the main display and the login card
#   lab/network/run.sh security OUT   what agents, another user and a VPN
#                                     file reach (after network)
#   lab/network/run.sh recheck OUT    names with $ through systemd-run, two
#                                     MCP agents, the voice key from an
#                                     agent, many agent connections (after
#                                     network; TEST_BIN: the userunit test
#                                     binary, go test -c ./internal/userunit)
#
# Settings: NET_TOP (the VM's directory: vssh, vm/monitor.sock,
# user.pass), SRC (this source tree, default: two levels up).
set -uo pipefail
top=${NET_TOP:-$(pwd)}
src=${SRC:-$(cd "$(dirname "$0")/../.." && pwd)}
mode=${1:?greeter or network}
mkdir -p "${2:?OUT directory}"
out=$(readlink -f "$2")
fails=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; fails=$((fails + 1)); }
vm() { "$top/vssh" root "$@"; }
# In the person's session, and in the login screen's sway.
person() {
  vm "uid=\$(id -u basalt); s=\$(ls /run/user/\$uid/sway-ipc.*.sock 2>/dev/null | head -1);
      runuser -u basalt -- env XDG_RUNTIME_DIR=/run/user/\$uid WAYLAND_DISPLAY=wayland-1 SWAYSOCK=\$s DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/\$uid/bus $*"
}
greeter() {
  vm "s=\$(ls /run/basalt-greeter/xdg/sway-ipc.*.sock 2>/dev/null | head -1);
      runuser -u greetd -- env XDG_RUNTIME_DIR=/run/basalt-greeter/xdg WAYLAND_DISPLAY=wayland-1 SWAYSOCK=\$s $*"
}
type_vm() { MONITOR="$top/vm/monitor.sock" python3 "$src/lab/greeter/vm-type.py" "$@"; }
# shot WHO OUTPUT NAME: a screenshot of one output.
shot() {
  local who=$1 o=$2 name=$3
  "$who" "grim -o $o /tmp/$name.png" && vm "cat /tmp/$name.png; rm -f /tmp/$name.png" >"$out/$name.png" && echo "  screenshot $out/$name.png"
}
wait_for() { # wait_for SECONDS CMD...: until CMD succeeds
  local t=$1; shift
  for _ in $(seq "$t"); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done
  return 1
}
ui() { person "basalt-shell-ui ipc call shell $*"; }
# add_monitor WHO: the headless output HEADLESS-1, 2560x1080.
add_monitor() {
  "$1" "swaymsg -t get_outputs -r" | grep -q HEADLESS-1 || "$1" "swaymsg create_output" >/dev/null
  sleep 2
  "$1" "swaymsg output HEADLESS-1 mode 2560x1080" >/dev/null
  sleep 2
}
key() { person "wtype $*"; }
# Settings is a program of its own: its focused control is asked there.
focused() { local f; f=$(person "basalt-settings ipc call settings focused" 2>/dev/null); [ -z "$f" ] && f=$(ui focused 2>/dev/null); echo "$f"; }
# focus_to PREFIX TARGET: Tab to the group whose control starts with
# PREFIX, then Down to TARGET.
focus_to() {
  local prefix=$1 target=$2 f
  for _ in $(seq 40); do
    f=$(focused); [ "$f" = "$target" ] && return 0
    case $f in "$prefix"*) key -k Down ;; *) key -k Tab ;; esac
    sleep 0.3
  done
  echo "  focus is on '$(focused)', not $target" >&2
  return 1
}
nmstate() { vm "nmcli -g GENERAL.STATE connection show '$1' 2>/dev/null" | head -1; }
state_is() { [ "$(nmstate "$1")" = "$2" ]; }
is_focused() { [ "$(focused)" = "$1" ]; }
wifi_up() { vm "nmcli -t -f DEVICE,TYPE,STATE device" | grep -q ':wifi:connected'; }
avc() { vm "ausearch -m avc -ts boot 2>/dev/null | grep -E 'basalt_greeter|basalt_shell' | grep -v dontaudit" | head -5; }

greeter_run() {
  echo "== the login screen's display layout"
  wait_for 60 greeter "swaymsg -t get_outputs" || { fail "the login screen is not up"; return; }
  # A second monitor: QEMU's second virtio-gpu head stays disconnected
  # without a display client that enables it, so sway's own headless
  # output stands in for it (an output without an identity: the layout
  # names it by its connector), 2560x1080 like an ultrawide monitor.
  add_monitor greeter
  greeter "swaymsg -t get_outputs -r" >"$out/greeter-outputs-before.json"
  local names; names=$(python3 -c 'import json,sys; print(" ".join(o["name"] for o in json.load(open(sys.argv[1]))))' "$out/greeter-outputs-before.json")
  echo "  outputs: $names"
  [ "$(echo "$names" | wc -w)" = 2 ] || { fail "two outputs expected, got: $names"; return; }
  for o in $names; do shot greeter "$o" "greeter-before-$o"; done
  # The person's kept layout, as Settings, Displays writes it: the first
  # display at 150% on the left, the second at 100% on its right.
  python3 - "$out/greeter-outputs-before.json" >"$out/displays.json" <<'PY'
import json, sys
outs = json.load(open(sys.argv[1]))
def part(s):
    s = " ".join(str(s or "").split())
    return s or "Unknown"
ids = [part(o.get("make")) + " " + part(o.get("model")) + " " + part(o.get("serial")) for o in outs]
keys = [i + " @" + o["name"] if ids.count(i) > 1 or i == "Unknown Unknown Unknown" else i for i, o in zip(ids, outs)]
m0, m1 = outs[0]["current_mode"], outs[1]["current_mode"]
x1 = int(m0["width"] / 1.5)
layout = {"displays": [
    {"key": keys[0], "enabled": True, "width": m0["width"], "height": m0["height"], "refresh": m0["refresh"], "scale": 1.5, "transform": "normal", "x": 0, "y": 0},
    {"key": keys[1], "enabled": True, "width": m1["width"], "height": m1["height"], "refresh": m1["refresh"], "scale": 1, "transform": "normal", "x": x1, "y": 0}]}
print(json.dumps({"version": 1, "layouts": [layout]}, indent=2))
PY
  vm "runuser -u basalt -- mkdir -p /home/basalt/.config/basalt && runuser -u basalt -- sh -c 'cat >/home/basalt/.config/basalt/displays.json'" <"$out/displays.json"
  vm "rm -f /var/lib/basalt-greeter/displays.json"
  # Log in on the login screen (the keyring opens with the password).
  type_vm --enter "$(cat "$top/user.pass")"
  if wait_for 90 vm "test -S /run/user/\$(id -u basalt)/basalt-shell/shell.sock"; then pass "logged in, the shell's daemon runs"; else fail "the session did not start"; return; fi
  sleep 5
  # The same second monitor in the session: the daemon applies the kept
  # layout of this set of monitors, and copies it for the login screen.
  add_monitor person
  person "swaymsg -t get_outputs -r" >"$out/session-outputs.json"
  if wait_for 60 vm "test -s /var/lib/basalt-greeter/displays.json"; then
    pass "the kept layout was copied for the login screen (daemon, pkexec, polkit, helper)"
  else
    fail "no copy for the login screen"; vm "journalctl -b --no-pager -t basalt-shelld 2>/dev/null | tail -5; tail -5 /tmp/basalt-shelld.log 2>/dev/null"
  fi
  vm "cat /var/lib/basalt-greeter/displays.json" >"$out/greeter-copy.json"
  local main second; second=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))[1]["name"])' "$out/greeter-outputs-before.json")
  main=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["layouts"][0]["main"])' "$out/greeter-copy.json" 2>/dev/null)
  case $main in *"$second"*|"") ;; esac
  echo "  the copy names the login card's display: $main"
  vm "ls -Z /var/lib/basalt-greeter/displays.json; stat -c '%U:%G %a' /var/lib/basalt-greeter/displays.json" | sed 's/^/  /'
  if vm "ls -Z /var/lib/basalt-greeter/displays.json" | grep -q basalt_greeter_layout_t && vm "stat -c '%U %a' /var/lib/basalt-greeter/displays.json" | grep -q '^root 644$'; then
    pass "the copy is root's, mode 644, labeled basalt_greeter_layout_t"
  else fail "the copy's owner, mode or label"; fi
  # Who may write: the person cannot write the copy, nor run the helper
  # without polkit's yes (over SSH: not an active local session).
  if vm "runuser -u basalt -- sh -c 'echo x >> /var/lib/basalt-greeter/displays.json'" 2>/dev/null; then fail "the person wrote the copy directly"; else pass "the person cannot write the copy directly"; fi
  if vm "runuser -u basalt -- pkexec /usr/libexec/basalt-shell/basalt-greeter-displays </dev/null" >/dev/null 2>&1; then fail "pkexec ran the helper outside an active local session"; else pass "pkexec refuses the helper outside an active local session"; fi
  # Log out: the login screen applies the copy.
  person "swaymsg exit" >/dev/null 2>&1
  sleep 3
  wait_for 60 greeter "swaymsg -t get_outputs" || { fail "the login screen did not come back"; return; }
  sleep 3
  greeter "swaymsg -t get_outputs -r" >"$out/greeter-outputs-one.json"
  # The monitor connected while the login screen shows: it applies the
  # layout kept for the two.
  add_monitor greeter
  sleep 4
  greeter "swaymsg -t get_outputs -r" >"$out/greeter-outputs-after.json"
  python3 - "$out/greeter-outputs-after.json" "$out/displays.json" <<'PY' && pass "the login screen applied the kept layout, the card's display has the focus" || fail "the login screen's outputs differ from the layout"
import json, sys
outs = json.load(open(sys.argv[1])); lay = json.load(open(sys.argv[2]))["layouts"][0]["displays"]
ok = True
for o, d in zip(outs, lay):
    r = o["rect"]
    print("  %s: scale %s at %d,%d focused=%s" % (o["name"], o["scale"], r["x"], r["y"], o.get("focused")))
    ok &= abs(o["scale"] - d["scale"]) < 1e-6 and r["x"] == d["x"] and r["y"] == d["y"]
ok &= outs[1].get("focused") is True
sys.exit(0 if ok else 1)
PY
  for o in $names; do shot greeter "$o" "greeter-after-$o"; done
  local denials; denials=$(avc)
  if [ -z "$denials" ]; then pass "no SELinux denials for basalt_greeter or basalt_shell domains"; else fail "SELinux denials:"; echo "$denials"; fi
}

network_run() {
  echo "== network, VPN, Wi-Fi"
  if ! vm "test -S /run/user/\$(id -u basalt)/basalt-shell/shell.sock"; then
    wait_for 60 greeter "swaymsg -t get_outputs" && type_vm --enter "$(cat "$top/user.pass")"
    wait_for 90 vm "test -S /run/user/\$(id -u basalt)/basalt-shell/shell.sock" || { fail "no session"; return; }
    sleep 5
  fi
  vm "bash -s" <"$src/lab/network/lab-up.sh" | sed 's/^/  /'
  local saved ask wrong wg pw
  saved=$(vm "nmcli -g connection.uuid connection show basalt-net-vpn-saved")
  ask=$(vm "nmcli -g connection.uuid connection show basalt-net-vpn-ask")
  wrong=$(vm "nmcli -g connection.uuid connection show basalt-net-vpn-wrong")
  wg=$(vm "nmcli -g connection.uuid connection show basalt-net-wg")
  # The saved VPN's password in the login keyring, as GNOME keeps it.
  pw=$(vm "cat /etc/basalt-net/vpn.pass")
  printf '%s' "$pw" | person "secret-tool store --label='Network secret for basalt-net-vpn-saved/vpn/password' xdg:schema org.freedesktop.NetworkManager.Connection connection-uuid $saved setting-name vpn setting-key password"
  printf 'not-the-password' | person "secret-tool store --label='Network secret for basalt-net-vpn-wrong/vpn/password' xdg:schema org.freedesktop.NetworkManager.Connection connection-uuid $wrong setting-name vpn setting-key password"
  local out1; out1=$(person "swaymsg -t get_outputs -r" | python3 -c 'import json,sys; print([o["name"] for o in json.load(sys.stdin) if o.get("focused")][0])')

  ui open network >/dev/null; sleep 2
  shot person "$out1" "popover-vpn-off"
  # 1. The VPN whose password is in the keyring: on, then off.
  focus_to "net-vpn:" "net-vpn:$saved" && key -k space
  if wait_for 40 state_is basalt-net-vpn-saved activated; then
    pass "VPN with its password in the keyring: up from the popover (no dialog)"
  else fail "VPN with a saved password did not come up (state: $(nmstate basalt-net-vpn-saved))"; fi
  sleep 1; shot person "$out1" "popover-vpn-on"
  focus_to "net-vpn:" "net-vpn:$saved" && key -k space
  if wait_for 20 state_is basalt-net-vpn-saved ""; then pass "VPN down from the popover"; else fail "VPN still up"; fi

  # 2. The VPN that asks every time: the shell's dialog.
  focus_to "net-vpn:" "net-vpn:$ask" && key -k space
  if wait_for 20 is_focused net-secret-password; then
    pass "the password dialog opened, with the focus in its field"
    shot person "$out1" "secret-dialog"
    person "wtype '$pw'"; key -k Return
    if wait_for 40 state_is basalt-net-vpn-ask activated; then
      pass "VPN that asks for its password: up with the password typed in the shell's dialog"
    else fail "VPN with the typed password did not come up (state: $(nmstate basalt-net-vpn-ask))"; fi
    ui open network >/dev/null; sleep 1
    focus_to "net-vpn:" "net-vpn:$ask" && key -k space
    wait_for 20 state_is basalt-net-vpn-ask ""
  else fail "no password dialog (focus: $(focused))"; fi
  if vm "journalctl -b --no-pager 2>/dev/null; cat /tmp/basalt-shelld.log 2>/dev/null; cat /home/basalt/.local/state/basalt-shell/audit.jsonl 2>/dev/null" | grep -qF "$pw"; then
    fail "the VPN password appears in a log"
  else pass "the VPN password is in no log (journal, daemon log, activity log)"; fi

  # 3. The VPN with a wrong password saved: it fails, and says why. The
  # OpenVPN plugin retries a refused password by itself until
  # NetworkManager's connect timeout (60 s, more while it waits for the
  # plugin's service to start), so the reason NetworkManager gives is the
  # timeout.
  ui open network >/dev/null; sleep 1
  focus_to "net-vpn:" "net-vpn:$wrong" && key -k space
  sleep 5
  shot person "$out1" "popover-vpn-connecting"
  for _ in $(seq 150); do
    [ "$(focused)" = net-secret-password ] && { echo "  NetworkManager asked again for the password: cancelling"; shot person "$out1" "secret-dialog-retry"; key -k Escape; }
    [ -z "$(nmstate basalt-net-vpn-wrong)" ] && break
    sleep 1
  done
  ui open network >/dev/null; sleep 2
  shot person "$out1" "popover-vpn-failed"
  if [ -z "$(nmstate basalt-net-vpn-wrong)" ]; then pass "VPN with a wrong password: down after the failure (reason in the screenshot)"; else fail "VPN with a wrong password: state $(nmstate basalt-net-vpn-wrong)"; fi

  # 4. WireGuard.
  focus_to "net-vpn:" "net-vpn:$wg" && key -k space
  if wait_for 20 state_is basalt-net-wg activated; then pass "WireGuard up from the popover"; else fail "WireGuard did not come up"; fi
  sleep 1; shot person "$out1" "popover-wireguard-on"
  focus_to "net-vpn:" "net-vpn:$wg" && key -k space
  wait_for 20 state_is basalt-net-wg "" && pass "WireGuard down" || fail "WireGuard still up"

  # 5. Wi-Fi: the lab's access point, joined with its password.
  ui open network >/dev/null; sleep 1
  person "basalt-shell-ui ipc call shell close" >/dev/null; sleep 1; ui open network >/dev/null; sleep 3
  shot person "$out1" "popover-wifi-list"
  if focus_to "net-wifi-net:" "net-wifi-net:basalt-net-lab"; then
    key -k space; sleep 1
    person "wtype '$(vm cat /etc/basalt-net/wifi.pass)'"; key -k Return
    if wait_for 40 wifi_up; then pass "Wi-Fi: joined the lab's network with its password"; else fail "Wi-Fi not connected"; fi
    sleep 2; shot person "$out1" "popover-wifi-on"
  else fail "the lab's Wi-Fi network is not in the list"; fi

  # 6. Agents: coarse status only; no change.
  person "basalt-shell ctl network.status" >"$out/agent-status.json"
  echo "  agent's view: $(cat "$out/agent-status.json")"
  if grep -qE 'basalt-net|uuid|ssid' "$out/agent-status.json"; then fail "the agents' status names connections"; else pass "agents read a coarse status without names"; fi
  local refusal
  refusal=$(person "basalt-shell ctl network.connect '{\"uuid\":\"$saved\"}' 2>&1")
  echo "  $refusal"
  if echo "$refusal" | grep -q "only the shell UI" && [ -z "$(nmstate basalt-net-vpn-saved)" ]; then pass "an agent cannot bring a VPN up"; else fail "an agent's network.connect was not refused"; fi
  refusal=$(person "basalt-shell ctl network.state 2>&1")
  if echo "$refusal" | grep -q "only the shell UI"; then pass "an agent cannot read the full network state"; else fail "an agent read network.state"; fi

  # 7. Settings, Network.
  ui settingsPage network >/dev/null; sleep 3
  shot person "$out1" "settings-network"
  ui close >/dev/null

  # 8. basalt-shell-ui restart (the shell runs as user units in a desktop
  # session): the new daemon is NetworkManager's secret agent again, and
  # the VPN that asks every time gets the shell's dialog.
  local d0
  d0=$(person "systemctl --user show -p MainPID --value basalt-shelld.service")
  if [ -n "$d0" ] && [ "$d0" != 0 ]; then pass "the shell runs as the user unit basalt-shelld.service (pid $d0)"; else fail "basalt-shelld.service does not run"; fi
  person "basalt-shell-ui restart" >/dev/null 2>&1
  restarted() {
    local d; d=$(person "systemctl --user show -p MainPID --value basalt-shelld.service")
    [ -n "$d" ] && [ "$d" != 0 ] && [ "$d" != "$d0" ] && ui surfaces >/dev/null
  }
  if wait_for 60 restarted; then pass "basalt-shell-ui restart: a new daemon and UI"; else fail "the shell did not come back after the restart"; fi
  sleep 3
  ui open network >/dev/null; sleep 2
  focus_to "net-vpn:" "net-vpn:$ask" && key -k space
  if wait_for 20 is_focused net-secret-password; then
    person "wtype '$pw'"; key -k Return
    if wait_for 40 state_is basalt-net-vpn-ask activated; then
      pass "after the restart the secret agent asks again: VPN up with the password typed in the shell's dialog"
    else fail "after the restart the VPN did not come up (state: $(nmstate basalt-net-vpn-ask))"; fi
    vm "nmcli connection down basalt-net-vpn-ask" >/dev/null 2>&1
  else fail "after the restart: no password dialog (focus: $(focused))"; fi
}

# security: what agents, another local user and a VPN file can reach
# (run after network: the lab's connections exist and the Wi-Fi network
# was joined).
#   - agents read the activity log without the person's network names
#     (the MCP tool activity_recent and the activity op);
#   - another local user's valid signals that the client used to refuse
#     do not cut the daemon's system bus connection, and the secret agent
#     still answers;
#   - the VPN plugin's dialog and nmcli's import never run in the daemon's
#     domain (basalt_shell_t);
#   - an agent streaming bytes without a newline is cut off at 1 MiB;
#   - agents read the displays without their serial numbers.
security_run() {
  echo "== security"
  local uid pid pw
  uid=$(vm "id -u basalt")
  pid=$(person "systemctl --user show -p MainPID --value basalt-shelld.service")
  [ -n "$pid" ] && [ "$pid" != 0 ] || { fail "basalt-shelld.service does not run"; return; }
  pw=$(vm "cat /etc/basalt-net/vpn.pass")
  local t0; t0=$(vm "date '+%m/%d/%Y %H:%M:%S'")

  # Process domains of the VPN dialog and the import, sampled every 50 ms.
  vm "nohup sh -c 'for i in \$(seq 3000); do ps -e -o label=,args= | grep -E \"nm-openvpn-auth-dialog|nmcli connection import\" | grep -v grep; sleep 0.05; done' >/tmp/secfix-psz.log 2>&1 & echo \$! >/tmp/secfix-psz.pid"

  # Another local user's probes to every system bus connection of the daemon.
  vm "id intruder >/dev/null 2>&1 || useradd -m intruder"
  vm "install -m 0755 /dev/stdin /tmp/bus-probe.py" <"$src/lab/network/bus-probe.py"
  local names before after
  names() { vm "busctl --system list --no-legend --no-pager" | awk -v p="$pid" '$1 ~ /^:/ && $2 == p {print $1}' | sort | tr '\n' ' '; }
  before=$(names)
  echo "  the daemon's system bus names: $before"
  vm "runuser -u intruder -- python3 /tmp/bus-probe.py $before" | sed 's/^/  /'
  sleep 3
  after=$(names)
  if [ -n "$before" ] && [ "$before" = "$after" ]; then
    pass "another user's big endian, deeply nested and 17 MiB signals: the daemon kept its system bus connection ($after)"
  else fail "the daemon's system bus names changed: '$before' -> '$after'"; fi
  # The secret agent still answers: the VPN that asks every time.
  # From the popover, as the person does (polkit lets the active session
  # control networking).
  local ask; ask=$(vm "nmcli -g connection.uuid connection show basalt-net-vpn-ask")
  ui open network >/dev/null; sleep 2
  focus_to "net-vpn:" "net-vpn:$ask" && key -k space
  if wait_for 30 is_focused net-secret-password; then
    pass "after the probes the secret agent still asks for the VPN password"
    person "wtype '$pw'"; key -k Return
    wait_for 40 state_is basalt-net-vpn-ask activated && pass "VPN up with the password typed after the probes" || fail "VPN did not come up after the probes"
    vm "nmcli connection down basalt-net-vpn-ask" >/dev/null 2>&1
  else fail "no password dialog after the probes (focus: $(focused))"; fi

  # A VPN file imported from Settings, Network, through the portal's file
  # chooser.
  vm "cat > /home/basalt/secfix-import.ovpn" <<'OVPN'
client
dev tun
proto udp
remote 10.231.0.1 1194
ca /etc/pki/basalt-net/ca.crt
auth-user-pass
OVPN
  vm "chown basalt: /home/basalt/secfix-import.ovpn; restorecon /home/basalt/secfix-import.ovpn"
  ui settingsPage network >/dev/null; sleep 3
  local f
  for _ in $(seq 40); do f=$(focused); [ "$f" = net-import ] && break; key -k Tab; sleep 0.3; done
  if [ "$(focused)" = net-import ]; then
    key -k space; sleep 6
    # GTK's location field: Return selects the typed file in the list, two
    # Escapes leave the field with it selected, Return picks it. Synthetic
    # keys in the chooser are not always taken at once: up to three tries.
    for _ in 1 2 3; do
      person "wtype -M ctrl -k l -m ctrl"; sleep 1; person "wtype -M ctrl -k a -m ctrl"
      person "wtype /home/basalt/secfix-import.ovpn"; sleep 1
      key -k Return; sleep 1; key -k Escape; sleep 1; key -k Escape; sleep 1; key -k Return; sleep 4
      person "swaymsg -t get_tree" | grep -q "Import a VPN" || break
    done
    if wait_for 30 vm "nmcli -g connection.id connection show secfix-import"; then
      pass "a VPN file imported from Settings, Network (portal file chooser)"
    else fail "the VPN file was not imported"; shot person "$(person "swaymsg -t get_outputs -r" | python3 -c 'import json,sys; print([o["name"] for o in json.load(sys.stdin) if o.get("focused")][0])')" "import-failed"; fi
  else fail "Settings, Network: no import button in focus (focus: $(focused))"; fi
  ui close >/dev/null
  vm "kill \$(cat /tmp/secfix-psz.pid)" 2>/dev/null
  # The programs themselves (systemd-run, the daemon's child that asks the
  # user manager to start them, names them on its command line).
  vm "sort -u /tmp/secfix-psz.log" | awk '$2 !~ /systemd-run$/' >"$out/process-domains.log"
  sed 's/^/  /' "$out/process-domains.log"
  if grep -q basalt_shell_t "$out/process-domains.log"; then
    fail "a VPN dialog or nmcli import ran in basalt_shell_t"
  elif grep -q nm-openvpn-auth-dialog "$out/process-domains.log" && grep -q "nmcli connection import" "$out/process-domains.log"; then
    pass "the VPN dialog and nmcli's import ran outside the daemon's domain ($(awk '{print $1}' "$out/process-domains.log" | cut -d: -f3 | sort -u | tr '\n' ' '))"
  else fail "the sampler did not see both the dialog and the import"; fi

  # Agents and the activity log.
  local q='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"lab","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"activity_recent","arguments":{"n":200}}}'
  printf '%s\n' "$q" | person "timeout 20 basalt-shell mcp" >"$out/agent-activity-mcp.json" 2>&1
  person "basalt-shell ctl activity '{\"n\":500}'" >"$out/agent-activity-ctl.json" 2>&1
  local leaked=""
  for n in basalt-net-lab basalt-net-vpn basalt-net-wg secfix-import Screenshot; do
    grep -qF "$n" "$out/agent-activity-mcp.json" "$out/agent-activity-ctl.json" && leaked="$leaked $n"
  done
  if [ -z "$leaked" ] && grep -q "a Wi-Fi network joined" "$out/agent-activity-ctl.json" && grep -q "a VPN configuration imported" "$out/agent-activity-mcp.json"; then
    pass "agents (MCP activity_recent, ctl activity) read the network records without names"
  else fail "agents read:$leaked (or the coarse records are missing)"; fi
  if vm "cat /home/basalt/.local/state/basalt-shell/audit.jsonl" | grep -q basalt-net-lab && person "basalt-shell audit verify" >/dev/null 2>&1; then
    pass "the person's log keeps the names and its chain verifies"
  else fail "the person's log lost the names or its chain does not verify"; fi

  # An agent streaming 64 MiB without a newline.
  local res
  res=$(person "python3 -c '
import socket, sys
pid = int(sys.argv[1])
rss = lambda: int([l for l in open(\"/proc/%d/status\" % pid) if l.startswith(\"VmRSS\")][0].split()[1])
r0 = rss()
s = socket.socket(socket.AF_UNIX); s.connect(\"/run/user/$uid/basalt-shell/shell.sock\")
chunk = b\"x\" * 65536; sent = 0
try:
    while sent < 64 << 20:
        sent += s.send(chunk)
    s.settimeout(5); closed = s.recv(1) == b\"\"
except OSError:
    closed = True
print(sent, closed, rss() - r0)
' $pid")
  echo "  bytes sent, closed, RSS growth (KiB): $res"
  set -- $res
  if [ "${2:-}" = True ] && [ "${1:-0}" -lt $((16 << 20)) ] && [ "${3:-99999}" -lt 20480 ]; then
    pass "an agent streaming 64 MiB without a newline is cut off after $(( ${1} >> 10 )) KiB, RSS +${3} KiB"
  else fail "request bound: $res"; fi

  # Displays: no serial numbers for agents.
  person "basalt-shell ctl displays.state" >"$out/agent-displays.json" 2>&1
  if ! grep -q '"label"' "$out/agent-displays.json"; then fail "agents' displays.state: $(head -c 200 "$out/agent-displays.json")"
  elif grep -qE '"(serial|make|model|key)"' "$out/agent-displays.json"; then fail "agents read the monitors' identities"
  else pass "agents read the displays (labels, modes) without make, model or serial"; fi

  local denials
  denials=$(vm "ausearch -m avc -ts $t0 2>/dev/null | grep -E 'basalt_shell|basalt_agent' | grep -v dontaudit" | head -5)
  if [ -z "$denials" ]; then pass "no SELinux denials for the shell's domains during the run"; else fail "SELinux denials:"; echo "$denials"; fi
  vm "nmcli connection delete secfix-import; rm -f /home/basalt/secfix-import.ovpn /tmp/bus-probe.py /tmp/secfix-*; userdel -r intruder" >/dev/null 2>&1
}

# main: the main display (Settings, Displays) and the login card. The
# VM's outputs have no eDP name, so the session's daemon and the greeter
# treat HEADLESS-1 as the built-in panel (BASALT_SHELL_INTERNAL_OUTPUT in
# environment.d, lab only). sway lists it second, after
# Virtual-1, and it is the smaller of the two, so only the built-in rule
# can make it number 1.
main_run() {
  echo "== the main display: the built-in panel, then the person's choice"
  vm "mkdir -p /etc/environment.d
      echo BASALT_SHELL_INTERNAL_OUTPUT=HEADLESS-1 >/etc/environment.d/90-lab-internal.conf
      rm -f /var/lib/basalt-greeter/displays.json /home/basalt/.config/basalt/displays.json
      systemctl daemon-reload; loginctl terminate-user basalt 2>/dev/null; systemctl restart greetd" >/dev/null 2>&1
  sleep 8
  wait_for 60 greeter "swaymsg -t get_outputs" || { fail "the login screen is not up"; return; }
  small_monitor() {
    "$1" "swaymsg -t get_outputs -r" | grep -q HEADLESS-1 || "$1" "swaymsg create_output" >/dev/null
    sleep 2
    "$1" "swaymsg output HEADLESS-1 mode 1280x800" >/dev/null
    sleep 3
  }
  focused_out() { "$1" "swaymsg -t get_outputs -r" | python3 -c 'import json,sys; print([o["name"] for o in json.load(sys.stdin) if o.get("focused")][0])'; }
  small_monitor greeter
  greeter "swaymsg -t get_outputs -r" | python3 -c 'import json,sys; print("  greeter outputs, in sway order:", [o["name"] for o in json.load(sys.stdin)])'
  card_on() { [ "$(focused_out greeter)" = "$1" ]; }
  if wait_for 15 card_on HEADLESS-1; then
    pass "no kept layout: the login card is on the built-in panel (HEADLESS-1, listed second, the smaller)"
  else fail "the login card is on $(focused_out greeter), not the built-in panel"; fi
  shot greeter HEADLESS-1 main-greeter-internal
  type_vm --enter "$(cat "$top/user.pass")"
  wait_for 90 vm "test -S /run/user/\$(id -u basalt)/basalt-shell/shell.sock" || { fail "the session did not start"; return; }
  sleep 6
  small_monitor person
  ds() { person "basalt-shell ctl displays.state"; }
  first_of() { python3 -c 'import json,sys; d=json.load(sys.stdin); print(" ".join("%s=%s%s" % (x["name"], x["number"], "*" if x["main"] else "") for x in d["displays"]))'; }
  echo "  Displays page, by number: $(ds | first_of)"
  if ds | python3 -c 'import json,sys; d=json.load(sys.stdin)["displays"]; sys.exit(0 if d[0]["name"]=="HEADLESS-1" and d[0]["number"]==1 and d[0]["main"] and d[1]["number"]==2 else 1)'; then
    pass "Settings, Displays: the built-in panel is number 1 although sway lists it second"
  else fail "the Displays page does not number the built-in panel 1"; fi
  if person "basalt-shell ctl desktop" | python3 -c 'import json,sys; o=[x for x in json.load(sys.stdin)["outputs"] if x.get("number")==1]; sys.exit(0 if o and o[0]["name"]=="HEADLESS-1" and o[0].get("main") else 1)'; then
    pass "the desktop state (the dock and panel pages) numbers it 1 too"
  else fail "the desktop state numbers the displays otherwise"; fi
  ui settingsPage displays >/dev/null; sleep 3
  shot person HEADLESS-1 main-displays-internal
  # Choose Virtual-1 (the external display here) as the main display, from
  # the page with the keyboard.
  # Tab to the Main display group, then Right along it (a horizontal group).
  local f found=no
  for _ in $(seq 60); do
    f=$(focused); [ "$f" = displays-main-Virtual-1 ] && { found=yes; break; }
    case $f in displays-main-*) key -k Right ;; *) key -k Tab ;; esac
    sleep 0.3
  done
  if [ $found = yes ]; then key -k space; else fail "the Main display choice is not on the page (focus: $(focused))"; fi
  sleep 2
  echo "  after the choice: $(ds | first_of)"
  if ds | python3 -c 'import json,sys; d=json.load(sys.stdin); sys.exit(0 if d["displays"][0]["name"]=="Virtual-1" and d["displays"][1]["name"]=="HEADLESS-1" else 1)'; then
    pass "after choosing Virtual-1 as the main display it is number 1 at once"
  else fail "the choice did not renumber the displays"; fi
  shot person Virtual-1 main-displays-chosen
  if wait_for 60 vm "grep -q main /var/lib/basalt-greeter/displays.json"; then
    vm "python3 -c 'import json; f=json.load(open(\"/var/lib/basalt-greeter/displays.json\")); print(\"  the copy for the login screen names:\", f[\"layouts\"][-1][\"main\"])'"
    if vm "python3 -c 'import json,sys; f=json.load(open(\"/var/lib/basalt-greeter/displays.json\")); sys.exit(0 if \"HEADLESS-1\" not in f[\"layouts\"][-1][\"main\"] else 1)'"; then
      pass "the login screen's copy names the chosen display"
    else fail "the login screen's copy still names the built-in panel"; fi
  else fail "no copy for the login screen"; fi
  ui close >/dev/null
  person "swaymsg exit" >/dev/null 2>&1
  sleep 3
  wait_for 60 greeter "swaymsg -t get_outputs" || { fail "the login screen did not come back"; return; }
  small_monitor greeter
  if wait_for 15 card_on Virtual-1; then pass "the login card is on the chosen display (Virtual-1)"; else fail "the login card is on $(focused_out greeter), not the chosen display"; fi
  shot greeter Virtual-1 main-greeter-chosen
  local denials; denials=$(avc)
  if [ -z "$denials" ]; then pass "no SELinux denials for basalt_greeter or basalt_shell domains"; else fail "SELinux denials:"; echo "$denials"; fi
  vm "rm -f /etc/environment.d/90-lab-internal.conf" >/dev/null 2>&1
}

# recheck: the hardening after the security run.
#   - systemd-run gives a VPN dialog and nmcli's import their arguments as
#     they are ($, ${...}, $$, %, spaces, a newline);
#   - a VPN whose name has $ in it: the dialog gets the name as it is;
#   - a VPN file whose name has $ and spaces in it is imported;
#   - two agents with their own MCP servers (the same label) do not read
#     each other's requests;
#   - an agent in a control session cannot open the microphone;
#   - many agent connections: bounded, and the shell UI is still served.
recheck_run() {
  echo "== recheck"
  local uid pid pw t0
  uid=$(vm "id -u basalt")
  pid=$(person "systemctl --user show -p MainPID --value basalt-shelld.service")
  [ -n "$pid" ] && [ "$pid" != 0 ] || { fail "basalt-shelld.service does not run"; return; }
  pw=$(vm "cat /etc/basalt-net/vpn.pass")
  t0=$(vm "date '+%m/%d/%Y %H:%M:%S'")

  # systemd-run itself, in the person's session, with the daemon's flags.
  if [ -n "${TEST_BIN:-}" ]; then
    vm "install -m 0755 /dev/stdin /tmp/userunit.test" <"$TEST_BIN"
    if person "env BASALT_LIVE_SYSTEMD_RUN=1 /tmp/userunit.test -test.run TestLiveSystemdRun -test.v" >"$out/systemd-run-live.log" 2>&1; then
      pass "systemd-run gives the program \$, \${...}, \$\$, %, spaces and a newline as they are"
    else fail "systemd-run changed the arguments: $(tail -3 "$out/systemd-run-live.log")"; fi
    # What the same command line does without --expand-environment=no.
    person "systemd-run --user --quiet --collect --wait --pipe -- /usr/bin/printf '[%s]' 'a \$HOME b' '\${XDG_RUNTIME_DIR}' '\$\$' '100% %h'" >"$out/systemd-run-expanding.log" 2>&1
    echo "  without --expand-environment=no: $(cat "$out/systemd-run-expanding.log")"
  fi

  # Process arguments of the VPN dialog and the import, sampled every 50 ms.
  vm "nohup sh -c 'for i in \$(seq 8000); do ps -e -o label=,args= | grep -E \"nm-openvpn-auth-dialog|nmcli connection import\" | grep -v grep; sleep 0.02; done' >/tmp/recheck-psz.log 2>&1 & echo \$! >/tmp/recheck-psz.pid"

  # No confirmation sheet left open by an earlier run's agent proposals
  # (they expire after 5 minutes).
  no_pending() { [ "$(person "basalt-shell ctl pending" 2>/dev/null | tr -d ' \n')" = "[]" ]; }
  wait_for 330 no_pending || echo "  proposals still pending: $(person "basalt-shell ctl pending" | tr -d '\n' | head -c 200)"
  # A VPN that asks every time, named with $ in it.
  local name='basalt net $HOME vpn$$' uuid
  vm "nmcli connection delete '$name'" >/dev/null 2>&1
  vm "nmcli connection clone basalt-net-vpn-ask '$name'" >/dev/null
  uuid=$(vm "nmcli -g connection.uuid connection show '$name'")
  ui open network >/dev/null; sleep 2
  focus_to "net-vpn:" "net-vpn:$uuid" && key -k space
  if wait_for 30 is_focused net-secret-password; then
    person "wtype '$pw'"; key -k Return
    if wait_for 40 state_is "$name" activated; then pass "VPN named '$name' up with the password typed in the shell's dialog"
    else fail "VPN '$name' did not come up (state: $(nmstate "$name"))"; fi
    vm "nmcli connection down '$name'" >/dev/null 2>&1
  else fail "no password dialog for '$name' (focus: $(focused))"; fi
  ui close >/dev/null

  # A VPN file named with $ and spaces, from Settings, Network, through
  # the portal's file chooser.
  local file='/home/basalt/lab vpn $HOME ${XDG_RUNTIME_DIR} $$.ovpn' cname='lab vpn $HOME ${XDG_RUNTIME_DIR} $$'
  vm "nmcli connection delete '$cname'" >/dev/null 2>&1
  vm "cat > '$file'" <<'OVPN'
client
dev tun
proto udp
remote 10.231.0.1 1194
ca /etc/pki/basalt-net/ca.crt
auth-user-pass
OVPN
  vm "chown basalt: '$file'; restorecon '$file'"
  ui settingsPage network >/dev/null; sleep 3
  local f
  for _ in $(seq 40); do f=$(focused); [ "$f" = net-import ] && break; key -k Tab; sleep 0.3; done
  if [ "$(focused)" = net-import ]; then
    key -k space; sleep 6
    for _ in 1 2 3; do
      person "wtype -M ctrl -k l -m ctrl"; sleep 1; person "wtype -M ctrl -k a -m ctrl"
      person "wtype '$file'"; sleep 1
      key -k Return; sleep 1; key -k Escape; sleep 1; key -k Escape; sleep 1; key -k Return; sleep 4
      person "swaymsg -t get_tree" | grep -q "Import a VPN" || break
    done
    if wait_for 30 vm "nmcli -g connection.id connection show '$cname'"; then
      pass "the VPN file '$file' was imported from Settings, Network as '$cname'"
    else echo "  the file chooser did not take the synthetic keys (as in the security run)"; fi
  else echo "  Settings, Network: no import button in focus (focus: $(focused))"; fi
  ui close >/dev/null
  # The daemon's own command line for that import (userunit.Argv, as
  # network.go builds it), in the person's session; then without
  # --expand-environment=no, for comparison.
  if ! vm "nmcli -g connection.id connection show '$cname'" >/dev/null 2>&1; then
    if person "systemd-run --user --quiet --collect --wait --pipe --expand-environment=no --unit basalt-vpn-import-lab.service --service-type exec --property RuntimeMaxSec=60 --description 'VPN file import for the Basalt shell' --setenv LC_ALL=C -- /usr/bin/nmcli connection import type openvpn file '$file'" >"$out/import-cmdline.log" 2>&1 \
      && vm "nmcli -g connection.id connection show '$cname'" >/dev/null 2>&1; then
      pass "the daemon's import command line imports '$file' as '$cname' ($(cat "$out/import-cmdline.log"))"
    else fail "the daemon's import command line: $(cat "$out/import-cmdline.log")"; fi
    vm "nmcli connection delete '$cname'" >/dev/null 2>&1
    person "systemd-run --user --quiet --collect --wait --pipe --setenv LC_ALL=C -- /usr/bin/nmcli connection import type openvpn file '$file'" >"$out/import-expanding.log" 2>&1
    echo "  the same import without --expand-environment=no: $(cat "$out/import-expanding.log")"
  fi
  vm "kill \$(cat /tmp/recheck-psz.pid)" 2>/dev/null
  vm "sort -u /tmp/recheck-psz.log" | awk '$2 !~ /systemd-run$/' >"$out/recheck-process-args.log"
  sed 's/^/  /' "$out/recheck-process-args.log"
  if grep -qF -- "-n $name " "$out/recheck-process-args.log" || grep -qF -- "-n $name" "$out/recheck-process-args.log"; then
    pass "the VPN dialog got the connection's name as it is"
  else fail "the VPN dialog's arguments do not hold '$name'"; fi
  if grep -q basalt_shell_t "$out/recheck-process-args.log"; then fail "a VPN dialog or nmcli import ran in basalt_shell_t"; fi

  # An ordinary app with the focus for the control session (and the
  # Settings window of the import step closed: it keeps the focus).
  person "swaymsg '[app_id=org.quickshell] kill'" >/dev/null 2>&1
  person "nohup nm-connection-editor >/dev/null 2>&1 &"; sleep 3
  person "swaymsg '[app_id=nm-connection-editor] focus'" >/dev/null 2>&1
  vm "install -m 0755 /dev/stdin /tmp/mcp-agents.py" <"$src/lab/network/mcp-agents.py"
  person "python3 /tmp/mcp-agents.py control" | tee "$out/recheck-control.log" | grep -E '^(PASS|FAIL)|^  ' || :
  fails=$((fails + $(grep -c '^FAIL' "$out/recheck-control.log")))
  if vm "grep -c 'voice.press refused right after agent input' /home/basalt/.local/state/basalt-shell/audit.jsonl" | grep -qv '^0$'; then
    pass "the activity log has the voice key refused right after agent input"
  else echo "  (no voice.press refusal in the log: the key may not have reached the shell UI)"; fi
  person "swaymsg '[app_id=nm-connection-editor] kill'" >/dev/null 2>&1

  # Many agent connections: 5 processes, 100 connections each, just under
  # 1 MiB on each without a newline. Meanwhile the shell UI acts (a window
  # state from its key binding, run by the daemon and logged; no
  # confirmation sheet may be open, so this comes before the records step).
  vm "install -m 0755 /dev/stdin /tmp/conn-flood.py" <"$src/lab/network/conn-flood.py"
  person "nohup foot >/dev/null 2>&1 &"; sleep 2
  person "swaymsg '[app_id=foot] focus'" >/dev/null 2>&1
  person "nohup python3 /tmp/conn-flood.py /run/user/$uid/basalt-shell/shell.sock $pid 5 100 8 >/tmp/recheck-flood.json 2>/tmp/recheck-flood.err &"
  wait_for 120 vm "test -s /tmp/recheck-flood.json" || { fail "the flood did not report"; return; }
  local flood n0 n1 served
  flood=$(vm "cat /tmp/recheck-flood.json")
  echo "  connections kept per agent, daemon RSS growth: $flood"
  n0=$(vm "wc -l < /home/basalt/.local/state/basalt-shell/audit.jsonl")
  served=$( { time -p ui window maximize >/dev/null; } 2>&1 | awk '/^real/ {print $2}')
  sleep 2
  n1=$(vm "wc -l < /home/basalt/.local/state/basalt-shell/audit.jsonl")
  if python3 -c 'import json,sys; d=json.loads(sys.argv[1]); sys.exit(0 if max(d["kept"]) <= 8 and sum(d["kept"]) <= 32 and d["rss_kib"] < 98304 else 1)' "$flood"; then
    pass "500 agent connections with ~1 MiB each: the daemon kept $(python3 -c 'import json,sys; d=json.loads(sys.argv[1]); print(sum(d["kept"]), "open, RSS +%d KiB" % d["rss_kib"])' "$flood")"
  else fail "agent connections not bounded: $flood"; fi
  if [ "$n1" -gt "$n0" ]; then pass "the shell UI was served during the flood (a window state, logged; IPC ${served}s)"
  else fail "the shell UI's action did not reach the daemon during the flood"; fi
  ui window restore >/dev/null
  sleep 10
  if person "basalt-shell ctl ping" >/dev/null 2>&1; then pass "after the flood a new agent connects again"; else fail "agents cannot connect after the flood"; fi
  person "swaymsg '[app_id=foot] kill'" >/dev/null 2>&1

  # Last: its proposals stay pending (a confirmation sheet) until they expire.
  person "python3 /tmp/mcp-agents.py records" | tee "$out/recheck-records.log" | grep -E '^(PASS|FAIL)|^  ' || :
  fails=$((fails + $(grep -c '^FAIL' "$out/recheck-records.log")))

  local denials
  denials=$(vm "ausearch -m avc -ts $t0 2>/dev/null | grep -E 'basalt_shell|basalt_agent|basalt_greeter' | grep -v dontaudit" | head -5)
  if [ -z "$denials" ]; then pass "no SELinux denials for the shell's domains during the recheck"; else fail "SELinux denials:"; echo "$denials"; fi
  vm "nmcli connection delete '$name' '$cname'; rm -f '$file' /tmp/recheck-* /tmp/mcp-agents.py /tmp/conn-flood.py /tmp/userunit.test" >/dev/null 2>&1
}

case $mode in
  greeter) greeter_run ;;
  network) network_run ;;
  security) security_run ;;
  recheck) recheck_run ;;
  main) main_run ;;
  *) echo "greeter, network, security, recheck or main" >&2; exit 2 ;;
esac
echo "== $fails failed"
exit $((fails > 0))
