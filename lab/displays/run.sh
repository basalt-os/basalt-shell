#!/bin/bash
# Settings, Displays, headless: a dev container (scripts/dev/Containerfile)
# runs sway headless with this checkout's daemon and QML, the keys a person
# would press (wtype, through the compositor) drive the page, sway's own
# IPC says what the displays use after each step, and grim captures the
# page; a second headless output stands in for a monitor plugged in.
#
#   lab/displays/run.sh [OUTDIR]       (default: build/displays)
#   IMG=localhost/other:44 lab/displays/run.sh
#   GO_ROOT=/path/to/go1.27.4 lab/displays/run.sh   (a Go toolchain for the
#       build, mounted read only, when the image's Go is older than go.mod's)
#
# Needs podman and an image with Fedora's sway (pixman renderer). No
# network, nothing installed on the host; the container is removed at the
# end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/displays}")
mkdir -p "$out"
name=basalt-displays-test-$$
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
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=1600x1000 "$name" bash /src/lab/keyboard/session.sh
podman exec -e PATH="$path" "$name" bash /src/lab/displays/displays.sh
