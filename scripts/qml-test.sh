#!/usr/bin/env bash
# The shell's QML tests (shell/tests/qml), run under Quickshell offscreen.
# Quickshell loads files from its configuration's directory only, so each
# test runs from a temporary copy of shell/ with the test next to the
# shell's QML. A test prints PASS and FAIL lines and "DONE ok" at its end.
#   scripts/qml-test.sh
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
qs=$(command -v quickshell || command -v qs || true)
if [[ -z "$qs" ]]; then
  echo "quickshell not found: QML tests skipped" >&2
  [[ -z "${CI:-}" ]] || exit 1
  exit 0
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
for t in "$root"/shell/tests/qml/*.qml; do
  name=$(basename "$t")
  rm -rf "$tmp/shell" "$tmp/run"
  cp -r "$root/shell" "$tmp/shell"
  cp "$t" "$tmp/shell/$name"
  mkdir -p "$tmp/run"
  out=$(cd "$tmp" && env QT_QPA_PLATFORM=offscreen XDG_RUNTIME_DIR="$tmp/run" HOME="$tmp" \
    BASALT_SHELL_SOCKET="$tmp/run/none.sock" BASALT_TEST_LOCALE_DIR="$root/locale" timeout 120 "$qs" -p "$tmp/shell/$name" 2>&1) || true
  printf '%s\n' "$out" | grep -oE '(PASS|FAIL|DONE) .*' || true
  if ! printf '%s\n' "$out" | grep -q 'DONE ok'; then
    fail=1
    echo "$name: failed" >&2
    printf '%s\n' "$out" | grep -E 'ERROR|WARN' | head -20 >&2 || true
  fi
done
exit "$fail"
