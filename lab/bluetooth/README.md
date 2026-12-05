# Lab: Bluetooth

The panel's Bluetooth item, quick settings' tile and its list, the
popover, Settings, Bluetooth and the pairing sheet (docs/design.md,
"Bluetooth"). There is no radio in either run. Nothing here is installed
by a package.

| File | What |
|---|---|
| `fakebluez/` | the fake BlueZ (`internal/bluez/fakebluez`) as a program on a private bus: an adapter, paired headphones with a battery, a paired mouse out of range, nearby devices for each pairing method (number to compare, passkey to type, PIN, code to type on the device); `incoming`, `service` and `battery` on its standard input play a device asking by itself |
| `run.sh` | on the host: a dev container with a private dbus-daemon as the "system bus" and the fake on it (`fake-up.sh`), the session (`lab/keyboard/session.sh`, the pairing agent asked for with `BASALT_SHELL_BLUETOOTH_AGENT=1`, since a headless session has no person to ask), then `bluetooth.sh` |
| `bluetooth.sh` | in the container: what agents read and may not do, the tile and its list (Menu key), the popover, Settings with the keyboard: pairing with each method through the shell's sheet (opens on Cancel; Return in an empty code field does nothing), a device asking to pair and a service asked by an untrusted device (both refused with Return or Escape), forget (asked first), off and on, no code in the activity log |
| `vm.sh` | as root in a lab VM with SELinux enforcing (as `lab/pointer`): the kernel's virtual controller (`hci_vhci`) with BlueZ's emulator `btvirt` makes two controllers that hear each other, under a real bluetoothd: the shell without bluetoothd, the agent registering when it starts, power, airplane mode (only the Bluetooth radio unblocked), a scan, pairing with numeric comparison through the shell's sheet (both controllers ask the session's agent), trusted after pairing, connect, forget, what agents read, no code in any log, and the AVC denials of the run |

```sh
lab/bluetooth/run.sh build/bluetooth
GO_ROOT=$HOME/sdk/go1.27.4 lab/bluetooth/run.sh build/bluetooth
# lab VM, as root (btvirt from BlueZ's sources, below):
bash vm.sh /root/out/bluetooth /usr/local/bin/btvirt
```

Fedora does not package `btvirt`. In the VM: BlueZ's release tarball
(the version Fedora ships, 5.88), `./configure --enable-testing
--disable-obex --disable-mesh --disable-cups --disable-manpages
--disable-client` and `make emulator/btvirt` (glib2-devel, dbus-devel,
systemd-devel, readline-devel).

Not covered with a real stack: a device's battery (org.bluez.Battery1
needs a device that reports one; btvirt's controllers have no profiles,
the fake covers it), audio and input profiles (connecting two controllers
of one bluetoothd), passkey, PIN and display pairing (the fake covers
them; btvirt's emulated controllers pair with numeric comparison), and a
real radio's range.
