# Lab: the dock

The dock driven by pointer and keyboard, headless, in a container: no VM,
no GPU, no network. Nothing here is installed by a package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway, Quickshell, wtype, grim, jq, Node), runs the JavaScript tests of the dock and the launcher, `lab/keyboard/session.sh` (build, install, `basalt-session headless`), `dock.sh`, then `hover.sh` in a second container with a fresh session, removes the containers |
| `dock.sh` | in the container: clicks on the dock's icons (sway's seat cursor at the centers `ipc call shell dockIcons` gives), the menu, a drag, Super+Alt+1, Ctrl+Alt+Tab, Settings, Dock with the keyboard (auto hide, left, right, one display), a second output at another scale; after each step sway's IPC and `basalt-shell ctl dock.state` say what happened |
| `basalt-windows-vm.sh` | in a lab VM (the live desktop image, or a Basalt desktop with the installer GUI), as root: opens the installer from its dock icon and Settings from the shell, both Quickshell windows that say `org.quickshell`, and checks that each icon holds its own window (`dock.state`), that the daemon names each window's application (`app`), the name beside each icon under the pointer (`ipc call shell dockTip`), that a click on each icon focuses its own window without starting a second program, and that the run logged no AVC denial |
| `hover.sh` | the hover highlight and the name beside an icon when the pointer jumps (`vpointer move`, one motion per point, and sway's seat cursor): from icon to icon, off the dock, a window opening under the pointer (on the desktop and resting on an icon), the dock hiding and coming back (auto hide); after each step `ipc call shell dockHovered` and `dockTip` must name only the icon under the pointer, or none. In the container (its own session), or in a lab VM in the person's session (`VPOINTER=path`, the session's `XDG_RUNTIME_DIR`, `SWAYSOCK`, `BASALT_SHELL_SOCKET`) |
| `vpointer/` | a drag with a virtual pointer (the daemon's own `internal/wlvirt`): sway's seat cursor commands send no motion to a client while a button is held; `vpointer move W H X Y...` jumps the pointer to each point |

```sh
lab/dock/run.sh build/dock
GO_ROOT=$HOME/sdk/go1.27.4 lab/dock/run.sh build/dock   # when the image's Go is older than go.mod's
```

Screenshots go to `OUTDIR/dock-*.png`, the session's log to
`OUTDIR/dock-session.log`.

```sh
bash basalt-windows-vm.sh /tmp/basalt-windows   # in the VM, as root
VPOINTER=~/vpointer bash hover.sh                # in the VM, as the person, in the session
```

`hover.sh` in a lab VM (SwayFX on virtio-gpu) found what the headless
container does not show: a window opening while the pointer rested on
one icon left another icon highlighted with its name shown. The dock's
model changes when a window opens, its icons are made anew at the
strip's start and placed afterwards, and each icon's own `MouseArea`
kept the hover it had while being placed. The dock now takes the
pointer from its one `HoverHandler` and checks it against each icon's
box (`pointed` in `shell/Dock.qml`).

What a headless sway cannot show: niri (the run uses sway only), a
touchpad, Flatpak and XWayland applications (none in the image; their
matching is covered by the unit tests in `internal/dock`), and a real
monitor's scale (the outputs here are headless ones set to 150 % and
100 %).
