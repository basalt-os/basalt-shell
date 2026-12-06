#!/bin/bash
# Lab VM for the network (VPN, Wi-Fi, the secret agent) and the login
# screen's display layout: Fedora 44 Cloud as a base (a copy of the cloud
# image, then a qcow2 overlay on it), cloud-init for the first user and
# SSH, two virtual displays (virtio-vga with two heads, no GPU), no TPM.
# Everything lives under NET_TOP; nothing else on the host is touched.
#
#   lab/network/run-net-vm.sh create CLOUD_IMAGE.qcow2 SSH_PUBKEY
#   lab/network/run-net-vm.sh start
#   lab/network/run-net-vm.sh stop          ACPI shutdown
#   lab/network/run-net-vm.sh kill          stop QEMU (its own unit only)
#   lab/network/run-net-vm.sh monitor CMD   one QEMU monitor command
#
# Settings (environment): NET_TOP (default: current directory), NET_VNC
# (VNC display number, default 87), NET_SSH (SSH port forwarded on
# 127.0.0.1, default 2287), NET_NAME (default basalt-net-vm).
set -euo pipefail
top=${NET_TOP:-$(pwd)}
vm=$top/vm
name=${NET_NAME:-basalt-net-vm}
vnc=${NET_VNC:-87}
ssh_port=${NET_SSH:-2287}

create() {
  local image=$1 pubkey=$2
  mkdir -p "$vm"
  [ -e "$vm/disk.qcow2" ] && { echo "$vm/disk.qcow2 exists" >&2; exit 1; }
  # A copy of the cloud image: the overlay's backing file is ours.
  cp "$image" "$vm/base.qcow2"
  chmod 0444 "$vm/base.qcow2"
  qemu-img create -q -f qcow2 -F qcow2 -b "$vm/base.qcow2" "$vm/disk.qcow2" 40G
  [ -s "$top/user.pass" ] || { head -c 12 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 12 >"$top/user.pass"; chmod 0600 "$top/user.pass"; }
  [ -s "$top/display.pass" ] || { head -c 12 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 8 >"$top/display.pass"; chmod 0600 "$top/display.pass"; }
  cat >"$vm/user-data" <<UD
#cloud-config
hostname: basalt-net-vm
users:
  - name: basalt
    gecos: Basalt lab
    groups: [wheel]
    shell: /bin/bash
    lock_passwd: false
    ssh_authorized_keys: ["$(cat "$pubkey")"]
  - name: root
    ssh_authorized_keys: ["$(cat "$pubkey")"]
chpasswd:
  expire: false
  users:
    - {name: basalt, password: $(cat "$top/user.pass"), type: text}
growpart: {mode: auto, devices: ["/"]}
UD
  printf 'instance-id: %s\nlocal-hostname: basalt-net-vm\n' "$name" >"$vm/meta-data"
  cloud-localds "$vm/seed.iso" "$vm/user-data" "$vm/meta-data"
  chmod 0600 "$vm/user-data"
  echo "created $vm"
}

# QEMU options are comma separated by design.
# shellcheck disable=SC2054
start() {
  systemd-run --user --unit="$name" --collect \
    qemu-system-x86_64 -name "$name" \
      -machine q35,accel=kvm -cpu host -smp 4 -m 6144 \
      -drive file="$vm/disk.qcow2",if=virtio,format=qcow2,discard=unmap \
      -drive file="$vm/seed.iso",if=virtio,format=raw,readonly=on \
      -device virtio-vga,max_outputs=2,xres=1920,yres=1200 -display none \
      -vnc "127.0.0.1:$vnc,password=on" \
      -device virtio-tablet-pci -device virtio-keyboard-pci \
      -netdev "user,id=n0,hostfwd=tcp:127.0.0.1:$ssh_port-:22" \
      -device virtio-net-pci,netdev=n0 \
      -monitor unix:"$vm/monitor.sock",server,nowait \
      -serial file:"$vm/serial.log"
  for _ in $(seq 20); do [ -S "$vm/monitor.sock" ] && break; sleep 0.5; done
  monitor "set_password vnc $(head -c 8 "$top/display.pass")" >/dev/null
  echo "started $name: VNC 127.0.0.1:$((5900 + vnc)), SSH 127.0.0.1:$ssh_port"
}

monitor() {
  python3 - "$vm/monitor.sock" "$1" <<'PY'
import socket, sys, time
s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); time.sleep(0.3); s.recv(4096)
s.sendall((sys.argv[2] + "\n").encode()); time.sleep(1); print(s.recv(65536).decode(errors="replace")); s.close()
PY
}

case "${1:-}" in
  create) create "$2" "$3" ;;
  start) start ;;
  stop) monitor system_powerdown || true ;;
  kill) systemctl --user stop "$name" ;;
  monitor) monitor "$2" ;;
  *) sed -n '2,17p' "$0"; exit 2 ;;
esac
