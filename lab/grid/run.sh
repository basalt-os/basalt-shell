#!/bin/bash
# The window grid and the window menu at the pointer, headless: a dev
# container (scripts/dev/Containerfile) runs sway headless with this
# checkout's daemon and QML on two outputs at 150 % and 100 %, real key
# codes from a virtual keyboard press the keypad (Num Lock on and off),
# sway's IPC says where the window is and which binding mode is active,
# and grim captures the hint and the menu. niri's config is checked with
# niri validate (the image has no niri session to run).
#
#   lab/grid/run.sh [OUTDIR]           (default: build/grid)
#   IMG=localhost/other:44 lab/grid/run.sh
#   GO_ROOT=/path/to/go1.27.4 lab/grid/run.sh   (a Go toolchain for the
#       build, mounted read only, when the image's Go is older than go.mod's)
#
# Needs podman and an image with Fedora's sway (pixman renderer). No
# network, nothing installed on the host; the container is removed at the
# end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/grid}")
mkdir -p "$out"
name=basalt-grid-test-$$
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
# niri's config with the grid's bindings (its includes stubbed).
podman exec "$name" bash -c 'if command -v niri >/dev/null; then
    d=$(mktemp -d) && cp /src/config/niri/*.kdl "$d"/ && touch "$d/local.kdl" && niri validate -c "$d/config.kdl"
  else echo "niri not in the image: config not validated"; fi'
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=1600x1000 "$name" bash /src/lab/keyboard/session.sh
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/grid/grid.sh
