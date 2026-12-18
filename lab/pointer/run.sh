#!/bin/bash
# The pointer stays where the person left it, headless: a dev container
# (scripts/dev/Containerfile) runs sway headless with this checkout's
# daemon and QML on two outputs at different scales, and still.sh clicks
# the dock, the panel, title bars, menus and surfaces, reading the
# pointer's position after each (lab/pointer/where).
#
#   lab/pointer/run.sh [OUTDIR]              (default: build/pointer)
#   MOUSE_WARPING=output lab/pointer/run.sh  (sway's default warping, to
#       see what the checks catch)
#   GO_ROOT=/path/to/go lab/pointer/run.sh   (a Go toolchain for the
#       build, mounted read only, when the image's Go is older than go.mod's)
#
# Needs podman and an image with Fedora's sway (pixman renderer). No
# network, nothing installed on the host; the container is removed at the
# end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/pointer}")
mkdir -p "$out"
name=basalt-pointer-test-$$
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
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=2560x1600 "$name" bash /src/lab/keyboard/session.sh
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e MOUSE_WARPING="${MOUSE_WARPING:-}" "$name" bash /src/lab/pointer/still.sh
