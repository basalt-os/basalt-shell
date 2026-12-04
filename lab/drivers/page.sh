#!/bin/bash
# Settings, Additional drivers in every state, without the Secure Boot VM:
# inside the dev container (scripts/dev/Containerfile) a headless session
# runs this checkout with a stand-in for the system assistant's command
# line (basalt) that answers each scenario's report, and a stand-in
# systemctl for the report's refresh unit. Each scenario opens the page,
# reads what it shows (ipc driversView) and captures it. Run by
# lab/drivers/page-run.sh; the real install, key and trial need the VM
# (README.md).
set -uo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg
export PATH=/tmp/fakebin:/tmp/stage/usr/bin:$PATH BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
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
# The shell's IPC; the page itself is in Settings, a program of its own.
ui() { WAYLAND_DISPLAY=wayland-1 basalt-shell-ui ipc call shell "$@" 2>/dev/null; }
st() { WAYLAND_DISPLAY=wayland-1 basalt-settings ipc call settings "$@" 2>/dev/null; }
view() { st driversView; }
scenario() { cp "/tmp/drv/$1.json" /tmp/drv/current.json; }
open_page() { ui close >/dev/null; ui settingsPage appearance >/dev/null; sleep 1; ui settingsPage drivers >/dev/null; }

# The reports. A page block as basalt drivers --json --cached gives it
# (basalt-os PR #29), on a laptop with an RTX 4060 Laptop GPU.
mkdir -p /tmp/drv
base='{"gpus":[{"vendor":"intel","vendor_id":"8086","device_id":"a7a0","boot_vga":true,"name":"Intel UHD Graphics","driver":"i915"},{"vendor":"nvidia","vendor_id":"10de","device_id":"28e0","name":"NVIDIA GeForce RTX 4060 Laptop GPU","driver":"nouveau","support":"supported","geforce":true}],
"recommendation":{"action":"install","version":"580.95.05","variant":"display","hybrid":true,"primary":"intel","packages":["nvidia-driver","kmod-nvidia-open","basalt-nvidia"],"kernel":"7.3.6-200.fc44.x86_64","channel":"basalt-nonfree"},
"state":{},"secure_boot":{"efi":true,"enabled":true,"ca_enrolled":true},"license":{"sha256":"c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad","text":"NVIDIA Driver License Agreement (lab stand-in text)."},"docs":"https://example.org"}'
mk() { echo "$base" | jq -c "$2" >"/tmp/drv/$1.json"; }
mk ready '.page={state:"ready",can_install:true,mok:"not-needed",remedies:[],channel:"basalt-nonfree",kernel:"7.3.6-200.fc44.x86_64"}'
mk ready-mok '.page={state:"ready",can_install:false,mok:"needed",remedies:["enroll-mok"],channel:"basalt-nonfree"} | .secure_boot.ca_enrolled=false'
mk not-published '.page={state:"unavailable",reason:"repo-not-published",can_install:false,mok:"not-needed",remedies:["wait-publish"],channel:"basalt-nonfree"}'
mk testing-offer '.page={state:"unavailable",reason:"repo-not-published",can_install:false,mok:"not-needed",remedies:["enable-testing"],channel:"basalt-nonfree",testing_offer:true,consent:"preview-builds-1"}'
mk unreachable '.page={state:"unavailable",reason:"repo-unreachable",detail:"curl: (6) Could not resolve host",can_install:false,mok:"not-needed",remedies:["check-network"],channel:"basalt-nonfree"}'
mk missing '.page={state:"unavailable",reason:"packages-missing",missing:["basalt-nvidia"],can_install:false,mok:"not-needed",remedies:["report-packaging"],channel:"basalt-nonfree"}'
mk no-module '.page={state:"unavailable",reason:"no-module",kernel:"7.3.6-200.fc44.x86_64",module_kernels:["7.3.4-200.fc44.x86_64"],can_install:false,mok:"not-needed",remedies:["wait-module"],channel:"basalt-nonfree"}'
mk kernel-newer '.page={state:"unavailable",reason:"kernel-newer",newer_kernels:["7.3.7-200.fc44.x86_64"],follows:"7.3.6-200.fc44.x86_64",older_kernel:"7.3.6-200.fc44.x86_64",can_install:false,mok:"not-needed",remedies:["older-kernel","remove-newer"],channel:"basalt-nonfree"}'
mk restart '.page={state:"restart",mok:"not-needed",remedies:[]} | .state={mode:"trial",version:"580.95.05"}'
mk trial '.page={state:"trial",mok:"not-needed",remedies:[]} | .state={mode:"trial",version:"580.95.05"}'
mk active '.page={state:"active",mok:"not-needed",remedies:[],snapshot:"6"} | .state={mode:"active",version:"580.95.05",this_boot:"nvidia"}'
mk fallback '.page={state:"fallback",fallback_kind:"no-gpu",fallback_detail:"no NVIDIA GPU that this driver supports was found",mok:"not-needed",remedies:["rollback","retry"],snapshot:"6"} | .state={mode:"fallback",version:"580.95.05",this_boot:"nouveau",this_boot_reason:"no-gpu"}'
mk none '.page={state:"none",mok:"not-needed",remedies:[]} | .gpus=[.gpus[0]] | .recommendation={action:"none"}'
# basalt-os PR #33: the install comes from the preview channel and needs
# the person's consent with this request.
mk ready-consent '.page={state:"ready",can_install:true,mok:"not-needed",remedies:[],channel:"basalt-nonfree-testing",install_consent:"preview-builds-1",kernel:"7.3.6-200.fc44.x86_64"} | .recommendation.channel="basalt-nonfree-testing"'
# An assistant from before the page block (the released one): its report
# says install, but it does not know the page's commands.
mk old-install 'del(.page)'
# An assistant from before basalt drivers.
echo '{}' >/tmp/drv/old-assistant.json

mkdir -p /tmp/fakebin
cat >/tmp/fakebin/basalt <<'EOF'
#!/bin/sh
echo "$*" >>/tmp/fake-basalt.log
case "$*" in
  "drivers --json --cached")
    if grep -q '^{}$' /tmp/drv/current.json; then echo 'Error: unknown command "drivers" for "basalt"'; exit 1; fi
    cat /tmp/drv/current.json ;;
  "drivers progress --json")
    if [ -s /tmp/drv/progress.json ]; then cat /tmp/drv/progress.json; else echo '{"running":false}'; fi ;;
  # The key enrollment (PR #33: a check code with the password) and the
  # install; the stored mok.enroll carries the code in /tmp/drv/stored-check.
  "drivers mok --json --cached") echo '{"id":"p-0d0e0f","stored":true,"one_time_password":"48219037","check":"5e1f0a9c3b"}' ;;
  "drivers install nvidia "*"--json --cached") echo '{"id":"p-0a0b0c","stored":true}' ;;
  "show p-0d0e0f --json") echo "{\"id\":\"p-0d0e0f\",\"title\":\"enroll the Basalt kernel module CA\",\"status\":\"pending\",\"actions\":[{\"kind\":\"mok.enroll\",\"params\":{\"check\":\"$(cat /tmp/drv/stored-check 2>/dev/null)\"}}]}" ;;
  "show p-0a0b0c --json") echo '{"id":"p-0a0b0c","title":"install the NVIDIA driver","status":"pending","actions":[{"kind":"driver.install","params":{}}]}' ;;
  "show p-0"*) echo "  (without a prompt: sudo basalt apply $2 --yes --confirm 0a1b2c3d)" ;;
  pending*) echo '[]' ;;
  *) echo '{}' ;;
esac
EOF
cat >/tmp/fakebin/systemctl <<'EOF'
#!/bin/sh
echo "$*" >>/tmp/fake-systemctl.log
# The report's refresh unit, as a oneshot that already ran.
case "$1" in
  is-active) echo inactive ;;
esac
exit 0
EOF
chmod +x /tmp/fakebin/basalt /tmp/fakebin/systemctl
scenario ready

bash /src/lab/keyboard/session.sh || exit 1
export WAYLAND_DISPLAY=wayland-1
check 'ui surfaces >/dev/null' "the session is up, with the stand-in assistant"

# view SCENARIO EXPECTED-VIEW-PREFIX DESCRIPTION
want() {
  scenario "$1"
  open_page
  check '[[ "$(view)" == '"'$2'"'* ]]' "$1: $3" 60
  echo "      the page: $(view)"
  sleep 1
  grim "/out/drivers-$1.png"
}
want ready "ready - - install=shown" "the steps and the Install button"
want ready-mok "ready - - install=shown" "Secure Boot step 1 first"
want not-published "unavailable repo-not-published - install=hidden" "not published, no Install button"
want testing-offer "unavailable repo-not-published - install=hidden" "the offer of preview builds, no Install button"
want unreachable "unavailable repo-unreachable - install=hidden" "the channel does not answer, no Install button"
want missing "unavailable packages-missing - install=hidden" "packages missing, no Install button"
want no-module "unavailable no-module - install=hidden" "no module for the running kernel, no Install button"
want kernel-newer "unavailable kernel-newer - install=hidden" "a newer kernel, no Install button"
want restart "restart" "restart to finish"
want trial "trial" "the trial start"
want active "active" "the driver in use"
want fallback "fallback" "fell back, and why"
want none "none" "no NVIDIA GPU"
want old-install "unavailable assistant-old - install=hidden" "an assistant older than the page: a plain reason, no Install button"
want old-assistant "coming-soon" "an assistant without basalt drivers: coming soon, not an error"

echo "== A change still applied when the page opens (the shell restarted under it)"
scenario ready
echo '{"running":true,"proposal":"p-0a0b0c","kind":"driver.install","step":5,"steps":7,"what":"install the packages","key":"packages"}' >/tmp/drv/progress.json
open_page
check '[[ "$(view)" == "applying - install install=hidden"* ]]' "the page picks up the install and shows its steps" 60
echo "      the page: $(view)"
sleep 1
grim /out/drivers-resumed.png
scenario restart
rm -f /tmp/drv/progress.json
check '[[ "$(view)" == restart* ]]' "when it ends, the report says what follows" 80
echo "      the page: $(view)"
grep -q "drivers install\|drivers mok\|drivers remove" /tmp/fake-basalt.log && { fail=$((fail + 1)); echo "FAIL  the page asked the assistant for a change"; } || { pass=$((pass + 1)); echo "ok    nothing but reports was asked of the assistant"; }

want ready-consent "ready - - install=shown consent=asked" "an install from the preview channel asks for the consent"

echo "== basalt-os PR #33, driven by keyboard: the check code, the consent, the license"
st() { WAYLAND_DISPLAY=wayland-1 basalt-settings ipc call settings "$@" 2>/dev/null; }
focused() { local r; r=$(st focused); [ -z "$r" ] && r=$(ui focused); printf '%s' "$r"; }
k() { WAYLAND_DISPLAY=wayland-1 wtype -k "$1"; sleep 0.35; }
reach() { local i; for i in $(seq 1 60); do [[ $(focused) == "$1" ]] && return 0; k Tab; done; return 1; }
press() {
  if reach "$1"; then k Return; pass=$((pass + 1)); echo "ok    reached $1 by keyboard"
  else fail=$((fail + 1)); echo "FAIL  $1 not reached by keyboard (focused: $(focused))"; return 1; fi
}
WAYLAND_DISPLAY=wayland-1 wtype -k XF86WakeUp -s 900000 -k XF86WakeUp &
keeper=$!
trap 'kill $keeper 2>/dev/null' EXIT
# Settings on the drivers page, with the keyboard there.
drivers_page() {
  # A fresh Settings opened straight on the drivers page (it reads the
  # scenario's report), so no other page's request comes late.
  st close >/dev/null; sleep 2
  ui settingsPage drivers >/dev/null
  sleep 4
  check '[[ $(st page) == drivers ]]' "Settings opens on the drivers page" 20
  sleep 1
}
# The page's own sheet opens on "Not now"; Shift+Tab goes to the
# confirming button (Tab would leave the sheet).
page_sheet_confirm() {
  local i f
  # The sheet opens without the keyboard (a known gap of this page): Tab
  # enters it (Details, then its buttons).
  for i in $(seq 1 30); do
    f=$(st focused); [[ $f == drivers-cancel || $f == drivers-confirm ]] && break
    if [ "$i" -gt 4 ]; then k Tab; fi
    sleep 0.25
  done
  check '[[ $f == drivers-cancel || $f == drivers-confirm ]]' "the page's sheet takes the keyboard" 1 || return 1
  if [[ $f == drivers-cancel ]]; then WAYLAND_DISPLAY=wayland-1 wtype -M shift -k Tab -m shift; sleep 0.4; fi
  check '[[ $(st focused) == drivers-confirm ]]' "the confirming button holds the keyboard" 8 && k Return
}
sheet_open() { local i; for i in $(seq 1 40); do [[ $(ui focused) == confirm-decline ]] && return 0; sleep 0.25; done; return 1; }

scenario ready-mok
drivers_page
press drivers-mok-start
check '[[ "$(view)" == *"check=5e1f0a9c3b"* ]]' "the check code shows next to the one-time number"
grim /out/drivers-mok-check.png
press drivers-mok-noted
press drivers-mok-continue
echo 0000000000 >/tmp/drv/stored-check
page_sheet_confirm
check '[[ "$(view)" == *"error=yes"* ]]' "a stored enrollment with another code: refused, the page says so"
check '! sheet_open' "and the shell's sheet does not open" 1
check '! grep -q "basalt-apply@p-0d0e0f" /tmp/fake-systemctl.log 2>/dev/null' "and nothing is applied" 1
grim /out/drivers-mok-check-refused.png
echo 5e1f0a9c3b >/tmp/drv/stored-check
press drivers-mok-start
press drivers-mok-noted
press drivers-mok-continue
page_sheet_confirm
check 'sheet_open' "the same code: the shell's sheet asks the person"
grim /out/drivers-mok-check-sheet.png
sleep 1.5; k Return   # Decline (the sheet takes keys a moment after it appears)
check '! grep -q "basalt-apply@p-0d0e0f" /tmp/fake-systemctl.log 2>/dev/null' "declined: nothing applied" 1

scenario ready-consent
drivers_page
press drivers-license-accept
check '[[ "$(view)" == *"consent=asked"* ]]' "the license accepted, the consent still asked"
press drivers-preview-consent-accept
check '[[ "$(view)" == *"consent=given"* ]]' "the person agrees to the preview build"
grim /out/drivers-consent.png
press drivers-install
page_sheet_confirm
check 'grep -q "drivers install nvidia display --license c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad --consent preview-builds-1 --json --cached" /tmp/fake-basalt.log' "the install carries the license and the consent"
check 'sheet_open' "the shell's sheet asks for the install"
grim /out/drivers-install-sheet.png
sleep 1.5; k Return   # Decline (the sheet takes keys a moment after it appears)
drivers_page
check '[[ "$(view)" == *"consent=asked"* ]]' "the consent is asked again for the next install" 60
echo "      the page: $(view)"

echo
echo "passed $pass, failed $fail"
[ "$fail" = 0 ]
