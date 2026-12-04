#!/bin/bash
# The crash notice, end to end on this host (README.md): three crashes of
# a test component, one notice, the sheet's text, Save only.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(readlink -f "${1:-build/crash-notice}")
GO=${GO:-go}
mkdir -p "$out"
work=$(mktemp -d)
daemon_pid=""
cleanup() {
  [ -n "$daemon_pid" ] && kill "$daemon_pid" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT
command -v coredumpctl >/dev/null || { echo "needs systemd-coredump" >&2; exit 2; }

echo "build the daemon"
GOFLAGS=-buildvcs=false "$GO" build -o "$work/basalt-shelld" ./cmd/basalt-shelld

# The last look: now (older crashes of this account are not part of it).
state=$work/state
mkdir -p "$state/basalt/reports"
printf '{"checked":"%s","signatures":{}}\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$state/basalt/reports/state.json"
sleep 1

echo "crash the test component three times"
cp /usr/bin/sleep "$work/basalt-voiced"
for i in 1 2 3; do
  "$work/basalt-voiced" 300 &
  p=$!
  sleep 0.5
  kill -SEGV "$p"
  wait "$p" 2>/dev/null || true
done
# systemd-coredump writes its entries a moment later.
for _ in $(seq 1 30); do
  n=$(journalctl -q --no-pager -o cat --since=-2min MESSAGE_ID=fc2e22bc6ee647b6b90729ab34a250b1 COREDUMP_EXE="$work/basalt-voiced" 2>/dev/null | grep -c "dumped core" || true)
  [ "$n" -ge 3 ] && break
  sleep 1
done
echo "coredump entries: $n"

echo "start the daemon"
export XDG_RUNTIME_DIR=$work/run XDG_STATE_HOME=$state XDG_CONFIG_HOME=$work/config
mkdir -p "$XDG_RUNTIME_DIR" && chmod 700 "$XDG_RUNTIME_DIR"
env -u WAYLAND_DISPLAY -u SWAYSOCK -u NIRI_SOCKET \
  BASALT_SHELL_THEMES="$PWD/themes" BASALT_SHELL_COMPOSITOR=fake BASALT_SHELL_SOCKET="$work/run/shell.sock" BASALT_SHELL_STATE_DIR="$work/shellstate" \
  BASALT_SHELL_UI_CHECK=insecure BASALT_SHELL_CRASH_NOTICE=1 BASALT_HEADLESS=1 BASALT_SHELL_NETWORK=0 BASALT_SHELL_BLUETOOTH=0 \
  BASALT_SHELL_VOICE=0 BASALT_SHELL_MODELS=0 BASALT_SHELL_SKILLS=0 BASALT_SHELL_LEDGER=0 \
  "$work/basalt-shelld" >"$out/daemon.log" 2>&1 &
daemon_pid=$!
python3 -I lab/crash-notice/ui.py "$work/run/shell.sock" "$out" "$(hostname)" "$(id -un)" "$HOME"
