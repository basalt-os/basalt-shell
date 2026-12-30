# basalt-shell

> Pre-release prototype (0.12.0). Expect breaking changes. Part of
> [Basalt OS](https://basalt-os.org), a Linux distribution built as a
> Fedora remix; not affiliated with or endorsed by the Fedora Project or
> Red Hat.

The desktop shell of Basalt OS: a panel, an application launcher,
notifications, quick settings, an "Ask the system" command bar and an
activity feed, all drawn from one set of design tokens that anyone can
change live from a settings page. A model, local by default, can
coordinate the whole desktop through typed actions (windows, workspaces,
applications, theme, notifications, settings) over a local MCP server;
every change it asks for waits for the person's confirmation on a sheet in
the shell and is written to a hash-chained activity log. Only the shell
UI's SELinux domain can confirm; agents run confined and can only ask.

Hold Super+V and speak: speech is turned into text on the computer
(whisper.cpp; nothing is kept), and the words go into the focused text
field as dictation, or to the assistant, which can find files, read and
summarize e-mail and web pages, reply to an e-mail, and move or rename
files. Every action is shown exactly and waits for the person's
confirmation; content the assistant reads is treated as data, never as
instructions ([docs/voice.md](docs/voice.md)).

Settings, Additional drivers, finds the graphics hardware and, on Basalt
OS, installs the NVIDIA driver for Turing and newer GPUs from the opt-in
basalt-nonfree repositories without a terminal: it says plainly why an
install cannot work yet, turns the testing channel on with its consent,
guides the Secure Boot key enrollment, shows what changes and the NVIDIA
license first, goes through the system assistant's confirmation, follows
the install step by step, and after the restart shows the trial's result
with remove and rollback ([docs/design.md](docs/design.md#additional-drivers)).

Settings, Updates and channels checks for updates and installs them with
a snapshot first, undoes the last update, and turns Basalt OS's channels
(testing ones with a clear consent) and other software sources on and
off, each one through the system assistant's confirmation and with its
signing key shown ([docs/design.md](docs/design.md#updates-and-channels)).
It only says the system is up to date when every software source was
checked; a source that could not be checked is named with the reason and
what to do, and `basalt-shell updates` prints the same for support.

Settings, Keyboard sets your layouts (search by name, reorder, remove;
Brazilian ABNT2, US international and every layout of the system's XKB
data), the switch key, Caps Lock, a compose key and key repeat, live and
for you only; the panel shows the layout in use. "Use my layouts there
too" asks the system assistant to set them for the login screen and new
accounts, with the same confirmation as every system change
([docs/design.md](docs/design.md#keyboard)).

Settings, Displays sets the scale of each display (with a readable
default for a high density panel, from its physical size), its
resolution, refresh rate and orientation, which displays are in use and
how they are arranged. A change that could leave a screen unreadable
waits to be kept and goes back by itself after 20 seconds, and kept
settings come back whenever the same monitors are connected
([docs/design.md](docs/design.md#displays)). The login screen uses the
layout an administrator kept, with the login card on the main display:
the one chosen in Settings, Displays, else the built-in panel (not
behind a closed lid), else the largest.

The panel's network item shows the cable, Wi-Fi and every VPN and
WireGuard connection with a switch, what each one is doing and why it
failed; a VPN password or one time code that NetworkManager does not hold
is asked in the shell's own dialog (the shell is the session's
NetworkManager secret agent, and finds passwords saved in the keyring
under GNOME). Settings, Network lists the connections, imports OpenVPN and
WireGuard files and opens the network editor for the rest. Agents only
read whether the computer is online
([docs/design.md](docs/design.md#network)).

Settings, Bluetooth pairs, connects and forgets devices; Settings, Mouse
and touchpad sets speed, scrolling and tapping, and the touchpad turns on
and off from quick settings or its key
([docs/design.md](docs/design.md#bluetooth)).

Settings, Snapshots lists the system's snapshots with what made each one,
takes one, deletes old ones, and rolls the system back to one, each change
through the system assistant's confirmation
([docs/design.md](docs/design.md#snapshots)).

A dock keeps your pinned applications and the running ones at the
bottom of the screen (or a side): a click opens an app or goes to its
window, middle click opens a new one, right click pins, unpins and shows
the app's actions, Super+Alt+1 to 9 reach the first nine icons. Settings,
Dock sets it always visible or hiding under windows, its edge, the icon
size and the displays it shows on
([docs/design.md](docs/design.md#dock)). The panel shows on every display
or on one (Settings, Appearance), and a display is named the same way on
every page ("LG ULTRAWIDE", "Built-in display").

In a desktop session the daemon and the UI run as user units: a crash
brings them back, `basalt-shell-ui restart` restarts the shell without
logging out (windows stay open), and after an update installed under a
running session the shell asks for that restart instead of mixing old and
new parts ([docs/design.md](docs/design.md#starting-restarting-and-updating-the-shell)).

Print freezes every display and opens the screenshot tool: select an
area (across displays at different scales, at their native pixels), a
window or the whole display, draw arrows, shapes, text and numbered
steps, blur or pixelate what is private, then copy it, save it to
`~/Pictures/Screenshots` or both; Shift+Print and Alt+Print start on the
display or the focused window, and Settings, Keyboard changes the keys
([docs/screenshots.md](docs/screenshots.md)).

When a part of the desktop crashes, a notice says so (at the next login
when the compositor went down with the session) and shows the exact text
a report would carry; Report opens a prefilled public issue in the
browser, nothing is sent otherwise
([docs/crash-reports.md](docs/crash-reports.md)).

Every key of the desktop is in one table:
[docs/design.md](docs/design.md#desktop-shortcuts).

The shell runs on sway (the default; on SwayFX, when installed, with
rounded corners, shadows, blur and dimmed inactive windows from the
theme's tokens, turned off on weak hardware; also headless, without a
display or GPU, for agents in VMs and servers) and, optionally, on niri
(the basalt-shell-niri package), through one adapter interface. Windows
float by default; tiling is one key away.

![The command bar proposing a theme change, on niri](media/niri/05-commandbar-proposal.webp)

| | |
|---|---|
| ![An MCP request waiting for the person](media/swayfx/07-mcp-sheet.webp) | ![Settings: theme, mode, accent, shape and size](media/niri/04-settings-appearance.webp) |
| An agent's request over MCP waits for the person | Settings: every change applies live, to the shell and to apps |
| ![The launcher](media/niri/02-launcher-search.webp) | ![The system assistant explains a failed service](media/niri/06-assistant-report.webp) |
| The launcher | The command bar asking the Basalt OS system assistant |

More screenshots and short recordings are in [media/](media/).

## Status

A working prototype, not yet a release: everything below runs on sway and
niri on Fedora 44, in a lab VM and in the container described under "Try
it". Before 1.0 it still needs more typed actions, an independent review
of the confirmation boundary, and more translations (today English and
Brazilian Portuguese). The packages are in Basalt OS's opt-in
basalt-testing repository; elsewhere, build them from source (below) or
try the shell in a container.

## Pieces

| Piece | What |
|---|---|
| `basalt-shelld` | the daemon. Go, no third-party modules. Desktop state from the compositor adapter, design tokens and themes, the closed set of typed actions, proposals and confirmations, the audit log, the local socket (peer checked by SELinux context), application appearance (GTK, libadwaita, Qt 5 and 6, portals), screen capture and virtual input for agents |
| `basalt-shell-ui` | Quickshell (Qt 6 / QML): panel, dock, launcher, command bar, confirmation sheet, agent-control indicator, quick settings, notification center, activity feed, settings window, polkit dialog, wallpaper, lock screen |
| `basalt-lock` | locks the session (Super+L, the power menu, idle, before sleep, `loginctl lock-session`): the shell's lock screen through ext-session-lock-v1, unlocked only by PAM (`/etc/pam.d/basalt-lock`); a themed swaylock when the shell UI is not running or stops while locked |
| `basalt-shell mcp` | MCP server on stdio for a local model or any MCP client (confined in `basalt_agent_mcp_t`) |
| `basalt-shell ctl`, `propose`, `screenshot` | the same from scripts |
| `basalt-greeter` | the login screen: a greetd greeter in Quickshell, run by a locked-down sway, confined in `basalt_greeter_t`; the text login (tuigreet) takes over when it cannot run ([docs/greeter.md](docs/greeter.md)) |
| `basalt-session sway, niri or headless` | starts a session; login entries "Basalt" and "Basalt (niri)"; `basalt-headless.service` |
| `selinux/` | the `basalt_shell` policy module (docs/selinux.md), built on the agent family's `basalt_agent_base` |

How it works and why: [docs/design.md](docs/design.md). The
confirmation boundary: [docs/selinux.md](docs/selinux.md). A desktop for
agents without a display: [docs/headless.md](docs/headless.md). The
command bar's local model: [docs/command-bar.md](docs/command-bar.md).
Voice, dictation and the skills: [docs/voice.md](docs/voice.md). The
screenshot tool: [docs/screenshots.md](docs/screenshots.md). The login
screen: [docs/greeter.md](docs/greeter.md). Problem reports:
[docs/crash-reports.md](docs/crash-reports.md). Memory:
[docs/performance.md](docs/performance.md). What the 0.1.0 prototype measured (SwayFX against niri):
[docs/prototype-report.md](docs/prototype-report.md).

## Try it

Pick one.

1. In a window of your current Wayland desktop, nothing installed on your
   system (podman, Mesa GPU):

   ```sh
   git clone https://github.com/basalt-os/basalt-shell.git
   cd basalt-shell
   scripts/try-podman.sh sway     # or: scripts/try-podman.sh niri
   ```

   The first run builds a Fedora 44 image with sway, niri and Quickshell
   (a few minutes). Close the window (or Super+Shift+E) to stop.

2. Installed on Fedora 44 or newer (everything from Fedora):

   ```sh
   scripts/install.sh
   scripts/try-nested.sh sway     # a nested window first, if you like
   ```

   Then log out and pick "Basalt" or "Basalt (niri)". The SELinux policy
   comes with the RPMs (`make rpm`).

3. Headless, for an agent: `systemctl --user start basalt-headless`
   ([docs/headless.md](docs/headless.md)).

4. On Basalt OS, from the opt-in testing repository:

   ```sh
   sudo dnf config-manager setopt basalt-testing.enabled=1
   sudo dnf install basalt-desktop
   ```

   `basalt-desktop` brings the session, the login screen and the default
   apps; the installer's desktop edition installs the same set.

Keys: Super+Space launcher, Super+A command bar, Super+S quick settings,
Super+N notifications, Super+Comma settings, Super+Return terminal,
Super+T float or tile, Super+Q close, Super+Up maximize, Super+Left and
Super+Right snap, Super+Down restore, Super+H minimize (the panel's window
list brings it back), Super and a keypad digit the window grid (3x3:
7 8 9 the top row, a second digit while Super is held spans both cells;
Super+Ctrl with 7 8 9 / U I O / J K L without a keypad, once turned on in
Settings, Windows), Super+Alt+Space
window menu, Super+1..5 workspaces,
Super+Shift+Escape stop an agent's control session, Super+Shift+Space
next keyboard layout, Super+L lock,
Super+Shift+E the power menu (lock, log out, suspend, restart, power off;
also the power button at the right end of the panel and in quick
settings), Ctrl+Alt+Tab or Super+B the panel (then Left and Right along
it; Ctrl+Alt+Tab again, the dock), Super+Alt+1..9 the dock's icons. Everything in the shell works with the keyboard: Tab and Shift+Tab
between groups, arrows inside them, Return or Space, Escape back to where
you came from ([docs/design.md](docs/design.md#keyboard-and-focus)).

Things to type in the command bar: "make it darker with rounder corners",
"light mode", "use the lichen theme", "accent green", "bigger text",
"arrange windows side by side", "open text editor", "move firefox to
workspace 2", "reduce motion", and with the Basalt OS system assistant
installed: "what time is it", "why nginx", "disk", "snapshots".

## Let a model drive it

```json
{ "mcpServers": { "basalt-shell": { "command": "basalt-shell", "args": ["mcp"] } } }
```

Read tools: `desktop_state`, `toplevels_list`, `theme_get`, `apps_list`,
`activity_recent`, `proposal_status`, `agent_control_status`,
`network_status`, `pointer_status`, `bluetooth_status`. Write tools:
`window_focus`, `window_close`, `window_move`, `window_set_floating`,
`window_set_state`, `window_to_workspace`, `windows_arrange`, `workspace_switch`,
`app_launch`, `theme_set_tokens`, `theme_switch`, `theme_reset`,
`motion_set`, `notification_show`, `settings_open`, `shell_open`, and
`desktop_plan` for several of them confirmed once. A write tool returns
after the person confirms or declines.

Last resort, for apps without a typed action: `screen_capture` (a PNG of
a screen or window, confirmed per screenshot) and
`agent_control_request` (a visible, time-limited control session,
confirmed by the person) with `input_type_text`, `input_key`,
`input_pointer_move`, `input_pointer_click`, `input_scroll` and
`agent_control_stop`.

From a script:

```sh
basalt-shell ctl desktop
basalt-shell propose theme.set_tokens '{"tokens": {"radius.md": 16}}' --wait 60
basalt-shell screenshot --window foot > foot.png
basalt-shell audit verify
```

## Make it yours

Settings (Super+Comma): theme, light or dark, accent color, corner
roundness, text size, spacing, panel position and opacity; every token on
the Design tokens page; "Save as theme" keeps the look as a theme file in
`~/.config/basalt-shell/themes/`. Themes are JSON: copy one from
`/usr/share/basalt-shell/themes/` and edit it. Local compositor additions
go in `~/.config/basalt-shell/sway.d/` (sway; a binding there replaces the
shell's for the same keys without sway's error bar, and a line sway cannot
read shows as a notification with the file and the line) or the copied
niri config.

## Build

```sh
make build test               # Go 1.27.4 or newer (scripts/go-toolchain.sh)
make install PREFIX=/usr/local
scripts/build-selinux.sh      # the SELinux module in a Fedora container (needs basalt_agent_base)
make rpm                      # basalt-shell and basalt-shell-selinux RPMs in a Fedora container
```

## Layout

```
cmd/basalt-shelld/      the daemon
cmd/basalt-shell/       MCP server, ctl (the agent side)
cmd/basalt-shell-ui-launch/  entry point of the UI's SELinux domain
cmd/basalt-settings-launch/  entry point of Settings' SELinux domain
internal/compositor/    adapter interface; sway (i3 IPC), niri, fake (tests)
internal/agentio/       screen capture (grim) and virtual keyboard (wtype)
internal/wlvirt/        the daemon's own Wayland virtual keyboard and pointer
internal/theme/         tokens, themes, settings, color math
internal/shell/         typed actions, proposals, IPC server, command bar, launch
internal/mcp/           MCP server and IPC client
internal/intent/        command bar understanding: rules, the local model
internal/assistant/     bridge to the Basalt OS system assistant
internal/appearance/    gsettings, GTK css, qt6ct
internal/audit/         hash-chained log
shell/                  Quickshell QML
themes/                 Basalt, Lichen, Tide
config/                 sway and niri configs, sessions, portals, polkit, systemd
selinux/                basalt_shell policy module
bin/, libexec/          session scripts, assistant read helper
lab/                    desktop profile for the installer, lab VM
scripts/                install, try (podman, nested), RPM, development
media/                  screenshots and recordings from the lab
```

## Contributing and security

Issues and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).
Report security problems privately, as [SECURITY.md](SECURITY.md) explains.
The OpenBasalt [code of conduct](CODE_OF_CONDUCT.md) applies.

## License

Code: Apache License 2.0 ([LICENSE](LICENSE), [NOTICE](NOTICE)). Wallpapers from the Basalt
OS branding kit: CC-BY-SA-4.0 ([LICENSE-artwork](LICENSE-artwork)).
Quickshell is LGPL-3.0, sway MIT, niri GPL-3.0; they are
separate programs the shell runs on, not part of this repository.
