# Shell performance: memory

Measured 2026-12-04 for the move of Settings out of the shell UI's
process (design.md, "Settings, a program of its own"). The question was
what makes the shell UI weigh what it does, and what the always-on part
can stop holding.

## Method

The shell UI is one Quickshell process. Its memory is read from
`/proc/PID/smaps_rollup` and `/proc/PID/smaps` by `lab/perf/mem.py`, in
MiB:

| Column | What |
|---|---|
| RSS | resident memory, shared libraries included |
| PSS | the process's share of it (a page shared by two processes counts half) |
| ANON | anonymous memory: the QML engine and its objects, decoded images, the software renderer's buffers, the GL driver's own allocations |
| PRIVD | private dirty memory: what only this process holds and wrote |
| GPU | mappings of `/dev/dri`, `/dev/nvidia*` and the GL drivers' libraries |
| SHM | memfd and shared memory: Wayland buffers of the software path |
| KIDS | PSS of the process's forks (Quickshell's PAM helper while the screen is locked) |

`lab/perf/measure.sh` runs inside a session as the person: it opens each
surface through the shell's IPC, waits 3 seconds, reads the memory,
closes it, waits, reads again; then every Settings page, Settings opened
and closed 20 times, and the lock screen. `lab/perf/run.sh` does it in the
dev container. `lab/perf/bisect.sh` takes surfaces out of `shell.qml`
one group at a time and restarts the UI with the session's own
environment, to see what each always-on surface weighs.

Three setups:

| Setup | What |
|---|---|
| A | the dev container's headless session: sway with pixman, Qt's software renderer, a 1600x1000 output, then a second one at 2560x1440 |
| B | a lab VM: Fedora 44, sway 1.11 on virtio-vga without a GPU (Qt draws with OpenGL through Mesa's llvmpipe), SELinux enforcing, a 1920x1200 output, then a headless second one at 2560x1440 |
| C | a laptop in daily use with the proprietary NVIDIA driver: an internal 2560x1600 panel at 150% and an external 2560x1080 monitor, about 1.5 hours after login; read only (no restart, no tracing) |

Before: `integration/desktop-round` at 8e05ab1. After: this change.

## Results

Shell UI, setup A:

| Step | Before RSS | Before PSS | Before ANON | After RSS | After PSS | After ANON |
|---|---|---|---|---|---|---|
| at rest, one output | 183.3 | 168.5 | 95.4 | 141.9 | 124.1 | 53.1 |
| Settings open (shell UI) | 213.0 | 194.0 | 114.7 | 156.6 | 114.3 | 67.4 |
| Settings closed | 207.0 | 186.9 | 113.3 | 144.1 | 126.1 | 54.9 |
| Settings opened and closed 20 times | 202.2 | 185.1 | 114.5 | 138.3 | 123.4 | 55.2 |
| at rest, two outputs | 315.5 | 276.5 | 183.9 | 192.8 | 156.1 | 65.6 |
| Settings program while open | | | | 138 to 142 | 105 to 108 | 68 to 74 |

Settings' row after the change is the shell UI with Settings open in its
own process; the step before it was the screenshot tool, whose memory the
shell UI gives back a little later (below). Settings itself, once
closed, is no process at all.

Shell UI, setup B:

| Step | Before RSS | Before PSS | Before ANON | After RSS | After PSS | After ANON |
|---|---|---|---|---|---|---|
| at rest, one output | 352.2 | 296.2 | 201.9 | 319.2 | 263.3 | 168.9 |
| lock screen shown, then unlocked | 372.8 | 316.7 | 220.0 | 368.9 | 312.6 | 214.2 |
| Settings open (shell UI) | 430.1 | 370.8 | 271.6 | 368.9 | 279.5 | 214.2 |
| Settings closed | 428.2 | 369.3 | 270.1 | 356.2 | 300.3 | 202.2 |
| Settings opened and closed 20 times | 429.4 | 370.5 | 271.3 | 356.9 | 300.9 | 202.9 |
| at rest, two outputs (after the steps above) | 676.6 | 608.7 | 502.1 | 531.8 | 466.7 | 361.2 |
| Settings program while open | | | | 248 to 262 | 168 to 183 | 121 to 135 |

Each surface, setup B after the change (one output; open, then closed):
launcher 391 then 313, quick settings 387 then 322, notifications 379
then 329, activity 395 then 328, network popover 386 then 332, command
bar 392 then 331, window menu 379 then 317, screenshot tool 416 then 327,
lock screen 471 (and the PAM helper, 99 PSS) then 369. Every surface
gives back what it took when it closes, except the lock screen (below).

Setup C, before the change (read only):

| Process | RSS | PSS | ANON | PRIVD | GPU | SHM |
|---|---|---|---|---|---|---|
| shell UI | 435.6 | 232.5 | 289.0 | 48.4 | 32.9 | 12.3 |
| its PAM helper (screen locked) | 289.3 | 160.1 | 277.8 | 37.2 | 4.5 | 12.2 |
| basalt-shelld | 35.3 | 32.1 | 21.9 | 21.9 | 0 | 0 |

The PAM helper is a fork of the UI that lives while the screen is
locked: it shares most pages with the UI (hence the PSS split between
the two), and holds 37 MB of its own. By mapping, the UI's RSS was 264 MB
anonymous, 111 MB libraries (37 MB of them Qt), 33 MB of the NVIDIA GL
libraries, 12 MB shared memory and 9 MB fonts.

## Why the laptop weighs more than the lab

- Two outputs. Setup A shows what a second output costs: 132 MB before
  this change for a 2560x1440 one, of which 66 MB was its wallpaper.
- The wallpaper. Each display decoded both the dark and the light picture
  at the file's size, and the shell picks the 3840x2160 file for a
  display wider than 2000 logical pixels: on the laptop, two 3840x2160
  pictures for the 2560x1080 monitor (66 MB) and two 1920x1080 for the
  panel (17 MB), about 83 MB of its 264 MB of anonymous memory.
- The GPU driver. The NVIDIA libraries map 33 MB, and the driver keeps
  its own buffers and caches in the process's anonymous memory. Setup B
  (OpenGL on llvmpipe) is closer to it than setup A (software rendering):
  the same shell takes about twice the memory there.
- Settings, built at the shell's start with all of its pages even when
  never opened: 40 MB in setup A.
- The lock screen's PAM helper while locked, and what the lock screen
  keeps after unlocking (below).

## Findings, by weight

1. Each output's surfaces and wallpaper: 132 MB for a 2560x1440 output in
   setup A before this change, 51 MB after. Its wallpaper was two
   pictures decoded at 3840x2160, 66 MB; with Settings already moved
   out, the wallpaper change alone took the two outputs from 249 to
   193 MB. Fixed: one picture per display, the current mode's, decoded at
   most at the display's pixel size; the other one is loaded for the
   cross-fade and dropped once hidden. Estimate for the laptop: 83 MB
   down to about 19 MB.
2. Settings built at the shell's start: 40 MB at rest in setup A (183 to
   143 MB with this change alone); in setup B the resting shell went from
   352 to 319 MB with both changes (the wallpaper's second picture is
   8 MB there). Once opened, its window and pages stayed: after 20
   openings the shell UI was at 202 MB before this change (183 MB at the
   start of the run), and at 138 MB after it (142 MB at the start). In
   setup B, 20 openings took the shell UI from 356.2 to 356.9 MB.
3. Surfaces while open, with OpenGL (B): 50 to 90 MB each (the window's
   buffers and the renderer's caches), all given back on closing. Not a
   resting cost.
4. The lock screen: while locked, Quickshell's PAM helper is a fork of
   the whole UI (37 MB private on the laptop, 99 to 122 MB PSS in B).
   After unlocking, setup B keeps about 50 MB more than before locking,
   before and after this change. Not changed here (follow-up).
5. The hidden always-on surfaces (launcher, command bar, quick settings,
   notification center, power menu, window and dock menus, voice and
   model cards, confirmation, polkit, password and chooser sheets,
   network popover): 28 MB together in A, 0 to 3 MB each, within the
   noise one by one. Not changed: making them load on first use changes
   their first opening (no open animation) for a few MB each. Follow-up,
   to measure on a GPU where each window may cost more.
6. The screenshot tool: 13 to 19 MB stay after closing it, given back a
   little later (the frozen frames are freed by the garbage collector).
   Not changed.
7. Libraries (Qt, Mesa or NVIDIA, ICU): about 110 MB of RSS, mostly
   shared with other Qt programs; they count for little in PSS.

## What this change does

- Settings runs as its own program, only while its window is open.
- The wallpaper holds one picture per display, at most at its size.
- `lab/perf` measures it again: `lab/perf/run.sh`, or
  `lab/perf/measure.sh` in a desktop session.

At rest, one output: 183 MB before, 142 MB after (A); 352 MB before,
319 MB after (B). Two outputs: 316 MB before, 193 MB after (A); 677 MB
before, 532 MB after (B, after the other steps).

## Follow-ups

- Measure on the laptop with the NVIDIA driver once this change is
  installed there (not done: the measurements above never touched a
  running session there).
- The lock screen: find what the UI keeps after unlocking with OpenGL,
  and whether the PAM helper can start without a full fork of the UI.
- Load the menus, cards and sheets on first use, if a GPU shows a larger
  cost per window than setup A.
- The screenshot tool and an app center as programs of their own, the
  same way as Settings.
- Settings itself builds every page at its start (138 MB in A, 250 MB in
  B while open); loading pages when shown would make it start faster.
- Quickshell 0.2.1 names every window `org.quickshell`. The dock tells
  Quickshell programs apart by the unit and program of the window's
  process (design, the dock), and Settings sets `QS_APP_ID` for the
  Quickshell 0.3 that reads it; a screenshot or app center program
  should do the same.

## Bluetooth, the touchpad tile and the dock's sizes (2026-12-04)

What the always-on shell gained: the `Bt` singleton (Bluetooth's state,
a few kilobytes of JSON), the panel's Bluetooth item, quick settings'
Bluetooth and Touchpad tiles, and two `LazyLoader`s. The Bluetooth
popover, the list under the tile and the pairing sheet are built only
while they show; the Mouse and touchpad and Bluetooth pages live in the
Settings program.

Setup A (the dev container, one output, `lab/perf/measure.sh`; the
branch with a fake BlueZ on a private bus, so the panel item and the
tile show), two runs each, back to back:

| Step | Before RSS | Before ANON | After RSS | After ANON |
|---|---|---|---|---|
| at rest, run 1 | 142.3 | 53.4 | 142.6 | 54.0 |
| at rest, run 2 | 134.8 | 46.4 | 141.7, then 135.0 | 53.9, then 47.3 |
| quick settings open | 151.3 to 158.9 | | 158.0 to 159.0 | |
| network popover open | 145.9 to 159.0 | | 152.7 to 159.0 | |
| Bluetooth popover open | | | 152.6 to 153.2 | |
| Bluetooth popover closed | | | 135.0 to 142.5 | |

At rest the shell UI moves by about 7 MiB between runs and steps, with
the QML engine's garbage collector (the same build at rest: 141.7, and
135.0 after a popover closed). Within that, the change costs under
1 MiB at rest. The Bluetooth popover takes about 10 MiB while open, as
the network popover does, and gives it back when it closes. PSS is not
compared: in these runs other containers on the host shared the same
library pages at some times and not at others.
