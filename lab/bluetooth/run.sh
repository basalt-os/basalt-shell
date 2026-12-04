#!/bin/bash
# Bluetooth, headless, against a fake BlueZ: a dev container
# (scripts/dev/Containerfile) runs a private dbus-daemon as the "system
# bus" with lab/bluetooth/fakebluez on it, then sway headless with this
# checkout's daemon and QML (lab/keyboard/session.sh); bluetooth.sh drives
# the panel item, quick settings' tile, the popover, Settings, Bluetooth
# and the pairing sheet with the keyboard (wtype) and checks what the
# daemon and the fake BlueZ say. grim captures each step.
#
#   lab/bluetooth/run.sh [OUTDIR]            (default: build/bluetooth)
#   GO_ROOT=/path/to/go1.27.4 lab/bluetooth/run.sh
#
# Needs podman and an image with Fedora's sway (pixman) and dbus-daemon.
# No network, nothing installed on the host; the container is removed at
# the end. A real bluetoothd is lab/bluetooth/vm.sh's (a lab VM).
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/bluetooth}")
mkdir -p "$out"
name=basalt-bt-test-$$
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
  --shm-size=512m -v "$PWD:/src:ro" -v "$out:/out:rw" "${gomount[@]}" "$img" sleep infinity >/dev/null
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/bluetooth/fake-up.sh
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=1600x1000 -e DBUS_SYSTEM_BUS_ADDRESS=unix:path=/tmp/btbus/bus -e BASALT_SHELL_BLUETOOTH_AGENT=1 "$name" bash /src/lab/keyboard/session.sh
podman exec -e PATH="$path" -e DBUS_SYSTEM_BUS_ADDRESS=unix:path=/tmp/btbus/bus "$name" bash /src/lab/bluetooth/bluetooth.sh
