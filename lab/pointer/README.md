# Lab: mouse and touchpad

Settings, Mouse and touchpad, quick settings' Touchpad tile, the touchpad
keys and the way back when the touchpad is off (docs/design.md, "Mouse and
touchpad"), against real input devices: the kernel's uinput makes a
touchpad and a mouse that libinput and sway see as hardware. Nothing here
is installed by a package.

| File | What |
|---|---|
| `vinput/` | `vinput touchpad` or `vinput mouse`: a uinput clickpad ("Basalt Lab Touchpad", two fingers, 100 by 60 mm) or a relative mouse ("Basalt Lab Mouse"), held until the program is stopped (root, `/dev/uinput`) |
| `vm.sh` | as root in a lab VM with SELinux enforcing (the VM of `lab/network`: `run-net-vm.sh`, `vm-prep.sh`, `dev-install.sh`, the `basalt_agent_base` and `basalt_shell` modules loaded, a session of the person `basalt` on sway): the tile, XF86TouchpadToggle through sway's own binding, a mouse plugged in and out, the notice when no pointing device is left, the session start keeping the touchpad on without a mouse, Settings driven with the keyboard and checked on sway's side (`get_inputs`), nothing written into the person's sway config, what agents read and do, and the AVC denials of the run |

```sh
# on the build host: go build -o vinput ./lab/pointer/vinput
# in the lab VM, as root:
bash vm.sh /root/out/pointer /usr/local/bin/vinput
```

What the container labs cannot show: a headless sway has no touchpad, so
`lab/keyboard` and `lab/dock` see the page without one; the unit tests in
`internal/pointer`, `internal/compositor/sway` and `internal/shell`
(pointer_test.go) cover the rules with sway's own `get_inputs` output of a
laptop (a touchpad, its own pointer interface, a USB mouse and its
keyboard interface).

Not covered: niri (its include is covered by unit tests; niri lists no
input devices over IPC), a real laptop's touchpad key (the lab presses
the XF86TouchpadToggle keysym with wtype, which goes through the same
binding), and a touchpad's physical feel (speed, tap timing).
