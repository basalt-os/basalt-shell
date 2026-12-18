#!/usr/bin/env bash
# The window checks that need no GPU and no VM (scripts/ci/check.sh):
# Fedora's sway, headless on the CPU, two outputs at 150 % and 100 %, with
# this checkout's daemon and no shell UI. The pointer, the places, the
# dialogs' sizes and the pointer staying when the focus goes to the other
# output, and a minimized window restored to its own output and workspace
# (windows.py a b d e f); the applications' requests need Basalt OS's
# SwayFX (vm.sh).
#
#   lab/windows/ci.sh             a few kinds of window and states, about a minute
#   FULL=1 lab/windows/ci.sh      all of them
#
#   LIMIT=300 lab/windows/ci.sh   seconds before the checks are given up
#
# Needs go, make, sway, grim and python3; no GPU, no seat, no session bus, no
# user namespaces. Everything it starts is stopped by process id at the end;
# on a failure, or when the checks hang, the logs are printed.
set -euo pipefail
cd "$(dirname "$0")/../.."
for tool in go make sway swaymsg grim python3; do
  command -v "$tool" >/dev/null || { echo "$tool not found: window checks skipped" >&2; [[ -z "${CI:-}" ]]; exit; }
done
tmp=$(mktemp -d)
pids=()
cleanup() {
  local p
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  for p in "${pids[@]}"; do
    for _ in $(seq 1 50); do kill -0 "$p" 2>/dev/null || break; sleep 0.1; done
    kill -9 "$p" 2>/dev/null || true
  done
  wait 2>/dev/null || true
  rm -rf "$tmp"
}
logs() {
  local f
  for f in sway daemon; do
    echo "--- $f.log" >&2
    tail -40 "$tmp/$f.log" >&2 2>/dev/null || true
  done
}
trap cleanup EXIT
mkdir -m 700 "$tmp/run" "$tmp/home"
# A test build: no version control stamp. In CI the checkout belongs to
# another user than the container's, git refuses to read it and go build
# stops. The packages' builds do not come through here.
export GOFLAGS="-trimpath -buildvcs=false"
make --no-print-directory -s build >/dev/null
make --no-print-directory -s install DESTDIR="$tmp/stage" PREFIX=/usr SYSCONFDIR=/etc >/dev/null
go build -o "$tmp/wlprobe" ./lab/windows/wlprobe
go build -o "$tmp/vinput" ./lab/screenshot/input
go build -o "$tmp/where" ./lab/pointer/where
# The session's own sway config, without what it starts, and a copy of sway
# without the file capability a container may not grant.
share=$tmp/stage/usr/share/basalt-shell
sed -e '/^exec /d' "$share/sway/config" >"$tmp/sway.conf"
cat >>"$tmp/sway.conf" <<CONF
output HEADLESS-1 resolution 2560x1600 position 0 0 scale 1.5
output HEADLESS-2 resolution 2560x1080 position 1706 0 scale 1
CONF
cp "$(command -v sway)" "$tmp/sway"
export HOME=$tmp/home XDG_RUNTIME_DIR=$tmp/run XDG_CONFIG_HOME=$tmp/home/.config LANG=C.UTF-8
unset WAYLAND_DISPLAY DISPLAY SWAYSOCK I3SOCK NIRI_SOCKET
WLR_BACKENDS=headless WLR_HEADLESS_OUTPUTS=2 WLR_RENDERER=pixman WLR_LIBINPUT_NO_DEVICES=1 \
  "$tmp/sway" -c "$tmp/sway.conf" >"$tmp/sway.log" 2>&1 &
pids+=($!)
for _ in $(seq 1 100); do
  SWAYSOCK=$(find "$tmp/run" -name 'sway-ipc.*.sock' | head -1)
  [[ -n "$SWAYSOCK" && -S "$tmp/run/wayland-1" ]] && break
  sleep 0.1
done
[[ -n "$SWAYSOCK" ]] || { echo "sway did not start" >&2; logs; exit 1; }
export SWAYSOCK WAYLAND_DISPLAY=wayland-1 XDG_CURRENT_DESKTOP=sway:Basalt
export BASALT_SHELL_DATA=$share BASALT_SHELL_SOCKET=$tmp/run/basalt/shell.sock BASALT_SHELL_STATE_DIR=$tmp/home/state
export BASALT_SHELL_COMPOSITOR=sway BASALT_SHELL_UI_CHECK=insecure BASALT_SHELL_WEAK=1 BASALT_SHELL_NO_APPS=1
"$tmp/stage/usr/bin/basalt-shelld" >"$tmp/daemon.log" 2>&1 &
pids+=($!)
for _ in $(seq 1 100); do [[ -S "$BASALT_SHELL_SOCKET" ]] && break; sleep 0.1; done
[[ -S "$BASALT_SHELL_SOCKET" ]] || { echo "the daemon did not start" >&2; logs; exit 1; }
status=0
QUICK=$([[ -n "${FULL:-}" ]] || echo 1) WLPROBE=$tmp/wlprobe VINPUT=$tmp/vinput WHERE=$tmp/where \
  timeout -k 5 "${LIMIT:-300}" python3 lab/windows/windows.py a b d e f >"$tmp/out" 2>&1 || status=$?
if ((status)); then
  cat "$tmp/out" >&2
  ((status != 124 && status != 137)) || echo "the checks did not end in ${LIMIT:-300} s" >&2
  logs
else
  tail -1 "$tmp/out"
fi
exit "$status"
