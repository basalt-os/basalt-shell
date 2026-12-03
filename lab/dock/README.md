# Lab: the dock

The dock driven by pointer and keyboard, headless, in a container: no VM,
no GPU, no network. Nothing here is installed by a package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway, Quickshell, wtype, grim, jq, Node), runs the JavaScript tests of the dock and the launcher, `lab/keyboard/session.sh` (build, install, `basalt-session headless`) and `dock.sh`, removes the container |
| `dock.sh` | in the container: clicks on the dock's icons (sway's seat cursor at the centers `ipc call shell dockIcons` gives), the menu, a drag, Super+Alt+1, Ctrl+Alt+Tab, Settings, Dock with the keyboard (auto hide, left, right, one display), a second output at another scale; after each step sway's IPC and `basalt-shell ctl dock.state` say what happened |
| `vpointer/` | a drag with a virtual pointer (the daemon's own `internal/wlvirt`): sway's seat cursor commands send no motion to a client while a button is held |

```sh
lab/dock/run.sh build/dock
GO_ROOT=$HOME/sdk/go1.27.4 lab/dock/run.sh build/dock   # when the image's Go is older than go.mod's
```

Screenshots go to `OUTDIR/dock-*.png`, the session's log to
`OUTDIR/dock-session.log`.

What a headless sway cannot show: niri (the run uses sway only), a
touchpad, Flatpak and XWayland applications (none in the image; their
matching is covered by the unit tests in `internal/dock`), and a real
monitor's scale (the outputs here are headless ones set to 150 % and
100 %).
