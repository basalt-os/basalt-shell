#!/bin/bash
# Inside the dev container: a private dbus-daemon (the lab's "system bus")
# and the fake BlueZ on it, before the session starts. Commands for the
# fake go to the FIFO /tmp/btbus/cmd (lab/bluetooth/fakebluez).
set -euo pipefail
mkdir -p /tmp/btbus /tmp/btbuild
cd /src
go build -o /tmp/btbuild/fakebluez ./lab/bluetooth/fakebluez
cat >/tmp/btbus/bus.conf <<'C'
<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>system</type>
  <listen>unix:path=/tmp/btbus/bus</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*"/>
    <allow receive_sender="*"/>
    <allow own="*"/>
  </policy>
</busconfig>
C
nohup dbus-daemon --config-file=/tmp/btbus/bus.conf --nofork --nopidfile >/tmp/btbus/bus.log 2>&1 &
for _ in $(seq 1 100); do [ -S /tmp/btbus/bus ] && break; sleep 0.1; done
rm -f /tmp/btbus/cmd && mkfifo /tmp/btbus/cmd
# A writer that never closes keeps the FIFO open for the fake.
nohup sleep infinity >/tmp/btbus/cmd &
nohup /tmp/btbuild/fakebluez -bus unix:path=/tmp/btbus/bus </tmp/btbus/cmd >/tmp/btbus/fake.log 2>&1 &
for _ in $(seq 1 100); do grep -q ready /tmp/btbus/fake.log 2>/dev/null && break; sleep 0.1; done
grep -q ready /tmp/btbus/fake.log || { cat /tmp/btbus/fake.log >&2; exit 1; }
echo "fake BlueZ up"
