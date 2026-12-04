#!/bin/bash
# Settings, Snapshots with a stand-in system assistant, headless, no VM
# (lab/snapshots/page.sh): every state of the page, the agent's coarse
# view, and the changes driven by keyboard through Settings and the
# shell's confirmation sheet (take a snapshot, delete, clean up, roll
# back, the restart confirmation). The real snapshots, sizes and the
# rollback need a Basalt OS VM on btrfs (README.md).
#
#   lab/snapshots/page-run.sh [OUTDIR]       (default: build/snapshots-page)
#   GO_ROOT=/path/to/go1.27.4 lab/snapshots/page-run.sh   (a Go toolchain for
#       the build, mounted read only, when the image's Go is older)
#   IMG=localhost/other:44 lab/snapshots/page-run.sh
#
# Needs podman and the dev image. No network; the container is removed at
# the end.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/snapshots-page}")
mkdir -p "$out"
name=basalt-snapshots-page-$$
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
# The report unit tells the shell that the assistant has the page's
# commands, the apply unit that it can apply from the desktop
# (internal/assistant: unitInstalled).
podman exec -u root "$name" bash -c 'mkdir -p /etc/systemd/system && touch /etc/systemd/system/basalt-snapshots-report@.service /etc/systemd/system/basalt-apply@.service'
podman exec -e PATH="$path" -e GOTOOLCHAIN=local "$name" bash /src/lab/snapshots/page.sh
