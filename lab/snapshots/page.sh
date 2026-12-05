#!/bin/bash
# Settings, Snapshots in every state, without a VM: inside the dev
# container (scripts/dev/Containerfile) a headless session runs this
# checkout with a stand-in for the system assistant's command line
# (basalt) that answers each scenario's page report and stores proposals,
# and a stand-in systemctl for the report and apply units. The page is
# driven by keyboard only (wtype through the compositor), checked by what
# it shows (ipc snapshotsView) and which control holds the keyboard, and
# captured. Run by lab/snapshots/page-run.sh.
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg
export PATH=/tmp/fakebin:/tmp/stage/usr/bin:$PATH BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
# The headless session's daemon (basalt-shell ctl, an agent).
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
pass=0 fail=0
check() {
  local i
  for i in $(seq 1 "${3:-40}"); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return 0; fi
    sleep 0.25
  done
  fail=$((fail + 1)); echo "FAIL  $2"
  return 1
}
ui() { WAYLAND_DISPLAY=wayland-1 basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
st() { WAYLAND_DISPLAY=wayland-1 basalt-settings ipc call settings "$@" 2>/dev/null; }
view() { st snapshotsView; }
# The control that holds the keyboard: Settings first, then the shell.
focused() {
  local r
  r=$(st focused)
  [ -z "$r" ] && r=$(ui focused)
  printf '%s' "$r"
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
    WAYLAND_DISPLAY=wayland-1 wtype "${args[@]}"
    sleep 0.35
  done
}
# reach KEY [KEY]: Tab (or the given key) until control KEY holds the
# keyboard, at most 60 times.
reach() {
  local i
  for i in $(seq 1 60); do
    [[ $(focused) == "$1" ]] && return 0
    k "${2:-Tab}"
  done
  return 1
}
press() {
  if reach "$1"; then k Return; pass=$((pass + 1)); echo "ok    reached $1 by keyboard"
  else fail=$((fail + 1)); echo "FAIL  $1 not reached by keyboard (focused: $(focused))"; return 1; fi
}
shot() { sleep 0.8; WAYLAND_DISPLAY=wayland-1 grim "/out/snapshots-$1.png"; }
scenario() { cp "/tmp/snap/$1.json" /tmp/snap/current.json; }
open_page() { ui close >/dev/null; ui settingsPage appearance >/dev/null; sleep 1; ui settingsPage snapshots >/dev/null; sleep 1.5; }
# The shell's confirmation sheet (Settings asked for it): Right to
# Confirm, Return.
confirm_sheet() {
  local i
  for i in $(seq 1 40); do [[ $(ui focused) == confirm-decline ]] && break; sleep 0.25; done
  check '[[ $(ui focused) == confirm-decline ]]' "the shell's sheet opens, focused on Decline" 4
  shot "sheet-$1"
  sleep 0.8   # the sheet's buttons take no input for a moment
  k Right
  check '[[ $(ui focused) == confirm-allow ]]' "Right moves to Confirm" 8
  k Return
}

# The page reports, as basalt snapshots page --json --cached gives them.
mkdir -p /tmp/snap && : >/tmp/snap/proposals
now=$(date -u +%s)
ts() { date -u -d "@$((now - $1))" +%Y-%m-%dT%H:%M:%SZ; }
cat >/tmp/snap/base.json <<JSON
{"version":1,"time":"$(ts 60)","available":true,"running_number":0,"default_number":0,"rollback_pending":false,"busy":false,"fresh":true,"cached":true,"keep_newest":5,
 "space":{"state":"measured","total_bytes":2350000000},
 "cleanup":{"snapshots":[2,3,4,5],"entries":2,"frees_bytes":900000000},
 "entries":[
  {"number":20,"numbers":[20],"time":"$(ts 3600)","kind":"manual","description":"before trying a new desktop","exclusive_bytes":1200000,"keep":"newest"},
  {"number":18,"post":19,"numbers":[18,19],"time":"$(ts 7200)","end":"$(ts 7100)","kind":"packages","description":"dnf5 install -y gimp","exclusive_bytes":310000000,"keep":"newest",
   "summary":{"installed":14,"updated":0,"removed":0,"names":["gimp","babl","gegl04","libmypaint","poppler-glib","libwmf-lite"]}},
  {"number":16,"post":17,"numbers":[16,17],"time":"$(ts 86400)","end":"$(ts 86300)","kind":"assistant","description":"basalt apply p-1a2b3c","proposal":"p-1a2b3c","exclusive_bytes":640000000,"keep":"undo",
   "summary":{"installed":0,"updated":212,"removed":1,"names":["kernel","systemd","mesa-dri-drivers"]}},
  {"number":10,"post":11,"numbers":[10,11],"time":"$(ts 172800)","kind":"packages","description":"dnf5 remove -y libreoffice-core","exclusive_bytes":290000000,"keep":"newest",
   "summary":{"installed":0,"updated":0,"removed":41,"names":["libreoffice-core","libreoffice-writer"]}},
  {"number":6,"post":7,"numbers":[6,7],"time":"$(ts 259200)","kind":"packages","description":"dnf5 upgrade","exclusive_bytes":10000000,"keep":"newest",
   "summary":{"installed":1,"updated":8,"removed":0,"names":["firefox"]}},
  {"number":4,"post":5,"numbers":[4,5],"time":"$(ts 345600)","kind":"packages","description":"dnf5 install -y htop","exclusive_bytes":300000000,"summary":{"installed":1,"updated":0,"removed":0,"names":["htop"]}},
  {"number":2,"post":3,"numbers":[2,3],"time":"$(ts 432000)","kind":"packages","description":"dnf5 upgrade","exclusive_bytes":600000000,"summary":{"installed":3,"updated":120,"removed":2,"names":["glibc"]}},
  {"number":1,"numbers":[1],"time":"$(ts 518400)","kind":"initial","description":"initial state","important":true,"exclusive_bytes":4000000,"keep":"initial"}
 ]}
JSON
mk() { jq -c "$2" /tmp/snap/base.json >"/tmp/snap/$1.json"; }
mk list '.'
mk quota-off '.space={state:"quota_off",total_bytes:0} | .cleanup.frees_bytes=-1 | .entries|=map(.exclusive_bytes=-1)'
mk busy '.busy=true | .entries[0].keep="running-transaction" | .entries[0].unfinished=true'
mk pending '.rollback_pending=true | .default_number=21 | .entries=[{"number":21,"numbers":[21],"time":"'"$(ts 30)"'","kind":"rollback","description":"writable copy of #18","default":true,"exclusive_bytes":0,"keep":"default"}] + .entries'
mk booted '.booted_number=18 | .entries[1].booted=true | .entries[1].keep="booted"'
mk no-btrfs '{version:1,available:false,reason:"no_btrfs",detail:"the root file system is ext4, not btrfs",entries:[],space:{state:"unknown"},cleanup:{snapshots:[],frees_bytes:-1}}'
mk no-snapper '{version:1,available:false,reason:"no_snapper",detail:"snapper has no configuration for the root",entries:[],space:{state:"unknown"},cleanup:{snapshots:[],frees_bytes:-1}}'
# After the changes the lab applies.
mk after-create '.entries=[{"number":22,"numbers":[22],"time":"'"$(ts 5)"'","kind":"manual","description":"lab snapshot","exclusive_bytes":0,"keep":"newest"}] + .entries'
mk after-delete '.entries|=map(select(.number != 10))'
mk after-cleanup '.entries|=map(select(.number != 2 and .number != 4)) | .cleanup={snapshots:[],entries:0,frees_bytes:0}'
echo '{}' >/tmp/snap/old-assistant.json

mkdir -p /tmp/fakebin
cat >/tmp/fakebin/basalt <<'EOF'
#!/bin/bash
# The system assistant's command line, as the Snapshots page uses it.
echo "$*" >>/tmp/fake-basalt.log
d=/tmp/snap
case "$*" in
  "snapshots page --json --cached")
    if grep -q '^{}$' $d/current.json; then echo 'basalt: unknown: basalt snapshots page'; exit 1; fi
    cat $d/current.json ;;
  "snapshots changes "*" --files --json --cached")
    n=$3; echo "{\"snapshot\":$n,\"files\":{\"total\":812,\"cap\":500,\"lines\":[\"c..... /etc/dnf/dnf.conf\",\"+..... /usr/bin/gimp\",\"-..... /usr/lib64/libfoo.so.1\"]}}" ;;
  "snapshots changes "*" --json --cached")
    n=$3; echo "{\"snapshot\":$n,\"packages\":{\"added\":[\"gimp.x86_64 0:3.0.4-1.fc44\"],\"removed\":[],\"changed\":[\"firefox.x86_64: 0:146.0-1.fc44 -> 0:146.0.1-1.fc44\"],\"from_count\":1900,\"to_count\":1901}}" ;;
  "snapshots propose "*)
    op=$3; id=p-$(printf '%06x' $(( $(wc -l <$d/proposals 2>/dev/null || echo 0) + 0xa00001 )) | tail -c 6)
    echo "$id $op $4 $5" >>$d/proposals
    echo "{\"id\":\"$id\",\"title\":\"snapshots $op\",\"stored\":true,\"commands\":[]}" ;;
  "show p-"*" --json")
    id=$2; op=$(awk -v i="$id" '$1 == i {print $2}' $d/proposals)
    if [ -e "$d/applied-$id" ]; then
      echo "{\"id\":\"$id\",\"title\":\"snapshots $op\",\"status\":\"applied\",\"actions\":[{\"kind\":\"snapshot.$op\"}],\"result\":{\"ok\":true,\"time\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",\"checks\":[{\"what\":\"lab\",\"ok\":true}]}}"
    else
      echo "{\"id\":\"$id\",\"title\":\"snapshots $op\",\"status\":\"pending\",\"actions\":[{\"kind\":\"snapshot.$op\"}],\"evidence\":[\"lab evidence for $op\"]}"
    fi ;;
  "show p-"*)
    echo "Apply it: sudo basalt apply $2"; echo "  (without a prompt: sudo basalt apply $2 --yes --confirm 0a1b2c3d)" ;;
  pending*) echo '[]' ;;
  *) echo '{}' ;;
esac
EOF
cat >/tmp/fakebin/systemctl <<'EOF'
#!/bin/bash
# The report units ran at once; the apply unit records the proposal as
# applied and the page's next report shows the result.
echo "$*" >>/tmp/fake-systemctl.log
d=/tmp/snap
case "$1 $2" in
  "start --no-block")
    case "$3" in
      basalt-apply@*)
        id=${3#basalt-apply@}; id=${id%%_*}
        touch "$d/applied-$id"
        op=$(awk -v i="$id" '$1 == i {print $2}' $d/proposals)
        [ -e "$d/after-$op.json" ] && cp "$d/after-$op.json" $d/current.json
        [ "$op" = rollback ] && cp $d/pending.json $d/current.json ;;
    esac ;;
esac
# A unit is seen running once, then done (the shell waits for that).
case "$1" in
  is-active)
    if [ -e "$d/seen-$2" ]; then echo inactive; else touch "$d/seen-$2"; echo active; fi ;;
  start) rm -f "$d/seen-$3" ;;
esac
exit 0
EOF
chmod +x /tmp/fakebin/basalt /tmp/fakebin/systemctl
scenario list

bash /src/lab/keyboard/session.sh || exit 1
export WAYLAND_DISPLAY=wayland-1
check 'ui surfaces >/dev/null' "the session is up, with the stand-in assistant"
# A keyboard that stays for the whole run (wtype adds a virtual keyboard
# per call otherwise).
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
trap 'kill $keeper 2>/dev/null' EXIT

# want SCENARIO EXPECTED-VIEW-PREFIX DESCRIPTION
want() {
  scenario "$1"
  open_page
  check '[[ "$(view)" == '"'$2'"'* ]]' "$1: $3" 60
  echo "      the page: $(view)"
  shot "$1"
}
want list "list entries=8 space=measured pending=no busy=no cleanup=4" "the entries, sizes and cleanup plan"
want quota-off "list entries=8 space=quota_off" "quotas off: no sizes, said so"
want busy "list entries=8 space=measured pending=no busy=yes" "a transaction running: changes wait"
want pending "list entries=9 space=measured pending=yes" "a rollback waits for the restart: the banner"
want booted "list entries=8" "started from the boot menu: keep this state"
want no-btrfs "unavailable no_btrfs" "no btrfs: the page explains, no actions"
want no-snapper "unavailable no_snapper" "no snapper: the page explains, no actions"
want old-assistant "coming-soon" "an assistant without the page: said so, not an error"

echo "== Agents read counts and dates, never the person's words"
scenario list
agent=$(basalt-shell ctl snapshots.state 2>&1)
check 'jq -e ".count == 14 and .coarse == true and (has(\"entries\") | not)" <<<"$agent" >/dev/null && [[ $agent != *desktop* && $agent != *gimp* ]]' "snapshots.state as an agent: counts, dates and the total only ($(tr -d " \n" <<<"$agent"))" 1
out=$(basalt-shell ctl snapshots.propose '{"op":"delete","snapshots":[2,3]}' 2>&1)
check '[[ $out == *"only the shell UI or Settings"* ]] && ! grep -q "propose" /tmp/fake-basalt.log' "an agent cannot store a delete ($out)" 1

echo "== Details: the packages, then the files on request"
scenario list
open_page
press snapshots-details-18
check 'grep -q "snapshots changes 18 --json --cached" /tmp/fake-basalt.log' "the details read the packages of snapshot 18"
check 'grep -q "start --no-block basalt-snapshots-report@packages-18.service" /tmp/fake-systemctl.log' "through the assistant's unit for snapshot 18"
press snapshots-files-18
check 'grep -q "snapshots changes 18 --files --json --cached" /tmp/fake-basalt.log' "the files only when asked"
shot details
k Escape

echo "== Take a snapshot now"
open_page
press snapshots-create
check '[[ "$(view)" == *"mode=create"* ]]' "the description field opens"
reach snapshots-description >/dev/null
WAYLAND_DISPLAY=wayland-1 wtype "lab snapshot"; sleep 0.5
shot create
k Return
confirm_sheet create
check 'grep -q " create --description-hex 6c616220736e617073686f74" /tmp/snap/proposals' "the description reached the assistant as hexadecimal"
check '[[ "$(view)" == "list entries=9"*"mode=-"* ]]' "the new snapshot is listed" 60

echo "== Delete a selected entry"
scenario list
open_page
press snapshots-select-10
press snapshots-delete-selected
check '[[ "$(view)" == *"mode=delete"* ]]' "the delete card says what goes"
shot delete
press snapshots-delete-confirm
confirm_sheet delete
check 'grep -q " delete 10,11 " /tmp/snap/proposals' "both snapshots of the pair are proposed"
check '[[ "$(view)" == "list entries=7"* ]]' "the entry is gone" 60

echo "== Clean up: the preview, then the assistant's list"
scenario list
open_page
press snapshots-cleanup
check '[[ "$(view)" == *"mode=cleanup"* ]]' "the preview lists what goes and what it frees"
shot cleanup
press snapshots-cleanup-confirm
confirm_sheet cleanup
check 'grep -q " cleanup --expect 2,3,4,5" /tmp/snap/proposals' "the cleanup carries the list the preview showed"
check '[[ "$(view)" == "list entries=6"* ]]' "the cleaned entries are gone" 60

echo "== Roll back, then Restart now"
scenario list
open_page
press snapshots-rollback-18
check '[[ "$(view)" == *"mode=rollback"* ]]' "the rollback card explains what happens"
shot rollback
press snapshots-rollback-confirm
confirm_sheet rollback
check 'grep -q " rollback 18 " /tmp/snap/proposals' "the rollback to snapshot 18 is proposed"
check '[[ "$(view)" == *"pending=yes"* ]]' "the page says a rollback waits for the restart" 60
shot pending-after
press snapshots-restart
check '[[ $(ui surfaces) == *power* ]]' "Restart now opens the power menu's restart confirmation"
shot restart-confirm
k Escape
check '[[ $(ui surfaces) != *power* ]]' "Escape closes it: nothing restarts without the confirmation"

echo "== Declined on the sheet: nothing changes"
scenario list
open_page
press snapshots-select-6
press snapshots-delete-selected
press snapshots-delete-confirm
for i in $(seq 1 40); do [[ $(ui focused) == confirm-decline ]] && break; sleep 0.25; done
k Return
last=$(tail -1 /tmp/snap/proposals | cut -d" " -f1)
check '[[ "$(view)" == "list entries=8"* ]] && [ ! -e "/tmp/snap/applied-$last" ]' "declined: the proposal $last was not applied" 40

grep -q "snapshots page --json$\|snapshots refresh\|btrfs\|rpm" /tmp/fake-basalt.log && { fail=$((fail + 1)); echo "FAIL  the page asked for more than the cached reports"; } || { pass=$((pass + 1)); echo "ok    only cached reports and proposals were asked of the assistant"; }

echo
echo "passed $pass, failed $fail"
[ "$fail" = 0 ]
