# Lab: the panel's displays, the restart and the update notice

A desktop session (sway on its headless backend, started like a login
session, not as `basalt-session headless`) in a container with systemd
as init, so the shell's user units run under a real user manager: no VM,
no GPU, no network. Nothing here is installed by a package.

| File | What |
|---|---|
| `Containerfile` | the dev image (`scripts/dev/Containerfile`) with systemd as init and a lingering user `basalt` |
| `run.sh` | on the host: builds the images when missing, starts the container, runs the JavaScript tests of `panel.js` and `shellupdate.js`, then `panel.sh`, removes the container |
| `panel.sh` | in the container: builds this checkout as 0.10.6 and 0.10.7 (and the older shell from `OLD_SRC`), installs them the way a package does (a new file renamed over the old one), and checks each item below through sway's IPC, the shell's IPC and `systemctl --user` |
| `vclick/` | a click with a virtual pointer (the daemon's own `internal/wlvirt`): the headless backend has no pointer device for sway's seat cursor |

```sh
lab/panel/run.sh build/panel
GO_ROOT=$HOME/sdk/go1.27.4 OLD_SRC=../basalt-shell-before lab/panel/run.sh build/panel
```

What it checks:

- with the older shell (OLD_SRC, a checkout before this change): a
  notification with a button that its app closes, then a click on the
  panel's clock, crashes the UI (SIGSEGV), nothing restarts it, starting
  it twice by hand gives two UIs, and an upgrade under it makes it load
  the new QML by itself; `basalt-shell-ui restart` then moves the session
  to the user units, with the session's environment;
- the same notification steps with this change, the center opened from
  the bell (the clock now opens the calendar): the UI keeps running;
- an upgrade to 0.10.7 under the running session: no reload, the update
  notice, the restart from it (new daemon and UI, the windows open);
- SIGSEGV to the UI: it comes back; a crash loop stops after five;
- a second `basalt-shell-ui` on the same display is refused, a headless
  session of the same user starts its own UI;
- two outputs: a click on a panel item of the output without the focused
  window opens the surface on that output (quick settings, notifications,
  the calendar, power menu, launcher, command bar), a key binding opens it on the
  focused output; the panel on one chosen output, popovers under it, the
  command bar on the focused output without a panel's gap; the chosen
  output removed: the panel moves, the choice is kept;
- the names on the Displays page, the panel's choice and the dock's
  displays are the same.

Screenshots go to `OUTDIR/panel-*.png`, the units' journal to
`OUTDIR/panel-units.log`.

Qt Quick renders with OpenGL (Mesa's llvmpipe) here, as on a laptop:
with Qt's software renderer, and with `MALLOC_PERTURB_` set, the
notification crash did not show (a use after free crashes or not
depending on what reuses the freed memory).

What a container cannot show: SELinux (the container runs without
labels; the units start the daemon and the UI from the user manager,
which is unconfined_t, and `unconfined_run_to` gives them their
domains, as for the voice service), real monitors and their EDID names
(headless outputs report no make or model, so the names here are the
connectors; the naming itself is covered by the unit tests in
`internal/display`), niri, and the dnf transaction itself.
