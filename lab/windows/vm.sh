#!/usr/bin/env bash
# Inside a VM with a virtio-gpu of two outputs (QEMU: -device
# virtio-gpu-pci,max_outputs=2; no 3D needed): SwayFX on its display with
# this checkout's daemon and shell UI, 2560x1600 at 150 % and 2560x1080 at
# 100 %, then windows.py. The user needs sudo, the video group, seatd, go,
# grim and the swayfx and scenefx packages.
#
#   lab/windows/vm.sh [PART...]          (windows.py's parts; default all)
#   SWAY=/path/to/sway lab/windows/vm.sh (another build of SwayFX)
set -euo pipefail
cd "$(dirname "$0")/../.."
second=$(find /sys/class/drm/ -name 'card*-Virtual-2' | head -1)
[[ -n "$second" ]] || { echo "no second virtual output (virtio-gpu-pci,max_outputs=2)" >&2; exit 2; }
[[ "$(cat "$second/status")" == connected ]] || echo on | sudo tee "$second/status" >/dev/null
[[ -S /run/seatd.sock ]] || { sudo systemd-run -q --unit=lab-seatd seatd -g video; sleep 0.5; }
tmp=$(mktemp -d)
pid=""
cleanup() {
  [[ -n "$pid" ]] && kill "$pid" 2>/dev/null
  sleep 1
  cp "$tmp/session.log" /tmp/windows-session.log 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT
mkdir -m 700 "$tmp/run"
make --no-print-directory -s build >/dev/null
make --no-print-directory -s install DESTDIR="$tmp/stage" PREFIX=/usr SYSCONFDIR=/etc >/dev/null
go build -o "$tmp/wlprobe" ./lab/windows/wlprobe
go build -o "$tmp/vinput" ./lab/screenshot/input
go build -o "$tmp/where" ./lab/pointer/where
share=$tmp/stage/usr/share/basalt-shell
cat >"$tmp/sway.conf" <<CONF
include $share/sway/config
output Virtual-1 mode --custom 2560x1600@60Hz position 0 0 scale 1.5
output Virtual-2 mode --custom 2560x1080@60Hz position 1706 0 scale 1
CONF
export XDG_RUNTIME_DIR=$tmp/run PATH=$tmp/stage/usr/bin:$PATH LANG=C.UTF-8
export BASALT_SHELL_DATA=$share BASALT_SHELL_SOCKET=$tmp/run/basalt/shell.sock BASALT_SHELL_STATE_DIR=$tmp/state
export BASALT_HEADLESS=1 BASALT_SHELL_WEAK=0 BASALT_SHELL_UI_CHECK=insecure BASALT_SHELL_COMPOSITOR=sway
export XDG_CURRENT_DESKTOP=sway:Basalt XDG_SESSION_DESKTOP=sway QT_QUICK_BACKEND=software
unset WAYLAND_DISPLAY DISPLAY SWAYSOCK
LIBSEAT_BACKEND=seatd WLR_RENDERER_ALLOW_SOFTWARE=1 WLR_NO_HARDWARE_CURSORS=1 \
  dbus-run-session -- "${SWAY:-sway}" --unsupported-gpu -c "$tmp/sway.conf" >"$tmp/session.log" 2>&1 &
export WAYLAND_DISPLAY=wayland-1
for _ in $(seq 1 120); do
  basalt-shell-ui ipc call shell surfaces >/dev/null 2>&1 && [[ -S "$BASALT_SHELL_SOCKET" ]] && break
  sleep 0.5
done
SWAYSOCK=$(find "$tmp/run" -name 'sway-ipc.*.sock' | head -1)
[[ -n "$SWAYSOCK" ]] || { echo "the session did not start" >&2; tail -30 "$tmp/session.log" >&2; exit 1; }
# sway's own process id, in its socket's name.
pid=${SWAYSOCK%.sock}
pid=${pid##*.}
export SWAYSOCK
sleep 3
WLPROBE=$tmp/wlprobe VINPUT=$tmp/vinput WHERE=$tmp/where python3 lab/windows/windows.py "$@"
