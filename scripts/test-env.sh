#!/usr/bin/env bash
# Runs a command (the Go tests) away from the session it is started from:
# a fake HOME and runtime directory, no D-Bus session or system bus
# address, no compositor, Wayland, X11, shell or gate socket. The Go
# toolchain's own settings (cache, module cache, toolchain) are kept.
# internal/host refuses the machine's programs and sockets in tests
# anyway; this keeps the environment the tests read the same on a
# developer's desktop as in CI (CONTRIBUTING.md, Tests).
#
#   scripts/test-env.sh go test ./...
set -euo pipefail
go=${GO:-go}
keep=()
for v in GOCACHE GOMODCACHE GOPATH GOTOOLCHAIN GOFLAGS GOPROXY GONOSUMDB GOPRIVATE; do
  keep+=("$v=$("$go" env "$v")")
done
home=$(mktemp -d "${TMPDIR:-/tmp}/basalt-test-home.XXXXXX")
trap 'rm -rf "$home"' EXIT
mkdir -m 700 "$home/run"
unset_vars=()
for v in DBUS_SESSION_BUS_ADDRESS DBUS_SYSTEM_BUS_ADDRESS SWAYSOCK NIRI_SOCKET WAYLAND_DISPLAY DISPLAY \
  BASALT_SHELL_SOCKET BASALT_GATE_SOCKET GREETD_SOCK XDG_CONFIG_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_CACHE_HOME \
  XDG_DATA_DIRS XDG_CURRENT_DESKTOP XDG_SESSION_TYPE BASALT_SHELL_DATA; do
  unset_vars+=(-u "$v")
done
env "${unset_vars[@]}" HOME="$home" XDG_RUNTIME_DIR="$home/run" "${keep[@]}" "$@"
