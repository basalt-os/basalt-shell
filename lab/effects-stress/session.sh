#!/bin/bash
# Inside the effects-stress container (run.sh): build and install the tree
# mounted at /src, then start SwayFX headless under gdb with two outputs
# at different scales, GLES2 on the GPU run.sh passed in (SwayFX's effects
# render as on a desktop), and the daemon told the hardware is strong
# enough for effects. Waits until the shell UI answers on its IPC.
set -euo pipefail
export XDG_RUNTIME_DIR=/tmp/xdg
mkdir -p "$XDG_RUNTIME_DIR" && chmod 700 "$XDG_RUNTIME_DIR"
rm -rf /tmp/src /tmp/stage
cp -r /src /tmp/src
make -s -C /tmp/src build >/dev/null
make -s -C /tmp/src install DESTDIR=/tmp/stage PREFIX=/usr SYSCONFDIR=/etc >/dev/null
share=/tmp/stage/usr/share/basalt-shell
export PATH=/tmp/stage/usr/bin:$PATH BASALT_SHELL_DATA=$share LANG=en_US.UTF-8
# What basalt-session headless sets, except the renderer, the output count
# and the "weak hardware" switch: effects on, as on a desktop with a GPU.
export WLR_BACKENDS=headless WLR_LIBINPUT_NO_DEVICES=1 WLR_HEADLESS_OUTPUTS=2
export WLR_RENDERER=gles2 QT_QUICK_BACKEND=software
export BASALT_HEADLESS=1 BASALT_SHELL_WEAK=${BASALT_SHELL_WEAK:-0}
# The lab's driver takes the UI's role to apply the theme (the "Reload
# themes" button of Settings): only in this container.
export BASALT_SHELL_UI_CHECK=insecure
export BASALT_SHELL_SOCKET=$XDG_RUNTIME_DIR/basalt-shell-headless/shell.sock
export BASALT_SHELL_STATE_DIR=/tmp/state/basalt-shell-headless
export BASALT_SHELL_COMPOSITOR=sway XDG_CURRENT_DESKTOP=sway:Basalt XDG_SESSION_DESKTOP=sway
conf=$XDG_RUNTIME_DIR/effects-sway.conf
cat >"$conf" <<CONF
include $share/sway/config
output HEADLESS-1 resolution 1600x1000 position 0 0 scale 1
output HEADLESS-2 resolution 1600x1000 position 1600 0 scale 1.5
CONF
# gdb prints the backtrace when the compositor dies; a clean exit leaves
# "No stack." there.
nohup dbus-run-session -- gdb -q -batch -nx \
  -ex 'set pagination off' -ex 'set confirm off' -ex 'handle SIGPIPE nostop noprint pass' \
  -ex 'handle SIGUSR1 nostop noprint pass' -ex 'handle SIGUSR2 nostop noprint pass' \
  -ex run -ex 'echo \n=== backtrace\n' -ex bt -ex 'echo \n=== frame 1\n' -ex 'frame 1' -ex 'info args' -ex 'info locals' \
  -ex 'echo \n=== layer surface\n' -ex 'frame 2' -ex 'print layer_surface->layer_surface->namespace' \
  -ex 'print layer_surface->blur_enabled' -ex 'print layer_surface->blur_ignore_transparent' \
  -ex 'echo \n=== full\n' -ex 'bt full' \
  --args sway --unsupported-gpu -c "$conf" >/tmp/sway-gdb.log 2>&1 &
for _ in $(seq 1 240); do
  if [ -S "$XDG_RUNTIME_DIR/wayland-1" ] && WAYLAND_DISPLAY=wayland-1 basalt-shell-ui ipc call shell surfaces >/dev/null 2>&1; then
    echo "session up"
    exit 0
  fi
  sleep 0.5
done
echo "session did not come up" >&2
tail -60 /tmp/sway-gdb.log >&2
exit 1
