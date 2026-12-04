# Screenshots

Print freezes every display; the person selects an area (across
displays too), draws on it in the same frozen picture, and copies it,
saves it or both. Shift+Print starts on the whole display, Alt+Print on
the focused window. The launcher lists it as Screenshot. The keys are
Settings, Keyboard, Shortcuts.

## What it does

- Select: drag an area (it may span several displays); a click selects
  the window under the pointer, Space or Return the whole display under
  the pointer. Handles move and resize the selection; arrow keys move it
  (Ctrl: by 10), Shift with an arrow resizes it.
- Draw: arrow (A), line (L), rectangle (R), ellipse (E), pen (P),
  highlighter (H), text (T), numbered steps (N, counting up), blur (B)
  and pixelate (X) to hide sensitive data. Shift while drawing gives
  angles in steps of 15 degrees, squares and circles. Eight colors (1 to
  8), five thicknesses ([ and ], or the mouse wheel), undo and redo
  (Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y). S goes back to moving the selection.
- Numbered steps point: a click drops the numbered circle; press and
  drag, and the circle stays where the button went down while a tail
  grows from it to the pointer, its sharp tip where the button comes up
  (see [Steps that point](#steps-that-point)).
- Finish: Return (or Ctrl+C) copies to the clipboard, Ctrl+S saves to
  `~/Pictures/Screenshots`, Shift+Return does both, Escape cancels.
  Files are named like GNOME's and niri's, `Screenshot from 2026-12-03
  18-04-05.png`, and never replace a file (a second one in the same
  second gets " (2)"). A notification says what happened, shows the
  picture and opens the folder.
- The toolbar shows each tool's key; F1 (or ?) lists every key. Tab
  reaches every control of the toolbar.

## How it works

```
Print (sway or niri binding, from the shortcuts include)
  -> basalt-shell-ui ipc call screenshot take region
  -> Shot.qml: shot.begin                    (the shell UI's role only)
       daemon: grim -t ppm -o OUTPUT, one per display, at once
               into $XDG_RUNTIME_DIR/basalt-shell/shot/ID (0700)
  -> ShotOverlay.qml, one layer-shell overlay per display, shows its
     frame pixel for pixel; selection and drawings in layout coordinates
  -> Return: shot.plan (image size), the drawings painted on the
     image's own pixel grid as a transparent PNG, shot.finish
       daemon: compose the frames, hide the marked areas, lay the
               drawings over, wl-copy and/or a file, remove the frames
```

Native pixels on mixed scales. Each display is captured on its own, at
its native resolution (a 2560x1600 panel at 150% gives 2560x1600
pixels, not 1707x1067 scaled up), and shown one frame pixel to one
screen pixel. The image of a selection has the density of the densest
display it touches, on that display's own pixel grid: an area on the
panel gives exactly the panel's pixels, an area on the 100% monitor
exactly the monitor's, and an area across both gives the panel's
pixels unchanged and the monitor's scaled up by 1.5 (bilinear). The
same rule is in the daemon (`internal/shot` PlanFor) and the UI
(`shell/shot.js` plan), with the same test cases. sway reports a 2560
pixel display at 150% as 1706 logical pixels wide; the frame's last
pixels are still used, and the seam of less than a logical pixel this
leaves between two displays is closed. Areas outside every display
(beside a shorter one) stay transparent.

Hidden areas are applied by the daemon to the screen's own pixels,
before the drawings: the UI only previews them from a much smaller copy
of the frame. A pixelated block or a blur radius is at least 14 or 12
image pixels and grows with the area (a quarter or a fifth of its
shorter side), so a line of text becomes blocks taller than the text,
which the tools that guess text back from small blocks cannot use. Only
pixels inside the area are read.

The drawings layer is painted by the shell UI (QML Canvas: the shapes,
the text in the theme's font, the step markers) at the image's exact
size; a canvas on a display at a fractional scale may come out a pixel
larger, and the daemon drops that edge. The UI never writes a file.

Shortcuts. `~/.config/basalt/shortcuts.conf` keeps them (only the
daemon writes it); the daemon turns them into a sway include
(`~/.config/basalt-shell/shortcuts/sway.conf`, bound at once over IPC)
and a niri include (`basalt-shortcuts.kdl` next to niri's config, which
niri reloads). basalt-session copies the shipped defaults there for a
first session. A shortcut may not be a key the desktop already uses or
a key that types (a letter with no modifier, Shift and a letter); Print,
Pause, Scroll Lock, Insert and F13 to F24 may be used alone. Alt+Print
also binds Alt+Sys_Req, the symbol XKB gives the Print key while Alt is
held. Settings records a new combination: a key the compositor already
binds to the tool reaches the tool, which hands it to the page instead
of opening.

## Steps that point

A step marker can point at what it explains, like a map pin: the
numbered circle with a tail that narrows to a sharp tip.

- Gesture. With the steps tool (N), a click drops the plain circle, as
  before. Press and drag: the circle stays where the button went down
  and the tail follows the pointer; the tip is where the button comes
  up. This is the arrow's gesture (it points where the button comes
  up), and the number, the thing a reader follows from step to step,
  goes where the person put it first. With Ctrl held while dragging it
  is the other way round: the tip stays where the button went down and
  the circle follows the pointer, for aiming at a small thing first and
  then finding room for the number. Shift turns the direction in steps
  of 15 degrees, like the line and the arrow. A tip closer than 1.4
  radii to the centre gives no tail, so a short drag is a click.
  Escape during the drag drops it. The toolbar's tooltip and the keys
  list (F1) say this.
- Shape (`shell/shot.js` pointerPath, with its tests). The tail leaves
  the circle along its tangent on both sides and its sides bend in a
  little on the way to the tip, like a comet: each side is a quadratic
  curve that starts on the circle at 0.85 of the angle a straight
  tangent line from the tip would touch it at, with its control point
  on the circle's tangent there. So it is never wider than the circle,
  stays sharp at any length, and is the same shape at any angle. It is
  filled in the step's colour with the circle as one shape; the ring
  and the number go on top, the number upright.
- One drawing. A pointing step is a step marker with a tip
  (`{kind: "marker", n, x1, y1, x2, y2}`): it counts in the same
  sequence as the plain ones, and undo and redo take or give it back
  whole. Like every drawing it keeps the color and thickness it was
  drawn with; drawings are not selected or moved once placed in this
  tool, a pointing step included.
- Pixels. It is painted by the same code on the screen and in the
  drawings layer of the image, so on a selection across a 150% and a
  100% display it is drawn at the image's density, anti-aliased, the
  same as on screen.

![Step 1 points at a row of a table](../media/screenshot/06-step-points-at-row.webp)

![Across a 150% and a 100% display: two plain steps and one drawn with Ctrl](../media/screenshot/07-steps-across-displays.webp)

## Security

- It is the person's tool. Every operation (`shot.begin`, `shot.plan`,
  `shot.finish`, `shot.cancel`, `shortcuts.set`) needs the shell UI's
  role; agents (MCP, `basalt-shell ctl`) are refused and the refusal is
  logged. No MCP tool or typed action was added. Agents keep their own
  path, `screen_capture`, confirmed per screenshot by the person
  ([design.md](design.md#agents-last-resort-screen-and-input)).
- An agent's control session cannot open it: the Print key (any
  combination, Sys_Req too) and the person's shortcuts are refused as
  agent input, and the daemon refuses to freeze the screen for 1.5 s
  after any agent input, so a remapped key does not work either.
- The frames are in the daemon's runtime directory (`basalt_shell_runtime_t`,
  0700, files 0600): agent domains may only reach the daemon's socket
  there. They are removed when the screenshot is finished or cancelled,
  after 15 minutes at the latest, and when the daemon starts.
- The lock screen is never captured by this path: the compositors run
  no key binding while the session is locked (none of the shortcuts is
  marked `--locked` or `allow-when-locked`), the daemon refuses
  `shot.begin` while the shell's lock screen or a locker program is up,
  and a tool already open is cancelled when the screen locks. The login
  screen (greeter) runs its own compositor with no screenshot binding.
- The shell's password dialog (polkit) and its other dialogs
  (confirmation sheet, chooser): the tool does not open over them; a
  notification says to close or answer the dialog first. When one opens
  while the tool is open, the tool is cancelled and its frames removed,
  so the overlay never competes with a dialog for the keyboard.
- Every screenshot copied or saved goes to the activity log (size,
  hidden areas, the file's path; never the picture). Agents read that
  record only as "a screenshot the person took", without the path.

## Choosing how to build it

Evaluated in December 2026 on Fedora 44 (sway 1.11, niri 26.04,
Quickshell 0.2.1):

| | Flameshot 14.0 (Fedora) | satty | swappy 1.5.1 (Fedora) | the shell's own overlay |
|---|---|---|---|---|
| Select then draw in the same frozen frame | yes, where it works | no: grim and slurp first, then its own window (fullscreen option) | no: a separate editor window | yes |
| Several displays at different scales | not run in this evaluation; on wlroots compositors it captures through its grim adapter or a portal and is reported unreliable on sway, above all with several outputs and fractional scales | grim captures the whole layout at the highest scale (the 100% display scaled up), one window on one display | the same | each display at its native resolution, selection across them |
| sway and niri, no GNOME or KDE portal | needs a screenshot portal or its grim adapter | yes | yes | yes |
| Keyboard | partial | good | partial | every action has a key; Tab reaches the toolbar |
| Looks like the shell | Qt theme | GTK 4 and libadwaita | GTK 3 | the design tokens |
| Packaging | in Fedora | not in Fedora 44 (would need a Basalt package, Rust) | in Fedora | in this repository |
| Licence | GPL-3.0 | MPL-2.0 | MIT | Apache-2.0 (this repository) |

The shell's own overlay was chosen: it is the only one that keeps the
flameshot flow (select and draw in one frozen picture) on sway and niri,
across displays at different scales, at native pixels, with the
keyboard, in the shell's look, with no new dependency. The cost is
maintenance of about 3,500 lines (QML, JavaScript and Go) with unit
tests on both sides and a lab run (`lab/screenshot`). grim and
wl-clipboard, already in the session, do the capture and the clipboard.
