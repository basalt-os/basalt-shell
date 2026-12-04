#!/bin/bash
# Lab only, as root in the VM: show basalt-drivers-refresh.service (and
# nothing else) a fake NVIDIA GeForce RTX 4060 Laptop GPU (10de:28a0, not
# the boot display), through a bind mount over /sys/bus/pci/devices in
# that unit alone. The driver itself finds no GPU, so its trial falls back
# with the reason "no NVIDIA GPU that this driver supports was found".
#   fake-gpu.sh install | remove
set -euo pipefail
case "${1:?install or remove}" in
  install)
    cat > /usr/local/sbin/basalt-lab-fakegpu <<'EOS'
#!/bin/bash
set -e
d=/run/basalt-lab-fakegpu
[ -d $d ] && exit 0
mkdir -p $d
for x in /sys/bus/pci/devices/*; do ln -s "$(readlink -f "$x")" "$d/$(basename "$x")"; done
f=$d/0000:7f:00.0; mkdir $f
echo 0x030200 >$f/class; echo 0x10de >$f/vendor; echo 0x28a0 >$f/device; echo 0 >$f/boot_vga
EOS
    chmod 755 /usr/local/sbin/basalt-lab-fakegpu
    printf '%s\n' '[Unit]' 'Description=Lab only: fake NVIDIA GPU for the drivers report' 'Before=basalt-drivers-refresh.service' \
      '[Service]' 'Type=oneshot' 'RemainAfterExit=yes' 'ExecStart=/usr/local/sbin/basalt-lab-fakegpu' '[Install]' 'WantedBy=multi-user.target' \
      > /etc/systemd/system/basalt-lab-fakegpu.service
    mkdir -p /etc/systemd/system/basalt-drivers-refresh.service.d
    printf '%s\n' '[Unit]' 'Requires=basalt-lab-fakegpu.service' 'After=basalt-lab-fakegpu.service' \
      '[Service]' 'BindReadOnlyPaths=/run/basalt-lab-fakegpu:/sys/bus/pci/devices' \
      > /etc/systemd/system/basalt-drivers-refresh.service.d/50-basalt-lab-fakegpu.conf
    systemctl daemon-reload
    systemctl enable --now basalt-lab-fakegpu.service ;;
  remove)
    systemctl disable --now basalt-lab-fakegpu.service || true
    rm -f /etc/systemd/system/basalt-lab-fakegpu.service /etc/systemd/system/basalt-drivers-refresh.service.d/50-basalt-lab-fakegpu.conf \
      /usr/local/sbin/basalt-lab-fakegpu
    systemctl daemon-reload ;;
esac
