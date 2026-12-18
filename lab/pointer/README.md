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

The pointer staying where the person put it (docs/design.md, "The
pointer stays where the person put it") is checked headless, in the dev
container, on two outputs laid out like a laptop at 150 % with a monitor
at 100 % to its right:

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container, `lab/keyboard/session.sh` (build, install, `basalt-session headless`) and `still.sh`, removes the container |
| `still.sh` | in the container: clicks (sway's seat cursor; a virtual pointer for a drag) on the dock, the panel's window list, title bars, the window menu, a test window's own maximize, restore and minimize, shell surfaces closed with Escape and by a click outside, a window on the other output closing by itself; after each, the pointer must be where the click put it |
| `where/` | `where`: prints the output and position the pointer is at, from a transparent overlay on every output (sway's IPC has no request for it) |

```sh
lab/pointer/run.sh build/pointer
MOUSE_WARPING=output lab/pointer/run.sh build/pointer   # sway's default warping: the checks fail
GO_ROOT=$HOME/sdk/go1.27.4 lab/pointer/run.sh build/pointer
```

What it cannot show: SwayFX (the container has Fedora's sway; the
warping code is the same in both), a real monitor's scale and a hardware
cursor.

The mouse and touchpad VM run:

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
