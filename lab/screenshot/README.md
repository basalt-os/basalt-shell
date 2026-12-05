# Lab: the screenshot tool

The screenshot tool driven as a person would, headless, in a container:
no VM, no GPU, no network. Nothing here is installed by a package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway and niri, Quickshell, grim, wl-clipboard, wtype, jq), runs `lab/keyboard/session.sh` (build, install, `basalt-session headless`) and `sway.sh`, then the same with `niri.sh` in a new container, and removes them |
| `sway.sh` | in the container: two outputs, 2560x1600 at 150% and 2560x1080 at 100%; Print, a selection across both, an arrow, a text, two numbered steps and a blur over a terminal's text, Shift+Return; the saved image's size in pixels, the same PNG on the clipboard, the blur's effect on the text, the activity log; numbered steps that point (press, drag, release): the circle at the press and the tip at the release in the saved image, a plain click, a short drag, Ctrl from the 150% display to the 100% one, on the screens and in the image; Shift+Print at the display's native size; Alt+Print on the focused window; an agent refused; a shortcut recorded in Settings, Keyboard; nothing while the screen is locked |
| `niri.sh` | in the container: niri nested in a headless sway at 150%; Print, Shift+Print and Alt+Print from the shipped shortcuts include, a drag, the display copied and saved at its native size |
| `input/` | a virtual pointer and keyboard (the daemon's `internal/wlvirt`, a standard keymap): drags, clicks and keys through the compositor, a drag with a modifier held |
| `png.py` | the size of a PNG, the deviation of luminance in an area, pixels of a color (in an area, or at given points) |

Result of the run for this change: sway 33 checks passed, niri 13 passed.
Numbered steps that point (2026-12-04): sway 15 new checks passed. The
Settings shortcut recording and the lock checks after it (8) fail on the
base branch as well, unrelated to the tool.

![The tool across a 150% and a 100% display](../../media/screenshot/01-annotate-across-displays.webp)

```sh
lab/screenshot/run.sh build/screenshot
GO_ROOT=$HOME/sdk/go1.27.4 lab/screenshot/run.sh build/screenshot   # when the image's Go is older than go.mod's
```

What a headless session cannot show: a real panel and monitor (EDID,
a GPU renderer, NVIDIA), a tablet or touch screen, HDR. The password
dialog (polkit) needs a system bus and a polkit agent session, which
the container does not have: the tool's refusal while it is open is in
`shell/Shot.qml` (`take`) and is not exercised here.
