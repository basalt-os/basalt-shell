# The login screen (basalt-greeter)

The first thing a person sees after the boot splash. It looks like the rest
of the Basalt desktop (the same theme files, wallpaper and icons), works
with the keyboard alone, says plainly what went wrong, and never stands in
the way: when it cannot run, the text login takes its place.

![The login screen](../media/greeter/01-login.webp)

| | |
|---|---|
| ![Who is logging in?](../media/greeter/02-choose-user.webp) | ![A wrong password](../media/greeter/03-wrong-password.webp) |
| Several people, nobody remembered | A wrong password says so |
| ![Caps Lock](../media/greeter/04-caps-lock.webp) | ![Sessions](../media/greeter/05-session-menu.webp) |
| Caps Lock, from the keyboard's LED | The session, remembered per person |
| ![Power](../media/greeter/06-power-menu.webp) | ![Portuguese, high contrast, large text](../media/greeter/07-pt-br-high-contrast.webp) |
| Suspend, restart, power off | Brazilian Portuguese, large text and high contrast |
| ![Lichen, light](../media/greeter/08-lichen-light.webp) | ![The text login](../media/greeter/09-fallback-text-login.webp) |
| `THEME=lichen`, `MODE=light` | When the graphical screen cannot run: the text login |

The boot splash before it (plymouth-theme-basalt, in the Basalt OS
repository) uses the same colors, mark and card:

| | |
|---|---|
| ![Boot splash](../media/greeter/10-boot-splash.webp) | ![Disk passphrase](../media/greeter/11-boot-unlock.webp) |
| The boot splash | The disk passphrase, on the splash |
| ![A wrong disk passphrase](../media/greeter/12-boot-unlock-wrong.webp) | |
| A wrong disk passphrase | |

## What it shows

- The Basalt wallpaper, softly blurred, the time and the date in the
  system's language and format.
- The person who logged in last, with their picture (the AccountsService
  icon, `/var/lib/AccountsService/icons/<user>`) or their initials, and the
  password field. With several people and nobody remembered, "Who is
  logging in?" first. "Other user" asks for a user name (people hidden
  with `HIDE_USERS` log in this way).
- The password can be shown while typing. Caps Lock is reported from the
  keyboard's LED (`/sys/class/leds/*::capslock`), or guessed from the
  typed letters when there is no LED. A wrong password shakes the card and
  says "That password did not work. Try again."; after three, it points at
  Caps Lock and the keyboard layout. A locked account (pam_faillock) says
  to wait. Other messages from PAM (an expiring password, a one-time
  code) are shown as PAM wrote them.
- The session, when more than one is installed: Basalt on Sway (the
  default), Basalt on niri (basalt-shell-niri), and other installed
  sessions. Each person's last choice is remembered.
- At the top right: the keyboard layout (click to switch when the system
  has several; the system's keyboard, which localed keeps and Settings,
  Keyboard changes with "Use my layouts there too"), the network (NetworkManager), the battery (UPower, laptops
  only), accessibility (large text, high contrast), the language of the
  screen (English, Brazilian Portuguese) and power (suspend, restart,
  power off, through logind; polkit decides as for any local session).
- After the password, the card and the blur fade out and the session
  starts on the same wallpaper.

An account without a password is never logged in just because it was
picked: the person still presses Enter.

Keyboard: Tab moves between the controls (each has a visible 2 px focus
ring, 2 px away from it, in a color with at least 3:1 against what is
around it, and a name for screen readers), Left and Right move along the
buttons at the top and along the people, Enter logs in or opens the
focused menu, Up, Down, Home and End move in a menu (Tab closes it),
Escape closes it and puts the focus back on its button, or goes back from
"Other user". Ctrl+Alt+F2 and the other text consoles stay reachable.

## How it works

```
greetd (xdm_t)
 └─ greeter-session            /usr/libexec/basalt-greeter, greetd's greeter command
     ├─ basalt-greeter         basalt_greeter_t: environment, keyboard layout, sway
     │   └─ sway               greeter's sway.conf: no bindings, no bar, no XWayland
     │       └─ greeter-ui     Quickshell + watchdog, then `swaymsg exit`
     │           └─ quickshell -p /usr/share/basalt-greeter/qml   (GREETD_SOCK)
     │               └─ basalt-greetd-ipc   greetd's socket, one JSON line per message
     └─ tuigreet               only when the graphical greeter cannot run
```

greetd starts `greeter-session` as its greeter user on the first virtual
terminal (`/etc/basalt/greetd.toml`, from basalt-desktop). The UI talks to
greetd through `/usr/libexec/basalt-shell/basalt-greetd-ipc`, a child
process that holds greetd's socket and frames its messages (one JSON line
per request on its stdin, one per answer on its stdout; `GreetdIpc.qml`):
`create_session`, the answers to PAM's questions, `start_session` with the
session's command and environment (`XDG_SESSION_TYPE`,
`XDG_SESSION_DESKTOP` and `XDG_CURRENT_DESKTOP` from the session file's
`DesktopNames`, and `LANG` when the person picked a language on the login
screen that is not the system's). greetd runs PAM and starts the session;
the greeter never does.

Quickshell's own greetd client is not used: the version Fedora ships reads
one length and one body each time data arrives, and greetd writes the two
separately. A read that saw only the length dropped the conversation
without a signal and the spinner turned forever (seen after picking
Portuguese, release audit 2026-11). basalt-greetd-ipc reads whole messages.
A conversation that does not answer within 30 seconds is dropped (the
connection is closed, which ends it in greetd), the person is told and the
login starts again.

The greeter keeps two places:

| Path | What |
|---|---|
| `/run/basalt-greeter` | `ready` and `status` (how the last run ended), `failures` (this boot), `xdg/` (the greeter's runtime directory: Wayland and sway sockets), `sway.log`, `ui.log` |
| `/var/cache/basalt-greeter` | `state.json`: the last user, each person's session, large text, high contrast, language. Never a password. Also the greeter user's caches (Mesa, fontconfig, QML) |

Both are created by `basalt-greeter.conf` in tmpfiles.d, owned by greetd's
user.

### Several monitors

The layout an administrator kept. When a person who administers the
computer keeps a display layout in Settings, Displays, the shell copies
it for the login screen (`/var/lib/basalt-greeter/displays.json`, written
by a small root helper through pkexec; who may write it and how it is
checked: [design.md, Displays](design.md#displays)). When the greeter
starts, and whenever monitors are connected or unplugged, it applies the
layout kept for exactly the monitors connected: their arrangement, modes,
scales and orientation, as after login.

The login card, the people and the top bar's controls are on one monitor,
the main display: the one the person chose in Settings, Displays (the
copy names it), else the laptop's built-in panel when it is in use, else
the largest display in use. A built-in panel behind a closed lid is
never chosen while another display is in use (the greeter reads
`/proc/acpi/button/lid` when it starts, when monitors change, and every
few seconds), and a panel the layout turns off is not in use. The
pointer and the keyboard start there. Moving the pointer onto another
monitor takes the card along. The other monitors show the wallpaper and
the clock.

Scale without a kept layout: the greeter's sway starts every monitor at
scale 1, which is tiny on a high density laptop panel. The greeter reads
each monitor's physical size from its EDID and gives every monitor at
scale 1 the shell's readable default scale (a 16-inch 2560x1600 panel gets
150%; the rule is in [design.md, Displays](design.md#displays)).

### The disk password before it (known issue)

On a laptop with two GPUs (Intel for the panel, NVIDIA on nouveau for the
HDMI port), the boot splash's passphrase card can end up in a corner of a
display, smaller than the screen. What happens: Plymouth starts on
simpledrm, the firmware's framebuffer, about two seconds before the real
display drivers load; when i915 takes the panel over, and when nouveau
brings up the external monitor, the displays change size and a display
is added. The Basalt theme (plymouth-theme-basalt, `basalt.script`) reads
`Window.GetWidth()` and `Window.GetHeight()` once, when it loads, and
places everything with those numbers, so after the switch it keeps
drawing for the firmware's size, and it draws every display with the
first display's layout (the ultrawide monitor gets a layout made for the
panel). The fix belongs in the theme, in the Basalt OS repository: lay the
scene out again when the size reported changes (checked in the refresh
callback), and per display (`Window.GetWidth(index)`). Starting Plymouth
only once a real driver is there (`plymouth.use-simpledrm=0`) would avoid
the switch, at the cost of a later splash. This repository's greeter is
not involved: it starts after the disk is unlocked.

### When it cannot run

`greeter-session` starts the text login (tuigreet, with the Basalt session
as default) instead of the graphical screen when:

- `/etc/basalt/greeter.conf` says `GREETER=text`;
- there is no display device (`/dev/dri/card*`);
- the graphical greeter failed twice since boot;
- the graphical greeter fails now: it crashed, sway could not start, or the
  screen never reported itself drawn within 30 seconds (the watchdog in
  `greeter-ui` waits for `/run/basalt-greeter/ready`). tuigreet starts at
  once on the same terminal. A login conversation the graphical screen
  left open in greetd (it asks for the remembered person's password as it
  starts) is ended first, by `/usr/libexec/basalt-shell/basalt-greetd-cancel`,
  so the text login starts clean.

Each fallback is written to the journal (`journalctl -t basalt-greeter`).

### Configuration

`/etc/basalt/greeter.conf`:

| Key | Default | |
|---|---|---|
| `GREETER` | `graphical` | `text` for the text login |
| `THEME` | `basalt` | `basalt`, `lichen` or `tide` |
| `MODE` | `dark` | `dark` or `light` |
| `HIDE_USERS` | | user names not listed (comma separated) |
| `DEFAULT_SESSION` | `basalt-sway.desktop` | for people who never logged in here |

The login screen does not read people's own theme settings: it cannot
read their home directories (see below), and the theme is a system
choice. An administrator sets it here.

## GNOME as a fallback

`basalt-desktop-gnome-fallback` installs GNOME next to the Basalt session;
the login screen lists "GNOME" next to "Basalt". gdm comes with it
(gnome-shell needs gdm-libs), and basalt-desktop's preset disables
gdm.service, so greetd stays the display manager. GNOME cannot lock the
screen without GDM, so while the person uses GNOME the display manager
should be GDM: Settings, About, "Use GNOME's login screen" asks the system
assistant to store a `desktop.fallback` proposal (`basalt fallback gnome
--json` through the read helper), shows it, and applies it like any system
change (an administrator's password, or the approval gate). The
assistant's executor switches the units; the change takes effect at the
next restart and nothing happens to the running sessions. "Use the Basalt
login screen again" (or `sudo basalt fallback basalt --apply` in a
terminal) goes back. The shell never enables or disables a unit itself.

A switch made in a terminal is easy to forget until the next morning's
start. While a Basalt session runs, the shell daemon reads where
`display-manager.service` points (a readlink, about once a minute, no
privilege) and, when the login screen of the next start is not Basalt's
(GDM, or any display manager other than greetd), tells it once in a
notification ("Next start: GNOME's login screen") that opens Settings,
About. There, at the top of the section, a card says the same for as
long as it is true, what it means (Basalt is still in that login
screen's session list; nothing changes before a restart) and how to go
back: the button above, which goes through the same confirmation, or the
command `sudo basalt fallback basalt --apply`. Switching back clears the
reminder, so a later switch is told again. Not in headless or nested
sessions.

## Security

- SELinux: the graphical greeter runs in `basalt_greeter_t`
  (`selinux/basalt_greeter.te`, package basalt-greeter-selinux), entered
  when greetd's greeter (`xdm_t`) runs `/usr/libexec/basalt-greeter/basalt-greeter`.
  It may use the display and input devices logind hands over, connect to
  greetd's socket, read `/etc/passwd`, AccountsService pictures, the
  session files, themes and fonts, talk to logind, NetworkManager and
  UPower on the system bus, and write its two directories. It has no
  access to `/etc/shadow`, to home directories or user runtime
  directories, no session bus, no network sockets; QML runs interpreted
  (no executable memory for QML; Mesa's software renderer still needs
  `execmem` on machines without a GPU). The text fallback runs in greetd's
  own domain, so a broken policy cannot lock anyone out.
- The password goes from the field to greetd and nowhere else: it is
  never logged (basalt-greetd-ipc never prints a request, and the greeter
  turns debug output off), never written, and cleared from the field as
  soon as it is sent.
- The greeter's environment cannot steer Qt (no plugin or import paths,
  no preload).

## Tests

- `make test-greeter` (Node): the greeter's logic, `greeter/logic.js`
  (passwd and session files, quoting of `Exec`, session and user choice,
  language, PAM messages, Caps Lock, the remembered state).
- `go test ./internal/greetd/`: greetd's protocol and a fake greetd with
  greetd 0.10's answers, among them the error it sends for the cancel
  that follows a refused password (the greeter must not show it).
- `go test ./internal/i18n/`: every message of the greeter has a
  translation in every catalog (`greeter/locale/`).
- `lab/greeter/e2e-fake.sh`: the real UI in a headless sway against the
  fake greetd, typed into with wtype: wrong password, right password,
  each person's remembered session, status 0, no password in any log.
- In a lab VM (`lab/greeter/`): the real greetd and PAM, two people, wrong
  password, session choice, power menu, the fallback to tuigreet, SELinux
  enforcing with no denials.
