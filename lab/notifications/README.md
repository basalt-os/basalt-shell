# Lab: notifications

What a click on a notification does, the sender's name and icon, the
buttons, the keyboard, and agents that may not click, in a desktop
session of a container with systemd as init (the shell, the desktop
portal and its GTK backend run as user units): no VM, no GPU, no network.
Nothing here is installed by a package.

| File | What |
|---|---|
| `Containerfile` | the panel lab's image (`lab/panel/Containerfile`) with xdg-desktop-portal, xdg-desktop-portal-gtk, PyGObject, notify-send and the Portuguese locale |
| `run.sh` | on the host: builds the images when missing, starts the container, runs the JavaScript tests of `notifs.js`, then `notifs.sh`, removes the container |
| `notifs.sh` | in the container: builds this checkout (and the older shell from `OLD_SRC`), installs it the way a package does, installs the lab's app, and drives a session of basalt in Portuguese on two outputs through sway's IPC, the shell's IPC (`notifications`, `popupRects`), a virtual pointer (`lab/panel/vclick`), `wtype` and a real `basalt-shell mcp` |
| `labchat.py` | Lab Chat (`org.example.LabChat`, a GTK 4 app): a window, and notifications sent the ways apps send them; it logs what it is told and presents its window, as an app does |
| `org.example.LabChat.desktop`, `.svg` | its desktop entry (`Name[pt_BR]=Bate-papo do lab`) and icon |

```sh
lab/notifications/run.sh build/notifications
GO_ROOT=$HOME/sdk/go1.27.4 OLD_SRC=../basalt-shell-before lab/notifications/run.sh build/notifications
```

The senders:

- the notification portal as libnotify uses it inside a Flatpak (Slack,
  Electron apps): `default-action` "default", no buttons, an image as the
  icon; the portal's GTK backend calls the shell with an empty app name,
  `desktop-entry` set to the app id and the action `default` with an
  empty label;
- the notification portal as GApplication uses it: `default-action`
  `app.open-chat("general")` and a button `app.mark-read` (the backend
  calls the app's `org.freedesktop.Application.ActivateAction`);
- `org.freedesktop.Notifications.Notify` directly, with the
  `desktop-entry` hint, an empty app name, a default action and a button;
- `notify-send` without actions (`-a "Lab Chat"`, the entry's
  untranslated name), with `--action=default=Open --action=later=Later
  --wait`, from an app the shell cannot name, and a `Notify` with no name
  and no hints.

Portal notifications go out on a connection registered with the host
registry under the app id, so the portal sees `org.example.LabChat` as it
sees a Flatpak's id.

What it checks:

- with the older shell (OLD_SRC): a click on the popup of the portal's
  notification tells the app nothing and moves no window; the screenshots
  show "App" and an empty button;
- the server's capabilities: actions, no inline reply, markup or action
  icons;
- the portal's notification is named by the entry's translated name
  (Bate-papo do lab) with its icon, has no button, is clickable; the
  chevron unfolds its long body without opening it; a click tells the app
  (the portal's `ActionInvoked` "default"), focuses Lab Chat on its
  workspace of the other output (shown), closes the notification and
  writes the app, not the text, to the activity log;
- GApplication's: a click runs `open-chat("general")` and brings Lab Chat
  back from minimized; its button runs `mark-read` and moves no window;
- `Notify` directly: named by its desktop entry, one button, a click
  reaches the app (`ActionInvoked` "default") and focuses its window;
- `notify-send`: the untranslated name finds the entry; without a
  default action a click still brings the app's window forward; the
  default action with a label is no button, "Later" is one and works, a
  click prints `default`; an unknown sender keeps its own name and is not
  clickable; a notification with no name shows none (never "App");
- the keyboard in the notification center: Tab reaches a notification,
  Delete dismisses it, Return opens one (the app is told, its window
  focused, the notification center closed);
- an agent in a control session the person granted clicks a popup: the
  app is not told, no window moves, the notification stays, the refusal
  is in the activity log; the person's click a moment later opens it.

Screenshots go to `OUTDIR/notifs-*.png`, the units' journal to
`OUTDIR/notifs-units.log`.

What the container cannot show: a real Flatpak (Slack is proprietary and
the container has no network; Lab Chat goes through the same portal and
backend with the same app id handling), niri (sway only), and an
activation token: Quickshell's server sends no `ActivationToken`, so the
apps get none and the shell moves the focus itself.

## The run (2026-12-04)

Fedora 44, sway 1.11 (headless backend), Quickshell 0.2.1 (git dacfa9d),
xdg-desktop-portal 1.22.1, xdg-desktop-portal-gtk 1.15.3, the session in
pt_BR: 70 checks, all pass, and the older shell (OLD_SRC) reproduces the
bug. Excerpt:

```
== The shell before this change
ok    reproduced: a click on the notification does nothing (the app is not told: 0 ActionInvoked)
ok    reproduced: Lab Chat stays where it was (focused: org.example.LabNote, Lab Chat on workspace 3)
== This change
ok    the desktop portal answers, with its Notification interface (u 1)
ok    it advertises actions, and no inline reply, markup or action icons (not implemented)
== A Flatpak app's notification through the portal (libnotify, Slack's path)
info  1 app=org.example.LabChat name="Bate-papo do lab" icon=yes buttons=0 empty=0 default=yes live=yes clickable=yes popup=yes
ok    a click on it: the app is told (portal ActionInvoked "default")
ok    Lab Chat has the focus (org.example.LabChat)
ok    on its own output and workspace, shown (output HEADLESS-2, workspace 3)
== The portal as GApplication uses it: default-action app.open-chat("general"), a button, the window minimized
ok    a click on it: the app's action open-chat("general") (ActivateAction through the portal)
ok    Lab Chat brought back from minimized and focused (workspace 3)
== notify-send --action=default=Open --action=later=Later --wait
ok    one button (Later): the default action, even with a label, is not one
ok    the button: notify-send prints later
ok    a click on it: notify-send prints default
== Keyboard, in the notification center
ok    Tab reaches a notification (notification-11)
ok    Delete dismisses it
ok    Return opens it: the app is told
== Agents may not click a notification
ok    the app is not told
ok    no window moved (focused: org.example.LabNote)
ok    the refusal is in the activity log
ok    the person's own click a moment later opens it
pass 70, fail 0
```

The bus trace of the run (`notifs-dbus.log`) shows the path a Flatpak's
click takes: the shell's `ActionInvoked(id, "default")`, then the GTK
backend's `org.freedesktop.Application.Activate` on the app id (or
`ActivateAction` for an `app.` action) and the portal's `ActionInvoked`
to the app, with no activation token. Captures: `media/notifications/`.
In the container the portal's icon validator cannot run (bwrap may not
mount /proc there) and drops the image a portal notification carries; the
icon shown is the desktop entry's.
