# Lab: SwayFX effects stress

SwayFX with the shell's effects on (blur behind the panel, shadows,
corners), headless in a container on a host with a GPU, two outputs at
different scales, driven for a while as a person would use the shell:
theme changes (the daemon sends the compositor its whole style, the
panel's layer effects included), shell surfaces opening and closing, the
screenshot overlay, Settings, terminals mapped and closed during their
fade, output scale changes and hotplug. The compositor runs under gdb:
when it dies, the backtrace, the arguments of the crashing frames and
the layer surface's namespace and effect flags land in OUTDIR.

| File | What |
|---|---|
| `run.sh` | on the host: builds the image (the dev image with the SwayFX and scenefx RPMs to test, their debug symbols, gdb), runs the session and the stress, removes the container |
| `Containerfile` | that image |
| `session.sh` | in the container: builds this checkout (or `DAEMON_SRC`), starts SwayFX under gdb with the daemon and the shell UI |
| `stress.sh` | in the container: the actions, until `DURATION` or the compositor dies; one result line |
| `theme-apply.py` | the daemon applies the theme (Settings' "Reload themes") |

```sh
# SwayFX 0.6 on Fedora's scenefx 0.5-1, the daemon of another tree
SCENEFX=fedora DAEMON_SRC=../old-tree lab/effects-stress/run.sh RPMS/ build/A
# the patched scenefx, this tree, 30 minutes
DURATION=1800 lab/effects-stress/run.sh RPMS/ build/D
# effects off (BASALT_SHELL_WEAK=1)
EFFECTS=off lab/effects-stress/run.sh RPMS/ build/E
```

RPMS/ holds swayfx (and scenefx, unless `SCENEFX=fedora`) with their
debuginfo packages, as built by basalt-os `packages/scenefx/build.sh` and
`packages/swayfx/build.sh`.

scenefx renders with GLES2 on a DRM device only (no software fallback):
`GPU=nvidia` (the default) passes the NVIDIA container toolkit's CDI
device, `GPU=dri` passes `/dev/dri` for Mesa drivers.

## The crash it reproduces

SwayFX 0.6 with scenefx 0.5: when the daemon applied the theme it sent
`layer_effects "basalt-panel" reset`, then `blur enable` and
`blur_ignore_transparent enable`, one IPC command each. A frame drawn
between `reset` and the last one finds the panel's layer with blur on and
`blur_ignore_transparent` off while its blur node still has a mask:
`configure_layer_shell_surface` calls
`wlr_scene_blur_set_transparency_mask_source(blur, NULL)`, which
dereferences the NULL source (`linked_node_destroy(&source->blur)`, a read
at address 0x1d0) and the compositor dies with the whole session.

Fixed in scenefx upstream (commit 5c8fdc20, after 0.5; Basalt OS packages
scenefx 0.5-2 with it), and on the shell's side the daemon never clears
`blur_ignore_transparent` and applies one style at a time
(`internal/compositor/sway`).

Results on the lab host (GTX 1070, NVIDIA 580; each run is a few
thousand actions, about a third of them theme applies):

| Run | scenefx | daemon | Result |
|---|---|---|---|
| A | 0.5-1 (Fedora) | before the fix | crashed after 46 s (40 theme applies) |
| A2 | 0.5-1 (Fedora) | before the fix | crashed after 167 s (102 theme applies) |
| B | 0.5-1 (Fedora) | this tree | clean for 30 minutes (1053 theme applies) |
| C | 0.5-2 (patched) | before the fix | clean for 30 minutes (1068 theme applies) |
| D | 0.5-2 (patched) | this tree | clean for 30 minutes (1081 theme applies) |
| E | 0.5-1 (Fedora) | before the fix, effects off | clean for 15 minutes (556 theme applies) |

In A2, gdb on the crashing frame: the layer's namespace `basalt-panel`,
`blur_enabled = true`, `blur_ignore_transparent = false` (between the
daemon's `blur enable` and `blur_ignore_transparent enable`).
