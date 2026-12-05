#!/bin/bash
# Everyday answers, the voice's refusals, the dictation card and Settings,
# Voice in one language, in a container with systemd as init: see
# lab/answers/README.md.
#
#   lab/answers/run.sh ASSISTANT_DIR [OUTDIR]   (default OUTDIR: build/answers)
#
# ASSISTANT_DIR holds `basalt` built from basalt-os
# (packages/basalt-assistant, cmd/basalt) and its Portuguese catalog in
# locale/pt_BR/LC_MESSAGES/basalt-assistant.mo (msgfmt of po/pt_BR.po).
# The shell is built here with make (Go from the dev image, or GO_ROOT),
# then installed in the container. Needs podman; the container has no
# network and is removed at the end.
set -euo pipefail
cd "$(dirname "$0")/../.."
asst=$(readlink -f "${1:?usage: lab/answers/run.sh ASSISTANT_DIR [OUTDIR]}")
out=$(readlink -f "${2:-build/answers}")
mkdir -p "$out" build/answers-stage
base=${BASE:-localhost/basalt-shell-dev:44}
panel=${PANEL_IMG:-localhost/basalt-panel-sd:44}
img=${IMG:-localhost/basalt-answers-sd:44}
name=basalt-answers-test-$$
podman image exists "$base" || podman build -t "$base" -f scripts/dev/Containerfile scripts/dev
podman image exists "$panel" || podman build --build-arg BASE="$base" -t "$panel" -f lab/panel/Containerfile lab/panel
podman image exists "$img" || podman build --build-arg BASE="$panel" -t "$img" -f lab/answers/Containerfile lab/answers
stage=$(readlink -f build/answers-stage)
# The build, as the person who runs the lab (the files stay theirs).
podman run --rm --userns=keep-id --security-opt label=disable -v "$PWD:/src:ro" -v "$stage:/stage" \
  -e HOME=/tmp -e GOTOOLCHAIN="${GOTOOLCHAIN:-auto}" -e GOFLAGS=-buildvcs=false "$base" \
  bash -c 'cp -r /src /tmp/b && rm -rf /stage/* && make -s -C /tmp/b build && make -s -C /tmp/b install DESTDIR=/stage PREFIX=/usr SYSCONFDIR=/etc'
cleanup() { podman rm -f -t 5 "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
podman run -d --name "$name" --systemd=always --network none --security-opt label=disable \
  --cap-add=SYS_NICE --shm-size=512m -v "$PWD:/src:ro" -v "$stage:/stage:ro" -v "$asst:/assistant:ro" -v "$out:/out:rw" \
  "$img" >/dev/null
for _ in $(seq 1 60); do
  podman exec "$name" test -S /run/user/1000/systemd/private 2>/dev/null && break
  sleep 0.5
done
podman exec "$name" bash /src/lab/answers/answers.sh
