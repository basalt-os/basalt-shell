# Lab: Settings, Displays

Settings, Displays driven with the keyboard alone, headless, in a
container: no VM, no GPU, no network. Nothing here is installed by a
package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway, Quickshell, wtype, grim, jq), runs `lab/keyboard/session.sh` (build, install, `basalt-session headless`) and `displays.sh`, removes the container |
| `displays.sh` | in the container: the page, a scale applied and left alone until it comes back by itself, a scale applied and kept, a new session that must bring it back, a second output (sway's `create_output`) arranged above the first, a display turned off and reverted from the sheet; after each step sway's own IPC says what the outputs use |

```sh
lab/displays/run.sh build/displays
GO_ROOT=$HOME/sdk/go1.27.4 lab/displays/run.sh build/displays   # when the image's Go is older than go.mod's
```

A headless output reports no make, model, serial, modes or physical
size. The readable default scale (it reads the EDID), resolutions and
refresh rates, and the identity of a monitor on another connector are
covered by the unit tests (`internal/display`, `internal/shell`,
`internal/compositor/sway`, `internal/compositor/niri`), and need a real
monitor to see.
