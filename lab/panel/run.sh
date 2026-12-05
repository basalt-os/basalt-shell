#!/bin/bash
# The panel's displays, display names, the update notice, the restart
# and one UI per display, in a container with systemd as init (the
# shell's user units need a user manager): see lab/panel/README.md.
#
#   lab/panel/run.sh [OUTDIR]           (default: build/panel)
#   GO_ROOT=/path/to/go1.27.4 lab/panel/run.sh   (a Go toolchain for the
#       build, mounted read only, when the image's Go is older than go.mod's)
#   OLD_SRC=/path/to/older/checkout     (the shell before this change, for the
#       session that started with plain processes; default: none, skipped)
#
# Needs podman. No network; the container is removed at the end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/panel}")
mkdir -p "$out"
base=${BASE:-localhost/basalt-shell-dev:44}
img=${IMG:-localhost/basalt-panel-sd:44}
name=basalt-panel-test-$$
podman image exists "$base" || podman build -t "$base" -f scripts/dev/Containerfile scripts/dev
podman image exists "$img" || podman build --build-arg BASE="$base" -t "$img" -f lab/panel/Containerfile lab/panel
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
podman exec "$name" node --test /src/shell/tests/panel.test.js
podman exec -e PATH="$path" "$name" bash /src/lab/panel/panel.sh
