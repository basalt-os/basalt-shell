#!/bin/bash
# The dock, headless: a dev container (scripts/dev/Containerfile) runs sway
# headless with this checkout's daemon and QML; sway's own seat cursor
# clicks the dock's icons (ipc dockIcons says where they are), wtype
# presses the keys a person would, sway's IPC and the daemon's dock.state
# say what happened, and grim captures it. A second headless output with
# another scale stands in for a monitor plugged in.
#
#   lab/dock/run.sh [OUTDIR]           (default: build/dock)
#   IMG=localhost/other:44 lab/dock/run.sh
#   GO_ROOT=/path/to/go1.27.4 lab/dock/run.sh   (a Go toolchain for the
#       build, mounted read only, when the image's Go is older than go.mod's)
#
# Needs podman and an image with Fedora's sway (pixman renderer). No
# network, nothing installed on the host; the container is removed at the
# end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/dock}")
mkdir -p "$out"
name=basalt-dock-test-$$
img=${IMG:-localhost/basalt-shell-dev:44}
podman image exists "$img" || podman build -t "$img" -f scripts/dev/Containerfile scripts/dev
cleanup() { podman rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
gomount=() path=/usr/local/bin:/usr/bin:/bin
if [ -n "${GO_ROOT:-}" ]; then
  gomount=(-v "$(readlink -f "$GO_ROOT"):/opt/go:ro")
  path=/opt/go/bin:$path
fi
# session NAME: a container with a fresh headless session.
session() {
  podman run -d --rm --name "$1" --network none --userns=keep-id --cap-add=SYS_NICE --security-opt label=disable \
    --shm-size=512m -v "$PWD:/src:ro" -v "$out:/out:rw" "${gomount[@]}" "$img" sleep infinity >/dev/null
  podman exec -e PATH="$path" -e GOTOOLCHAIN=local -e BASALT_HEADLESS_SIZE=1600x1000 "$1" bash /src/lab/keyboard/session.sh
}
session "$name"
# The JavaScript rules of the dock and the launcher (Node's test runner).
podman exec "$name" node --test /src/shell/tests/dock.test.js /src/shell/tests/apps.test.js
st=0
podman exec -e PATH="$path" "$name" bash /src/lab/dock/dock.sh || st=1
podman rm -f "$name" >/dev/null 2>&1 || true
# The hover highlight and the icon names when the pointer jumps, in a
# session of its own (dock.sh leaves two outputs and its windows).
name=basalt-dock-hover-$$
session "$name"
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/dock/hover.sh || st=1
exit $st
