#!/bin/bash
# The shell UI's memory, headless, in the dev container (as lab/keyboard):
# sway headless (pixman, Qt software rendering) with this checkout's daemon
# and QML, first with one output, then with two. Prints the tables of
# measure.sh; nothing is installed on the host.
#
#   lab/perf/run.sh                       (both outputs counts)
#   GO_ROOT=/path/to/go1.27.4 lab/perf/run.sh
#   STEPS="rest settings20" lab/perf/run.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
name=basalt-perf-$$
img=${IMG:-localhost/basalt-shell-dev:44}
podman image exists "$img" || podman build -t "$img" -f scripts/dev/Containerfile scripts/dev
cleanup() { podman rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
gomount=() path=/usr/local/bin:/usr/bin:/bin
if [ -n "${GO_ROOT:-}" ]; then
  gomount=(-v "$(readlink -f "$GO_ROOT"):/opt/go:ro")
  path=/opt/go/bin:$path
fi
podman run -d --rm --name "$name" --network none --userns=keep-id --cap-add=SYS_NICE --security-opt label=disable \
  --shm-size=512m -v "$PWD:/src:ro" "${gomount[@]}" "$img" sleep infinity >/dev/null
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/keyboard/session.sh >/dev/null
inner='export XDG_RUNTIME_DIR=/tmp/xdg WAYLAND_DISPLAY=wayland-1 PATH=/tmp/stage/usr/bin:$PATH
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock BASALT_SHELL_DATA=/tmp/stage/usr/share/basalt-shell
export SWAYSOCK=$(find $XDG_RUNTIME_DIR -maxdepth 1 -name "sway-ipc.*.sock" | head -1)
export UI_IPC="qs -p /tmp/stage/usr/share/basalt-shell/qml ipc --any-display"'
podman exec -e STEPS="${STEPS:-}" -e SETTLE="${SETTLE:-3}" "$name" bash -c "$inner; bash /src/lab/perf/measure.sh"
echo
echo "== second output (2560x1440)"
podman exec "$name" bash -c "$inner; swaymsg create_output >/dev/null; swaymsg output HEADLESS-2 mode 2560x1440 >/dev/null; sleep 4; STEPS='${STEPS2:-rest settings rest}' SETTLE=${SETTLE:-3} bash /src/lab/perf/measure.sh"
