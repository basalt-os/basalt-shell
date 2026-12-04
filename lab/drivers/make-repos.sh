#!/bin/bash
# Lab copies of the basalt-nonfree-testing repository as scenario variants
# (full, missing, nomodule, newer), read from obpkg.org and checked against
# the OpenBasalt release key, with their metadata signed by a throwaway lab
# key made here (never the release key). Runs in a throwaway container.
#   make-repos.sh DIR       (serve DIR afterwards, for example with
#                            python3 -m http.server --directory DIR)
set -euo pipefail
out=${1:?output directory}
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$out"
podman run --rm --network=host --security-opt label=disable -v "$out:/w" -v "$here/repos-inner.sh:/inner.sh:ro" \
  registry.fedoraproject.org/fedora:44 bash /inner.sh "$(id -u):$(id -g)"
