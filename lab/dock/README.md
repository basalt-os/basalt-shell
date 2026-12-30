# Lab: the dock

The dock driven by pointer and keyboard, headless, in a container: no VM,
no GPU, no network. Nothing here is installed by a package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway, Quickshell, wtype, grim, jq, Node), runs the JavaScript tests of the dock and the launcher, `lab/keyboard/session.sh` (build, install, `basalt-session headless`) and `dock.sh`, removes the container |
| `dock.sh` | in the container: clicks on the dock's icons (sway's seat cursor at the centers `ipc call shell dockIcons` gives), the menu, a drag, Super+Alt+1, Ctrl+Alt+Tab, Settings, Dock with the keyboard (auto hide, left, right, one display), a second output at another scale; after each step sway's IPC and `basalt-shell ctl dock.state` say what happened |
| `basalt-windows-vm.sh` | in a lab VM (the live desktop image, or a Basalt desktop with the installer GUI), as root: opens the installer from its dock icon and Settings from the shell, both Quickshell windows that say `org.quickshell`, and checks that each icon holds its own window (`dock.state`), that the daemon names each window's application (`app`), the name beside each icon under the pointer (`ipc call shell dockTip`), that a click on each icon focuses its own window without starting a second program, and that the run logged no AVC denial |
| `vpointer/` | a drag with a virtual pointer (the daemon's own `internal/wlvirt`): sway's seat cursor commands send no motion to a client while a button is held |

```sh
lab/dock/run.sh build/dock
GO_ROOT=$HOME/sdk/go1.27.4 lab/dock/run.sh build/dock   # when the image's Go is older than go.mod's
```

Screenshots go to `OUTDIR/dock-*.png`, the session's log to
`OUTDIR/dock-session.log`.

```sh
bash basalt-windows-vm.sh /tmp/basalt-windows   # in the VM, as root
```

What a headless sway cannot show: niri (the run uses sway only), a
touchpad, Flatpak and XWayland applications (none in the image; their
matching is covered by the unit tests in `internal/dock`), and a real
monitor's scale (the outputs here are headless ones set to 150 % and
100 %).
