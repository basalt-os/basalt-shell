# Lab: the window grid

The window grid (Super and the keypad) and the window menu at the
pointer, headless, in a container: no VM, no GPU, no network. Nothing
here is installed by a package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway, Quickshell, grim, jq), checks niri's config with `niri validate`, runs `lab/keyboard/session.sh` (build, install, `basalt-session headless`) and `grid.sh`, removes the container |
| `grid.sh` | in the container: two outputs (2560x1600 at 150 %, 2560x1080 at 100 % beside it); single cells and spans with Num Lock off and on, Super released between two digits, restore, maximize, plus and minus, Super+Ctrl without a keypad, the mode left by Escape, by the next Super press and by the timeout (also after a sequence cut off with Super still down), the ultrawide; the window menu opened by a right click on sway's title bar (at the pointer, whole on its display, flipped at the right edge), from the keyboard, and its grid picker |
| `stuck.sh` | in the container (`SCRIPT=stuck`): the desktop is never left stuck. Grid keys pressed the way they come by accident while typing (Super+Ctrl+J with Super held, released early or late, Ctrl first, key repeat, twice), every key, over the shell's own surfaces, right after a window maps; 2 s later the mode is default, no hint is mapped, clicks and Alt+Tab move the focus. Also the Super+Ctrl keys off by default, a click under the hint, and the daemon's watchdog |
| `vkeys/` | real key codes from a virtual keyboard (the daemon's own `internal/wlvirt`, an evdev keymap), so Num Lock locks its modifier and the keypad keys mean KP_7 or KP_Home as on a keyboard; wtype gives each key a keymap of its own |

```sh
lab/grid/run.sh build/grid
GO_ROOT=$HOME/sdk/go1.27.4 lab/grid/run.sh build/grid   # when the image's Go is older than go.mod's
SCRIPT=stuck lab/grid/run.sh build/stuck                 # stuck.sh on Fedora's sway (pixman)
SWAYFX=RPMS/ SCRIPT=stuck lab/grid/run.sh build/stuck-fx # on SwayFX with its effects, GLES2 on the host's GPU (GPU=nvidia|dri)
```

Each check compares the window's rectangle from sway's IPC with the cell
computed by the script from the outputs and the work area, and the
binding mode with `swaymsg -t get_binding_state`; sway's binding events
(`OUTDIR/grid-bindings.log`) say which keysym and modifiers matched.
Screenshots go to `OUTDIR/grid-*.png`, the session's log to
`OUTDIR/grid-session.log`.

What it cannot show: a physical keyboard and its layouts (an ABNT2
keyboard's extra keypad key, a laptop's embedded keypad), niri running
(only its config is validated), and a real monitor's scale.
