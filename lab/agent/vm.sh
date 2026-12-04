#!/bin/bash
# Agents driving the desktop through MCP, in a lab VM with SELinux
# enforcing and the basalt_agent_base and basalt_shell modules loaded (the
# VM of lab/network: run-net-vm.sh, vm-prep.sh, dev-install.sh; mousepad
# installed; a desktop session of the person "basalt").
# Run as root in the VM:  bash vm.sh SRC OUTDIR
# Adds two lab desktop entries for the person (a window whose app id is
# not its desktop id, and a program that opens no window), runs agents.py
# as the person, then checks the AVC denials of the run. Exit status 1
# when a check fails.
set -uo pipefail
src=${1:?source tree}
out=${2:-/tmp/agent-vm}
mkdir -p "$out"
uid=$(id -u basalt)
rt=/run/user/$uid
start=$(date '+%x %H:%M:%S')
fails=0
swaysock() { echo "$rt/sway-ipc.$uid.$(pgrep -u basalt -x sway | head -1).sock"; }
P() { runuser -u basalt -- env XDG_RUNTIME_DIR="$rt" WAYLAND_DISPLAY=wayland-1 SWAYSOCK="$(swaysock)" DBUS_SESSION_BUS_ADDRESS="unix:path=$rt/bus" HOME=/home/basalt LANG=en_US.UTF-8 "$@"; }

[ "$(getenforce)" = Enforcing ] && echo "PASS SELinux enforcing" || { echo "FAIL SELinux is not enforcing"; fails=$((fails + 1)); }

# The lab's window: a small GTK 4 program whose app id (lab-window) is not
# its desktop id (a plan does not launch terminals).
rpm -q python3-gobject gtk4 >/dev/null 2>&1 || dnf -y -q install python3-gobject gtk4 >/dev/null 2>&1
cat >/usr/local/bin/lab-window <<'PY'
#!/usr/bin/python3
import gi
gi.require_version("Gtk", "4.0")
from gi.repository import GLib, Gio, Gtk
GLib.set_prgname("lab-window")
app = Gtk.Application(flags=Gio.ApplicationFlags.NON_UNIQUE)
def activate(a):
    w = Gtk.ApplicationWindow(application=a, title="lab-window")
    w.set_default_size(420, 300)
    w.set_child(Gtk.Label(label="lab window"))
    w.present()
app.connect("activate", activate)
app.run(None)
PY
chmod 755 /usr/local/bin/lab-window
# The lab's applications: like Google Chrome (desktop id
# com.google.Chrome, windows with the app id google-chrome), and one that
# never opens a window.
apps=/home/basalt/.local/share/applications
install -d -o basalt -g basalt "$apps"
cat >"$apps/org.example.LabWindow.desktop" <<'D'
[Desktop Entry]
Type=Application
Name=Lab Window
Exec=/usr/local/bin/lab-window
StartupWMClass=lab-window
D
cat >"$apps/org.example.NoWindow.desktop" <<'D'
[Desktop Entry]
Type=Application
Name=Lab No Window
Exec=/usr/bin/true
D
chown basalt:basalt "$apps"/*.desktop
sleep 11 # the daemon reads the desktop entries again after 10 s

# The person runs the agent (and answers its requests).
install -m 0755 "$src/lab/agent/agents.py" /tmp/lab-agents.py
for mode in ${MODES:-plan pinned window hidden control surfaces stop restart}; do
  echo "== $mode"
  P python3 /tmp/lab-agents.py "$mode" || fails=$((fails + 1))
  for f in /tmp/agent-*.png; do [ -f "$f" ] && mv "$f" "$out/"; done
done

echo "== SELinux"
den=$(ausearch -m avc -ts "$start" 2>/dev/null | grep -E 'basalt_(shell|shell_ui|settings|agent)' | grep -c 'avc:')
if [ "$den" = 0 ]; then echo "PASS no AVC denials for the shell's and the agents' domains during the run"
else echo "FAIL $den AVC denials"; ausearch -m avc -ts "$start" | grep -E 'basalt_' | tail -5; fails=$((fails + 1)); fi
ps -eZ | grep -E 'basalt-shell( |$)|basalt-shelld|quickshell' | awk '{print "  " $1, $NF}' | sort -u
exit $((fails > 0))
