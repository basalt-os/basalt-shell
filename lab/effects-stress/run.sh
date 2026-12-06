#!/bin/bash
# SwayFX effects stress, headless: a container runs SwayFX (GLES2 on the
# host's GPU, two outputs at different scales, under gdb)
# with this checkout's daemon and shell UI, effects forced on, and
# stress.sh drives what a person does all day (theme changes, shell
# surfaces, Settings, the screenshot overlay, windows, output scale
# changes and hotplug) until DURATION ends or the compositor dies. The
# gdb backtrace of a crash lands in OUTDIR.
#
#   lab/effects-stress/run.sh RPMDIR [OUTDIR]
#     RPMDIR   swayfx (and scenefx) RPMs to test, with their debuginfo
#     SCENEFX=fedora      take scenefx and its debuginfo from Fedora instead
#                         (the released 0.5-1, to reproduce the crash)
#     DURATION=1800       seconds of stress (default 30 minutes)
#     EFFECTS=off         the daemon told the hardware is weak
#                         (BASALT_SHELL_WEAK=1: no effects, no layer blur)
#     GPU=nvidia          the GPU for the container: nvidia (the NVIDIA
#                         container toolkit's CDI device, the default) or
#                         dri (/dev/dri, Mesa drivers). scenefx renders with
#                         GLES2 on a DRM device only: no software fallback
#     GO_ROOT=/path/go    a Go toolchain for the build, mounted read only
#     DAEMON_SRC=/path    build the daemon and UI from this source tree
#                         instead of this checkout (to test an older one)
#
# Needs podman, a GPU and the dev image (scripts/dev/Containerfile). Network only
# while building the image; the test container has none and is removed at
# the end. Prints one line: crashed after N s, or clean after N s.
set -euo pipefail
cd "$(dirname "$0")/../.."
rpms=$(readlink -f "${1:?usage: $0 RPMDIR [OUTDIR]}")
out=$(readlink -f "${2:-build/effects-stress}")
mkdir -p "$out"
base=${BASE:-localhost/basalt-shell-dev:44}
podman image exists "$base" || podman build -t "$base" -f scripts/dev/Containerfile scripts/dev
ctx=$(mktemp -d)
src=$(mktemp -d)
name=basalt-effects-stress-$$
cleanup() { podman rm -f "$name" >/dev/null 2>&1 || true; rm -rf "$ctx" "$src"; }
trap cleanup EXIT
mkdir "$ctx/rpms"
cp "$rpms"/*.rpm "$ctx/rpms/"
cp lab/effects-stress/Containerfile "$ctx/"
img=localhost/basalt-effects-stress:$(cat "$ctx"/rpms/*.rpm "$ctx/Containerfile" | sha256sum | cut -c1-12)-${SCENEFX:-local}
podman image exists "$img" ||
  podman build -q -t "$img" --build-arg BASE="$base" --build-arg SCENEFX="${SCENEFX:-local}" "$ctx" >/dev/null
# The tree to build: this checkout or DAEMON_SRC (the lab scripts are
# always this checkout's).
tree=$(readlink -f "${DAEMON_SRC:-.}")
tar -C "$tree" --exclude=./build --exclude=./.git -cf - . | tar -C "$src" -xf -
rm -rf "$src/lab/effects-stress"
cp -r lab/effects-stress "$src/lab/"
gomount=() path=/usr/local/bin:/usr/bin:/bin
if [ -n "${GO_ROOT:-}" ]; then
  gomount=(-v "$(readlink -f "$GO_ROOT"):/opt/go:ro")
  path=/opt/go/bin:$path
fi
case ${GPU:-nvidia} in
  nvidia) gpu=(--device nvidia.com/gpu=all) ;;
  dri) gpu=(--device /dev/dri) ;;
  *) echo "GPU must be nvidia or dri" >&2; exit 2 ;;
esac
podman run -d --rm --name "$name" --network none "${gpu[@]}" --userns=keep-id --cap-add=SYS_NICE --cap-add=SYS_PTRACE \
  --security-opt label=disable --shm-size=512m --tmpfs /tmp:rw,size=3g \
  -v "$src:/src:ro" -v "$out:/out:rw" "${gomount[@]}" "$img" sleep infinity >/dev/null
podman exec "$name" rpm -q swayfx scenefx >"$out/packages.txt"
weak=0
[ "${EFFECTS:-on}" = off ] && weak=1
podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_SHELL_WEAK="$weak" "$name" bash /src/lab/effects-stress/session.sh
podman exec -e PATH="$path" -e DURATION="${DURATION:-1800}" "$name" bash /src/lab/effects-stress/stress.sh
