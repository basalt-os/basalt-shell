#!/bin/bash
# Settings, Additional drivers in every state with a stand-in assistant,
# headless, no VM (lab/drivers/page.sh): the reasons, the steps, the
# trial, the fallback, an older assistant, a change picked up after the
# shell restarted. The install itself, the key and MokManager need the
# Secure Boot VM (README.md).
#
#   lab/drivers/page-run.sh [OUTDIR]       (default: build/drivers-page)
#   GO_ROOT=/path/to/go1.27.4 lab/drivers/page-run.sh   (a Go toolchain for
#       the build, mounted read only, when the image's Go is older)
#   IMG=localhost/other:44 lab/drivers/page-run.sh
#
# Needs podman and the dev image. No network; the container is removed at
# the end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/drivers-page}")
mkdir -p "$out"
name=basalt-drivers-page-$$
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
# The report's refresh unit is what tells the shell that the assistant
# has basalt drivers (internal/assistant: unitInstalled).
podman exec -u root "$name" bash -c 'mkdir -p /etc/systemd/system && touch /etc/systemd/system/basalt-drivers-refresh.service'
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/drivers/page.sh
