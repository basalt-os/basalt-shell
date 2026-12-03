#!/bin/bash
# The screenshot tool, headless: a dev container (scripts/dev/Containerfile)
# runs sway headless with this checkout's daemon and QML on two outputs at
# the scales of a 16-inch panel at 150% beside a 2560x1080 monitor at
# 100%, the pointer is driven through sway's seat commands and the keys
# through a virtual keyboard (wtype), and the result is checked in the
# saved file, on the clipboard and in the activity log; then, in a new
# container, a niri session nested in a headless sway at 150%.
#
#   lab/screenshot/run.sh [OUTDIR]       (default: build/screenshot)
#   GO_ROOT=/path/to/go1.27.4 lab/screenshot/run.sh   (a Go toolchain for
#       the build, mounted read only, when the image's Go is older)
#   IMG=localhost/other:44 lab/screenshot/run.sh
#
# Needs podman and an image with Fedora's sway (pixman renderer) and niri.
# No network, nothing installed on the host; the container is removed at
# the end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/screenshot}")
mkdir -p "$out"
name=basalt-shot-test-$$
img=${IMG:-localhost/basalt-shell-dev:44}
podman image exists "$img" || podman build -t "$img" -f scripts/dev/Containerfile scripts/dev
cleanup() { podman rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
gomount=() path=/usr/local/bin:/usr/bin:/bin
if [ -n "${GO_ROOT:-}" ]; then
  gomount=(-v "$(readlink -f "$GO_ROOT"):/opt/go:ro")
  path=/opt/go/bin:$path
fi
# start: a new container with the build installed and a headless session up.
start() {
  podman run -d --rm --name "$name" --network none --userns=keep-id --cap-add=SYS_NICE --security-opt label=disable \
    --shm-size=1g -v "$PWD:/src:ro" -v "$out:/out:rw" "${gomount[@]}" "$img" sleep infinity >/dev/null
  podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=2560x1600 "$name" bash /src/lab/keyboard/session.sh
}
rc=0
start
podman exec -e PATH="$path" "$name" bash /src/lab/screenshot/sway.sh || rc=1
cleanup
# niri in a container of its own: nothing left from the sway session.
start
podman exec -e PATH="$path" "$name" bash /src/lab/screenshot/niri.sh || rc=1
exit $rc
