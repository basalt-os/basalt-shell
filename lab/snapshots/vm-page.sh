#!/bin/bash
# Settings, Snapshots on a real Basalt system (a lab VM on btrfs with
# snapper, the system assistant and this shell installed, the person's
# session running): the page driven by keyboard only (wtype), the shell's
# own sheet and polkit dialog answered the same way, screenshots with
# grim. Run as the person (an administrator) inside the session's VM:
#
#   PASS_FILE=FILE lab/snapshots/vm-page.sh list|create|delete|cleanup|rollback|rollback-decline|undo|readonly|keep|restart|measure OUTDIR
#
# FILE holds the person's password, for the administrator's password the
# apply asks (never printed). Each phase checks and prints what it saw;
# the rollback phases end in a restart through the power menu's own
# confirmation.
set -uo pipefail
phase=${1:?phase} out=${2:?outdir}
mkdir -p "$out"
export XDG_RUNTIME_DIR=/run/user/$(id -u) WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-wayland-1}
pass=0 fail=0
check() {
  local i
  for i in $(seq 1 "${3:-40}"); do
    if eval "$1"; then pass=$((pass + 1)); echo "ok    $2"; return 0; fi
    sleep 0.5
  done
  fail=$((fail + 1)); echo "FAIL  $2"
  return 1
}
ui() { basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
st() { basalt-settings ipc call settings "$@" 2>/dev/null; }
view() { st snapshotsView; }
focused() { local r; r=$(st focused); [ -z "$r" ] && r=$(ui focused); printf '%s' "$r"; }
k() { wtype -k "$1"; sleep 0.4; }
reach() { local i; for i in $(seq 1 200); do [[ $(focused) == "$1" ]] && return 0; k Tab; done; return 1; }
press() {
  if reach "$1"; then k Return; pass=$((pass + 1)); echo "ok    reached $1 by keyboard"
  else fail=$((fail + 1)); echo "FAIL  $1 not reached by keyboard (focused: $(focused))"; return 1; fi
}
shot() { sleep 1; grim "$out/vm-$1.png"; }
open_page() { st close >/dev/null; sleep 2; ui settingsPage snapshots >/dev/null; sleep 4; check '[[ "$(view)" == list* ]]' "the page shows the list" 60; }
wait_refreshed() { check '[[ "$(view)" == *"refreshing=no"* ]]' "the sizes and summaries are measured" 240; }
# The shell's sheet, then the administrator's password in the shell's
# polkit dialog.
confirm_and_authenticate() {
  check '[[ $(ui focused) == confirm-decline ]]' "the shell's sheet asks the person" 60 || return 1
  shot "sheet-$1"
  sleep 1
  # A long sheet: Confirm works once every step was seen. The list of
  # steps takes the keyboard (Shift+Tab) and End scrolls to the last one.
  local i
  for i in $(seq 1 6); do [[ $(ui focused) == confirm-steps ]] && break; wtype -M shift -k Tab -m shift; sleep 0.4; done
  [[ $(ui focused) == confirm-steps ]] && { k End; sleep 1; }
  for i in $(seq 1 8); do [[ $(ui focused) == confirm-allow ]] && break; k Tab; done
  check '[[ $(ui focused) == confirm-allow ]]' "the keyboard reaches Confirm" 10
  k Return
  check '[[ $(ui focused) == polkit-password ]]' "polkit asks for an administrator's password, in the shell's dialog" 60 || return 1
  shot "polkit-$1"
  wtype "$(cat "$PASS_FILE")"; sleep 0.3; k Return
}
entry_numbers() { basalt snapshots page --json --cached | jq -r "$1"; }

# Keep the session awake and the keyboard steady.
wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
trap 'kill $keeper 2>/dev/null' EXIT

case $phase in
list)
  open_page
  wait_refreshed
  echo "      the page: $(view)"
  shot list
  n=$(entry_numbers '[.entries[] | select(.post != null)][0].number')
  press "snapshots-details-$n"
  check "basalt snapshots changes $n --json --cached 2>/dev/null | jq -e '.snapshot == $n and .packages != null' >/dev/null" "the details of snapshot $n were measured by the assistant's unit" 120
  shot details
  press "snapshots-files-$n"
  # The file report is root's (paths of system files): the unit, from the
  # journal (a finished one-shot unit is unloaded at once).
  check "journalctl --since '-5min' -o cat --no-pager | grep -q 'Finished basalt-snapshots-report@files-$n.service'" "the changed files, on request (root's report)" 600
  sleep 2; shot files ;;
create)
  open_page
  before=$(entry_numbers '.entries | length')
  press snapshots-create
  reach snapshots-description
  wtype "Antes de testar o rollback"; sleep 0.5
  shot create
  k Return
  confirm_and_authenticate create
  check "[ \"\$(entry_numbers '.entries | length')\" -gt $before ]" "a snapshot taken by hand is listed" 120
  check "entry_numbers '[.entries[] | select(.kind == \"manual\" and .description == \"Antes de testar o rollback\")] | length' | grep -qx 1" "it is listed as taken by hand, with its description" 20
  sleep 2; shot created ;;
delete)
  open_page
  n=$(entry_numbers '[.entries[] | select(.keep == null or .keep == "newest") | select(.running != true and .default != true)][-1].number')
  press "snapshots-select-$n"
  press snapshots-delete-selected
  shot delete
  press snapshots-delete-confirm
  confirm_and_authenticate delete
  check "! ls /.snapshots/$n >/dev/null 2>&1 && [ \"\$(entry_numbers '[.entries[].number] | index($n)')\" = null ]" "snapshot $n is gone" 120 ;;
cleanup)
  open_page
  press snapshots-cleanup
  shot cleanup
  plan=$(entry_numbers '.cleanup.snapshots | join(",")')
  echo "      the preview: $plan"
  if [ -n "$plan" ]; then
    press snapshots-cleanup-confirm
    confirm_and_authenticate cleanup
    check "[ -z \"\$(entry_numbers '.cleanup.snapshots | join(\",\")')\" ]" "the cleanup deleted the preview's snapshots" 120
  fi ;;
rollback | undo)
  open_page
  if [ "$phase" = rollback ]; then
    # The state before the newest software change that is not the system
    # under test itself (make one first: dnf install tree).
    n=$(entry_numbers '[.entries[] | select(.kind == "packages" and .post != null and (.description | test("basalt") | not))][0].number')
  else
    # The state kept by the last rollback (the system as it was).
    n=$(entry_numbers '[.entries[] | select(.kind == "rollback" and .important == true)][0].number')
  fi
  echo "$n" >"$out/$phase.target"
  press "snapshots-rollback-$n"
  shot "$phase-card"
  press snapshots-rollback-confirm
  confirm_and_authenticate "$phase"
  check '[[ "$(view)" == *"pending=yes"* ]]' "the page says a rollback waits for the restart" 120
  check 'sudo -S -p "" dnf -q -y $(rpm -q tree >/dev/null && echo remove || echo install) tree <"$PASS_FILE" 2>&1 | grep -q "rollback waits for the restart"' "dnf refuses a package change while it waits" 3
  shot "$phase-pending" ;;
rollback-decline)
  # The rollback's sheet lists the packages it changes; Decline (Return
  # on the focused button) changes nothing.
  open_page
  n=$(entry_numbers '[.entries[] | select(.kind == "packages" and .post != null)][0].number')
  press "snapshots-rollback-$n"
  press snapshots-rollback-confirm
  check '[[ $(ui focused) == confirm-decline ]]' "the shell's sheet asks the person" 120
  sleep 2; shot sheet-rollback-packages
  k Return
  check '[[ "$(view)" == *"pending=no"* ]]' "declined: no rollback waits" 60 ;;
readonly)
  # Started read-only from the boot menu: the page says where you are,
  # offers only keeping this state.
  open_page
  check '[[ "$(view)" == *"readonly=$(tr " " "\n" </proc/cmdline | sed -n "s/^basalt.snapshot=//p")"* ]]' "the page says this start uses a snapshot from the boot menu" 60
  echo "      the page: $(view)"
  shot readonly ;;
keep)
  open_page
  press snapshots-keep-booted
  check '[[ $(ui focused) == confirm-decline ]]' "the shell's sheet asks the person" 60
  shot sheet-keep
  sleep 1; k Right; k Return
  check '[[ $(ui focused) == polkit-password ]]' "polkit asks for an administrator's password, in the shell's dialog" 60
  shot polkit-keep
  wtype "$(cat "$PASS_FILE")"; sleep 0.3; k Return
  sleep 15; shot kept ;;
measure)
  # Without quotas: the free space, then Measure space (one bounded run
  # of the assistant's space report).
  open_page
  check '[[ "$(view)" == *"free=yes"* ]]' "the page shows the free space" 60
  press snapshots-measure
  check '[[ "$(view)" == *"measured=yes"* ]]' "Measure space measured the kept snapshots" 1200
  shot measured ;;
restart)
  open_page
  press snapshots-restart
  check '[[ $(ui surfaces) == *power* ]]' "Restart now opens the power menu's restart confirmation" 20
  shot restart-confirm
  press power-confirm ;;
esac
echo "passed $pass, failed $fail"
[ "$fail" = 0 ]
