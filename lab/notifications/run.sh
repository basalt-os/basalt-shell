#!/bin/bash
# Notifications: what a click does, the sender's name and icon, the
# buttons, the keyboard, and agents that may not click, in a container
# with systemd as init (the portal and the shell run as user units): see
# lab/notifications/README.md.
#
#   lab/notifications/run.sh [OUTDIR]        (default: build/notifications)
#   GO_ROOT=/path/to/go lab/notifications/run.sh   (a Go toolchain for the
#       build, mounted read only, when the image's Go is older than go.mod's)
#   OLD_SRC=/path/to/older/checkout          (the shell before this change:
#       the same notifications, to show the bugs; default: none, skipped)
#
# Needs podman. No network; the container is removed at the end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/notifications}")
mkdir -p "$out"
base=${BASE:-localhost/basalt-shell-dev:44}
panel=${PANEL_IMG:-localhost/basalt-panel-sd:44}
img=${IMG:-localhost/basalt-notifs-sd:44}
name=basalt-notifs-test-$$
podman image exists "$base" || podman build -t "$base" -f scripts/dev/Containerfile scripts/dev
podman image exists "$panel" || podman build --build-arg BASE="$base" -t "$panel" -f lab/panel/Containerfile lab/panel
podman image exists "$img" || podman build --build-arg BASE="$panel" -t "$img" -f lab/notifications/Containerfile lab/notifications
cleanup() { podman rm -f -t 5 "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
mounts=(-v "$PWD:/src:ro" -v "$out:/out:rw")
path=/usr/local/bin:/usr/bin:/bin
if [ -n "${GO_ROOT:-}" ]; then
  mounts+=(-v "$(readlink -f "$GO_ROOT"):/opt/go:ro")
  path=/opt/go/bin:$path
fi
if [ -n "${OLD_SRC:-}" ]; then mounts+=(-v "$(readlink -f "$OLD_SRC"):/src-old:ro"); fi
podman run -d --name "$name" --systemd=always --network none --security-opt label=disable \
  --cap-add=SYS_NICE --shm-size=512m "${mounts[@]}" "$img" >/dev/null
for _ in $(seq 1 60); do
  podman exec "$name" test -S /run/user/1000/systemd/private 2>/dev/null && break
  sleep 0.5
done
podman exec "$name" node --test /src/shell/tests/notifs.test.js
podman exec -e PATH="$path" -e GOTOOLCHAIN="${GOTOOLCHAIN:-local}" "$name" bash /src/lab/notifications/notifs.sh
