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
#   SCRIPT=stuck lab/grid/run.sh       (lab/grid/stuck.sh: the desktop is
#       never left stuck after a grid key; default grid)
#   SWAYFX=RPMDIR SCRIPT=stuck lab/grid/run.sh
#       SwayFX with its effects on, GLES2 on the host's GPU, instead of
#       Fedora's sway on pixman: RPMDIR holds the swayfx and scenefx RPMs
#       (the image and the session of lab/effects-stress; GPU=nvidia|dri)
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
if [ -n "${SWAYFX:-}" ]; then
  # SwayFX in place of sway (lab/effects-stress/Containerfile), on the GPU.
  ctx=$(mktemp -d)
  trap 'cleanup; rm -rf "$ctx"' EXIT
  mkdir "$ctx/rpms"
  cp "$(readlink -f "$SWAYFX")"/*.rpm "$ctx/rpms/"
  cp lab/effects-stress/Containerfile "$ctx/"
  fx=localhost/basalt-effects-stress:$(cat "$ctx"/rpms/*.rpm "$ctx/Containerfile" | sha256sum | cut -c1-12)-local
  podman image exists "$fx" || podman build -q -t "$fx" --build-arg BASE="$img" "$ctx" >/dev/null
  case ${GPU:-nvidia} in
    nvidia) gpu=(--device nvidia.com/gpu=all) ;;
    dri) gpu=(--device /dev/dri) ;;
    *) echo "GPU must be nvidia or dri" >&2; exit 2 ;;
  esac
  podman run -d --rm --name "$name" --network none "${gpu[@]}" --userns=keep-id --cap-add=SYS_NICE --security-opt label=disable \
    --shm-size=512m --tmpfs /tmp:rw,size=3g -v "$PWD:/src:ro" -v "$out:/out:rw" "${gomount[@]}" "$fx" sleep infinity >/dev/null
  podman exec "$name" rpm -q swayfx scenefx >"$out/packages.txt"
  podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/effects-stress/session.sh
  podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e SESSION_LOG=/tmp/sway-gdb.log "$name" bash "/src/lab/grid/${SCRIPT:-grid}.sh"
  exit $?
fi
podman run -d --rm --name "$name" --network none --userns=keep-id --cap-add=SYS_NICE --security-opt label=disable \
  --shm-size=512m -v "$PWD:/src:ro" -v "$out:/out:rw" "${gomount[@]}" "$img" sleep infinity >/dev/null
# niri's config with the grid's bindings (its includes stubbed).
podman exec "$name" bash -c 'if command -v niri >/dev/null; then
    d=$(mktemp -d) && cp /src/config/niri/*.kdl "$d"/ && touch "$d/local.kdl" && niri validate -c "$d/config.kdl"
  else echo "niri not in the image: config not validated"; fi'
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=1600x1000 "$name" bash /src/lab/keyboard/session.sh
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash "/src/lab/grid/${SCRIPT:-grid}.sh"
