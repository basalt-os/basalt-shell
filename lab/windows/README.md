# Lab: windows

Where windows are, where the pointer lands in them, and what applications
ask for them. Nothing here is installed by a package.

| File | What |
|---|---|
| `wlprobe/` | the test window: a Wayland client without dependencies that draws a pattern encoding its own coordinates, prints every pointer event and configure as JSON, and asks for what applications ask for (maximize, minimize, the window menu, dialogs, its own size). Kinds: title bar by the compositor, its own with a shadow margin (GTK, Qt), its own on a subsurface (foot, libdecor), none |
| `wl.py` | sway's IPC, screenshots, the virtual pointer (`lab/screenshot/input`) and `pointer_error()`: how far what is drawn under the pointer is from what the application is told |
| `windows.py` | the checks, in a running session |
| `ci.sh` | Fedora's sway, headless on the CPU, with the daemon alone: the checks that need no GPU (part of `scripts/ci/check.sh`) |
| `vm.sh` | in a VM with a virtual display: the whole shell on SwayFX |

The checks:

- a, the pointer: in every kind of window, as opened, maximized, snapped,
  on the grid and restored, on an output at 150 % and one at 100 %, the
  point drawn under the pointer is the point the application gets, within
  one pixel.
- b, the places: no part of a placed window, as sway reports it and as it
  is drawn, is outside the work area, and the application has the size
  sway says. Also with applications that resize in whole cells, have a
  largest size, or keep theirs.
- c, the requests (SwayFX 0.6-3 of Basalt OS): an application's maximize,
  minimize and window menu change the shell's state, it is told, and a
  background window does not take the keyboard.
- d, the dialogs: they keep the size they ask for (no stale size in a
  configure, no leaked state), can resize themselves, and with that SwayFX
  open over their window, are not placed by the shell, stay above their
  window and resize from outside their edges.
- e, the pointer stays: the shell focusing a window on the other output
  (what a click on the dock or a notification does) and that window
  closing leave the pointer where it was (`lab/pointer/where` reads it;
  `lab/pointer/run.sh` covers the whole shell's clicks).
- f, restored where it was: a window minimized on the second output, while
  that output has moved on to another workspace and the focus is on the
  first output, comes back to its own workspace and output, at its place
  and focused. With the shell UI (`vm.sh`) the restore is a click on its
  entry in the panel's window list; headless, the daemon's
  window.set_state.

```sh
lab/windows/ci.sh                     # a headless sway, about a minute
FULL=1 lab/windows/ci.sh              # every kind and state
lab/windows/vm.sh                     # inside a VM: SwayFX and the shell UI
SWAY=/path/to/sway lab/windows/vm.sh  # another build of it
```

scenefx, SwayFX's renderer, draws only on a DRM device. A VM without a GPU
is enough: QEMU's `virtio-gpu-pci,max_outputs=2` with Mesa's llvmpipe, and
sway on its KMS output (the DRM backend; the headless backend cannot
allocate buffers there). `vm.sh` forces the second connector on.

What it cannot show: hardware cursors, a real GPU's driver, and each
toolkit's own behavior (GTK, Qt, Chromium, Electron and Java were measured
by hand with the same pattern).
