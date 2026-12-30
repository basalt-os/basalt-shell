# Basalt shell design

Status: prototype (0.2.0). This document describes how the shell is put
together and why. Measurements, the compositor comparison and open
questions of 0.1.0 are in [prototype-report.md](prototype-report.md).
The confirmation boundary is in [selinux.md](selinux.md), the headless
session for agents in [headless.md](headless.md) and the command bar's
local model in [command-bar.md](command-bar.md).

Decided (2026-10-03, after the 0.1.0 comparison in
[prototype-report.md](prototype-report.md)): functionality and the best API for models
and MCP come before looks. The default compositor is upstream sway from
Fedora (runs without a GPU and headless, the most complete IPC, wlroots
protocols for screen capture, virtual input and toplevel lists); niri is
an optional second session (basalt-shell-niri). Since 2026-10-04 the sway
session runs on SwayFX where Basalt OS ships it (same i3 IPC).

## Goals

- An AI-native desktop: a model (local by default, or one the person plugs
  in) can coordinate the whole desktop through typed actions, never by
  driving the mouse, and never without the person's confirmation.
- Our own shell, beautiful and easy for end users to change: one set of
  design tokens, editable from a settings page, applied live.
- Compositor-agnostic: the shell talks to the compositor through one
  adapter interface, so the compositor can be swapped later. sway is the
  default and also runs headless, for agents in VMs and servers.
- What people expect from a desktop: windows float by default, tiling is
  optional; regular apps (GTK, libadwaita, Qt, Electron, X11, Flatpak)
  work and follow the theme.
- Subtle animations, with a reduced-motion setting, turned off
  automatically on weak hardware.

## Components

```
                 person                                   agents
                   |                                         |
   Quickshell UI (QML, role "ui")              basalt-shell mcp (stdio)    basalt-shell ctl / scripts
   panel, launcher, command bar,                       |                          |
   confirmation sheet, settings, ...                   +------------+-------------+
   SELinux: basalt_shell_ui_t                          |  role "agent", SELinux: basalt_agent_mcp_t
                   |                                                |
                   +---------------- Unix socket -------------------+
                                $XDG_RUNTIME_DIR/basalt-shell/shell.sock
                         (role from SO_PEERCRED + SO_PEERSEC of the peer)
                                          |
                               basalt-shelld (Go), SELinux: basalt_shell_t
        +----------------+----------------+-----------------+------------------+
        |                |                |                 |                  |
  compositor adapter  theme store    typed actions     audit log        appearance sync
  sway (i3 IPC)        tokens, themes, + proposals     (hash chain)     gsettings, portal,
  niri (JSON socket)   settings.json   (confirmation)                   GTK css, qt5ct, qt6ct
        |
  agents' last resort: grim (screencopy), wtype and the daemon's own
  virtual keyboard and pointer (wlvirt), behind confirmation and a
  visible control session
                                          |
                               system assistant bridge
                               (basalt CLI: read through a polkit helper,
                                apply through basalt apply --confirm)
```

- `basalt-shelld` (the daemon) is the single owner of desktop state and of
  every change. It has no third-party Go modules.
- `basalt-shell-ui` runs Quickshell (Qt 6 / QML) with the shell's QML
  through `basalt-shell-ui-launch`, the entry point of the UI's SELinux
  domain. The UI holds no logic that changes the desktop: it asks the
  daemon.
- `basalt-settings` is Settings, a Quickshell program of its own with the
  same QML that runs only while its window is open (SELinux:
  `basalt_settings_t`, daemon role `settings`: the person's own settings
  changes, never a confirmation). See "Settings, a program of its own".
- `basalt-shell mcp` is an MCP server (protocol 2025-06-18, stdio). It is
  just another client of the daemon's socket, with the agent role.
- `basalt-shell ctl OP [JSON]` and `basalt-shell propose ACTION [JSON]` are
  the local IPC from scripts.

## IPC protocol

Newline-delimited JSON over a Unix socket (mode 0600, directory 0700).
A request line is at most 1 MiB, newline included (48 MiB once the
connection holds the shell UI role, for a screenshot's drawings): the
daemon never reads further into a line and closes a connection that
passes its limit.

```
-> {"id": 1, "op": "hello", "args": {"role": "ui", "client": "quickshell"}}
<- {"id": 1, "ok": true, "result": {"role": "ui", "version": "0.1.0"}}
-> {"id": 2, "op": "propose", "args": {"calls": [{"action": "theme.set_tokens", "args": {"tokens": {"radius.md": 14}}}], "wait": 120}}
<- {"id": 2, "ok": true, "result": {"id": "d-1a2b3c4d", "status": "applied", "steps": [...], "diff": [...]}}
<- {"event": "theme", "data": {...}}          (ui role only: desktop, theme, proposal, activity, notify, ui)
```

| Op | Who | What |
|---|---|---|
| `state`, `desktop`, `theme`, `apps`, `actions`, `activity`, `pending`, `proposal` | any | read (`activity`: `n` or `limit` records, the most recent ones, counted after the agent view; `newest_first`; the shell UI's `state` also carries the confirmations Settings waits for and the shortcut recorder, so a UI that restarts shows them again); an agent reads `activity` through its view (its own records in full, the rest coarse and name free, no hashes) and the proposals of others as id, origin and status only ([selinux.md](selinux.md), "Who reads the activity log") |
| `propose` (optionally `wait`), `wait` | any | ask for typed actions; they run only after the person confirms |
| `plan` (optionally `wait`) | agents | several typed actions confirmed once, run in order (Plans, below) |
| `execute` | ui | run actions the person started in the UI (a click, a slider) |
| `decide` | ui | confirm or decline a proposal (a plan with `plan_hash`, the hash of the plan the sheet showed) |
| `ask` | ui | command bar request (understand, then propose) |
| `theme.save_as`, `reload` | ui | save the current look as a user theme, reload theme files |
| `choose` | any | ask the person to pick one of fixed options (the screen-share output chooser); waits for the answer |
| `chosen` | ui | the person's answer to a `choose` |
| `assistant.pending` | any | the system assistant's proposals (agents: id, kind, status, never the report) |
| `assistant.show` | ui | one system assistant report in full |
| `assistant.apply`, `assistant.ignore` | ui | the system assistant's own confirmation flow |
| `drivers.state` | any (agents: GPU vendor, class and support, the recommendation, the driver's state, Secure Boot; no PCI ids, names or license text) | Additional drivers: the report basalt-drivers-refresh.service writes, read with `basalt drivers --json --cached` (GPUs, the driver that fits, its state, the NVIDIA license text, the `page` block), plus `mok_attempt` (what became of a key enrollment asked for here), or `{"coming_soon": true}` with an assistant older than `basalt drivers` |
| `drivers.progress` | any | the step of a driver change being applied (`basalt drivers progress --json`) |
| `drivers.propose`, `drivers.remove`, `drivers.rollback` | ui | store the assistant's driver.install proposal (with `license`, the SHA-256 of the license text the person accepted; refused without it), driver.remove, or the rollback to the snapshot taken before the install, for the confirmation step |
| `drivers.mok` | ui | store the assistant's mok.enroll proposal (the Basalt kernel module CA) and return its one-time password, which is never logged or stored |
| `updates.state`, `channels.state` | any (agents: the counts, sizes, times and states; Basalt's own channels; not the packages, the history or the person's sources) | Updates and channels: the assistant's `basalt updates --json` and `basalt channels --json`, or `{"coming_soon": true}` with an assistant older than them |
| `updates.check` | ui | update.check: the assistant's unit basalt-updates-check.service refreshes the package lists and the report (nothing is installed) |
| `updates.restart` | ui | the restart into a staged offline update, when the power menu's countdown ends: the assistant's unit basalt-offline-reboot.service |
| `updates.propose`, `updates.rollback`, `channels.propose` | ui | store the assistant's update.install, update.rollback, repo.enable, repo.disable, source.add or source.remove proposal for the confirmation step |
| `snapshots.state` | any | Settings, Snapshots: the assistant's `basalt snapshots page --json --cached` for the person (and a measure of sizes and package summaries started in the background, event `snapshots` to Settings); for agents only whether snapshots work, how many, the oldest and newest dates and the total size; `{"coming_soon": true}` with an assistant older than the page |
| `snapshots.changes` | ui, settings | what differs between a snapshot and the system now: its packages, or the changed files when asked (capped), written by the assistant's unit `basalt-snapshots-report@packages-N` or `@files-N` |
| `snapshots.propose` | ui, settings | store the assistant's snapshot.rollback, snapshot.delete (one or several, a cleanup with the list its preview showed) or snapshot.create proposal for the confirmation step |
| `snapshots.keep` | ui | started read-only from the boot menu's snapshot: keep it (the assistant's unit basalt-snapshot-keep.service, an administrator's password), after the person confirmed `settings.confirm` kind `snapshot-keep` on the shell's sheet |
| `keyboard.state`, `keyboard.layouts`, `keyboard.indicator` | any (agents: how many layouts and which one is active, not the layouts) | Settings, Keyboard: the person's settings, the system's keyboard, the layouts in use; every layout and variant of the XKB registry for the picker; the panel's indicator (labels, the active one) |
| `keyboard.set`, `keyboard.switch` | ui | save and apply the person's keyboard (checked against the XKB registry); switch to the next layout or to one |
| `keyboard.system` | ui | store the assistant's keyboard.system proposal (the login screen, the console, new accounts) for the confirmation step |
| `network.status` | any | the coarse network status: online or not, over what kind of link, NetworkManager's connectivity check, whether a VPN is up, whether Wi-Fi is on (no names, networks or addresses) |
| `network.state` | ui | the panel's network popover and Settings, Network: devices, the Wi-Fi networks in range, saved connections, VPNs, why an activation failed, airplane mode, and the secret requests waiting |
| `network.connect`, `network.disconnect`, `network.forget`, `network.autoconnect`, `network.wifi.connect`, `network.wifi.radio`, `network.wifi.scan`, `network.airplane`, `network.import`, `network.settings` | ui | the person's network changes, each audited (never a password) |
| `network.secrets.answer`, `network.secrets.cancel` | ui | the person's answer to a secret request of NetworkManager (a VPN password, a one time code) |
| `pointer.status` | any | the coarse touchpad state: whether there is a touchpad and whether it is on (no device names) |
| `pointer.state` | ui, settings | Settings, Mouse and touchpad: the person's settings, the devices and what they support |
| `pointer.set`, `pointer.touchpad` | ui, settings | the person's mouse and touchpad changes; the touchpad on, off or toggled (the tile, the touchpad keys, the shortcut); not right after agent input, audited |
| `bluetooth.status` | any | the coarse Bluetooth status: whether there is Bluetooth, on or off, blocked, how many devices are connected by type (no names or addresses) |
| `bluetooth.state` | ui, settings | the panel's Bluetooth popover and Settings, Bluetooth: the adapter, the devices, rfkill, what each device is doing |
| `bluetooth.power`, `bluetooth.discoverable`, `bluetooth.scan`, `bluetooth.pair`, `bluetooth.connect`, `bluetooth.disconnect`, `bluetooth.forget`, `bluetooth.trust`, `bluetooth.untrust`, `bluetooth.cancel` | ui, settings | the person's Bluetooth changes, each audited with the device's name (scanning is not a change) |
| `bluetooth.questions`, `bluetooth.answer` | ui | the pairing agent's questions waiting, and the person's answer (a PIN or passkey is never logged) |
| `toplevels` | any | the windows (with their foreign-toplevel identifiers) |
| `capture` | agent | a screenshot for this agent: confirmed by the person, or inside its control session |
| `input` | agent | one synthetic input step (type, key, move, click, scroll), only inside the agent's control session |
| `control`, `control.stop` | any | the control session (another agent's without its reason); anyone may stop it, and a running plan with it |
| `ui.state` | ui | the UI tells whether it shows a modal dialog: its confirmation sheet (`sheet`) apart from its other dialogs (`dialog`), and whether one of its panels or menus holds the keyboard (`surface`) |
| `audit.verify` | any | check the activity log's chain |

Roles. Every connection starts as `agent`. The `ui` role is granted only
to a peer of the same user (SO_PEERCRED) whose SELinux domain (SO_PEERSEC)
is the shell UI's, `basalt_shell_ui_t`, running Quickshell, and only to
one connection at a time. Agents (`basalt_agent_mcp_t` and the rest of
the agent family) can read and propose, never confirm. Without the Basalt
policy the daemon falls back to the program name and says so. Details,
tests and limits: [selinux.md](selinux.md). Writes from agents are always
proposals, whatever they claim to be.

## Typed actions

The closed set (16 kinds, plus 2 that only agents may propose: below).
Each has a JSON-schema of parameters, strict validation, a human summary,
and runs only through the daemon:

| Action | Parameters |
|---|---|
| `window.focus`, `window.close` | window (id, app id, the desktop id the app was launched with, title fragment or "focused"; several matches are an error for an agent, which lists them) |
| `window.move` | window, x, y, width, height (floats the window) |
| `window.set_floating` | window, floating |
| `window.set_state` | window, state: normal, minimized, maximized, left, right (the shell remembers the size to restore) |
| `window.to_workspace` | window, workspace |
| `windows.arrange` | layout: grid, columns, rows, cascade, center, tile, float; workspace; windows (the ids to arrange, default every window of the workspace) |
| `workspace.switch` | workspace |
| `app.launch` | app (installed desktop entry only; no free-form command), workspace (default: the focused one when asked) |
| `theme.set_tokens` | tokens {key: value}, mode |
| `theme.switch` | theme, mode (light, dark, toggle), reset |
| `theme.reset` | tokens (default: all) |
| `motion.set` | motion: auto, full, reduced |
| `notification.show` | summary, body, urgency |
| `settings.open` | page |
| `shell.open` | surface: launcher, commandbar, quicksettings, activity, notifications, settings |
| `session.power` | op: lock, logout, suspend, restart, poweroff (the person only: see Session) |

Actions marked for the person only (`text.insert`, `mail.send`,
`files.move`, `voice.answers.set`, `session.power`) are planned only from
the person's own words in the command bar or by voice and confirmed in
the shell; they are not MCP tools and an agent's proposal of them is
refused. `session.power` may also be run by the shell UI's power menu,
after its own confirmation.

Read tools for MCP: `desktop_state`, `toplevels_list`, `theme_get`,
`apps_list`, `activity_recent` (newest first, `limit`),
`proposal_status`, `agent_control_status`, `network_status`,
`pointer_status`, `bluetooth_status`. Write tools are the actions above,
named with underscores (`window_move`, `theme_set_tokens` and so on),
`desktop_plan` (Plans, below) and the last-resort tools below.

An agent's `app.launch` waits, up to 5 seconds, for the new window: it
gives the window's id back (the next request can name it) and keeps the
window on the workspace the person was on when the agent asked, or on
the one the agent named. sway places a new window on the focused
workspace when it maps and niri on the active workspace of the focused
output; neither lets a program started outside the compositor's own
exec choose, so when the focus went elsewhere meanwhile (another
output, a sheet that took the keyboard) the shell moves the window
there and focuses it once it maps. The confirmation sheet closes while
the launch waits (the proposal shows as running).

## Agents' last resort: screen and input

For applications without a typed action, the MCP server offers what
wlroots makes possible, always through the daemon (agents cannot reach
the Wayland socket themselves):

| Tool | Rule |
|---|---|
| `screen_capture` (`screen.capture`) | a PNG of an output or a window (grim, wlroots screencopy; a single window through ext-image-copy-capture where the compositor has it, else its area of the screen); each screenshot is confirmed on the sheet, which says the agent will see the screen; the image goes to that agent only (not to the log, not kept) |
| `agent_control_request` (`agent.control`) | a control session of 1 to 15 minutes, confirmed on the sheet with a warning; bound to the requesting process |
| `input_type_text`, `input_key`, `input_pointer_move`, `input_pointer_click`, `input_scroll` | only inside that session: text and keys through the virtual keyboard protocol (wtype), the pointer through the daemon's own virtual pointer (`zwlr_virtual_pointer_v1`, absolute positions in layout coordinates) |
| `agent_control_stop` | ends the session |

While a session runs, every screen has a frame and a banner saying which
agent controls the desktop, the time left and a Stop button; the panel
shows "Agent in control"; Super+Shift+Escape stops it. A screenshot
outside a session flashes a short banner. Input is refused while the
person has a confirmation, a choice or an authentication dialog open, and
while a terminal, a window of the shell itself (Settings) or a system tool (settings, firewall, disks, packages,
password managers) has the keyboard focus or lies under the pointer
target; when the focused window cannot be identified, input is refused
too. Text is typed in pieces of at most 16 characters, line breaks and
tabs on their own, with the target checked again before each piece; a
change of the focused window the compositor reports while a piece is
typed cuts it, so does a sheet, a choice or a dialog of the shell that
opens meanwhile (its buttons never get the rest of the piece), and a run
counts as recent input for its whole length. Control characters in the
text (escape, backspace, delete) are refused: keys go through
`input_key`. While a panel, popover or menu of the shell holds the
keyboard (the launcher, the command bar, quick settings, the
notification center, the panel or the dock in keyboard mode, the
screenshot tool), input is refused: the compositor still reports the
app window as focused then, so the shell UI tells the daemon
(`ui.state`, `surface`).
Input waits 2 s after Settings opens, after a dialog of the shell
opens and after a window of the shell, a terminal or a system tool
maps, so keys meant for an app never drive what just took the
keyboard. The first key of a new session waits, up to 1.5 s, for the
sheet that granted it to close. The keys the compositor binds to the person's own tools (the
microphone, the command bar, the dictation, the power menu, the lock
screen, the screenshot tool) are refused as input, and the shell UI's
own actions are refused for 1.5 s after agent input
(docs/selinux.md, "Keys an agent's input may not press"). The sheet says the agent acts as the person and shows its
reason quoted, apart from the shell's text; a
confirmation that arrives less than 1.5 s after synthetic input is
refused, and the sheet's buttons take no input for 0.7 s after a request
appears, so an agent cannot click or type its own "Confirm". Every
capture and input step (with the text typed) goes to the activity log.

## Proposals and confirmation

A proposal is a list of action calls, planned against the current state:
every call is validated (unknown actions or parameters, values out of
range and unknown windows are refused), summarized, and theme changes are
computed into a token diff. Then it waits for the person:

- from an agent (MCP or IPC): a confirmation sheet over the desktop shows
  who asks, each step and the diff, with Decline and Confirm;
- from the command bar: the proposal appears in the bar with Apply and
  Ignore.

Proposals expire after 5 minutes. A theme proposal computed against
settings that have changed since is refused as stale instead of applying
something other than what the person saw. Applied, declined, expired,
refused and failed requests are all written to the audit log.

The MCP write tool blocks until the decision (default 180 s) and tells
the model plainly what happened ("declined: nothing changed, do not
retry without asking").

### With the approval gate (Basalt OS)

On Basalt OS the approval gate (basalt-gate, the basalt-os repository's
`docs/gate.md`) is the one place where a request becomes a decision. When
it is installed, the daemon asks the gate which approval paths it decides
(its `hello` answer, checked again every few seconds):

- where the gate decides (`shell` for desktop and person actions), a new proposal becomes a gate request. The daemon
  (`basalt_shell_t`, one of the gate's trusted relays) asks on behalf of
  the person (the command bar, push to talk) or of an agent (MCP and IPC
  clients, named after the client), with the shell's own plan as the
  preview (summary, steps, exact previews of acting steps, the token
  diff). A rule may allow or refuse it at once; otherwise the sheet, the
  command bar or the voice card shows it as before, and the person's
  decision goes from the shell UI (`basalt_shell_ui_t`, the gate's
  desktop decider) straight to the gate, never through the daemon, which
  refuses to decide such a proposal itself. The daemon waits for the
  gate's decision, claims it with exactly the calls and preview it is
  about to run (the gate compares them with what was approved), runs it
  and reports the result. A confirmation within 1.5 s of synthetic input
  is not trusted: the request is asked again. When the gate offers it,
  the sheet has "Approve and remember". The activity log names who
  decided: `gate:person:shell`, `gate:rule:<id>@<hash>`. Editing an
  e-mail draft makes the edited draft the request before the approval.
  Person-only actions stay person-only: the gate's registry refuses them
  from anyone but the person, before any rule.
- where it does not (shadow mode), the shell decides exactly as before
  and tells the gate what was decided (`observe`), so the gate's dry runs
  have real data before the switch.
- skill grants (`skills`): the grant request is `grant.folder`,
  `grant.mailbox` or `grant.site` at the gate (each names its folder,
  mailbox or host, so a person's rule can pre-approve exactly that). The
  person's approval is kept by the gate as a rule that ends with the
  grant: asking again for the same scope before then is allowed without a
  new question. Revoking the grant (End, or "stop reading") removes the
  rule at once.
- model downloads (`models`): the card's Download asks the gate with the
  card's consent (what, size, from where) as the preview, and the shell UI
  approves it there; the daemon claims it and starts the download as
  before (basalt-models-request still applies the administrator's
  `models.conf` and polkit).
- knowledge packs and remote content (`consent`): the typed actions
  `knowledge.fetch` and `remote.consent` carry the consent text as their
  step; the assistant loop (ADR 0018, 0019) proposes them on behalf of
  the assistant (tainted: it reads the web) or the person's words do;
  never an agent connection.
- agent control sessions and screenshots stay with the shell in this
  version (observed only).
- without a gate, nothing changes.

## Plans

Several typed actions an agent asks for at once, confirmed once
(`plan`, the MCP tool `desktop_plan`): opening a browser and placing it
on the window grid, or nine terminals arranged on the second display,
is one request and one decision instead of one per step.

What a plan may hold:

- only actions an agent could propose one by one: windows (`window.*`,
  `windows.arrange`), workspaces, `app.launch`, `notification.show`,
  `settings.open`. Never input, a screenshot, a control session, a theme
  change (those keep their own sheet and token diff), a shell surface
  (the command bar, the launcher) or anything planned only from the
  person's words;
- `window.focus` only as the last step, and only for a window the plan
  itself launched (the sheet says "Focus the new X window of step N");
- no step that changes nothing (a window floated that already floats, a
  workspace shown that is already shown): it is refused when the plan is
  made;
- no terminal or system tool as `app.launch` (the apps an agent's input is
  refused into): a plan would put one under the person's keyboard;
- at most 20 steps (they fit a 1080-line screen without scrolling); a
  confirmed plan runs for at most 90 seconds, and its launches wait for
  their windows 30 seconds in all;
- no critical notification; an agent's texts (a notification's summary
  and body, window and workspace references) are refused when they hold
  control characters, line breaks, invisible or blank characters (every
  default-ignorable code point, fillers such as U+3164 or U+2800, spaces
  other than the ordinary and the no-break one), a variation selector or
  a zero-width joiner out of place (they stay between letters and inside
  emoji), or more than two combining marks on one letter; a quoted text
  may not start like a step number in any script ("7.", "７.", "⑦."). A
  single request's pasted carriage returns and tabs become line breaks
  and spaces.

What the sheet shows is what runs:

- each step is planned against the desktop as the earlier steps leave
  it (a launch adds its window, a switch moves the focus, a window sent
  to another workspace is there), and every value that would otherwise be
  read when it runs is written into the step: the window's id (from a
  title, an app id, a desktop id or "focused"), the workspace by its
  stable id (a number or name the agent gives is the workspace it saw when
  it asked; the words show its number at that point of the plan, as niri
  numbers workspaces again when one empties; one that is gone by then is
  refused), an arrangement or a launch without a workspace: the focused one
  at that point of the plan, the windows an arrangement places (named on
  the sheet by app, three and "and N more"), the app's exact desktop
  entry (a name that matches several apps is refused), the size of a
  move, the notification's urgency, the page. A later step names the
  window an earlier launch opened as `$N` (N counts the steps from 1):
  `[{"action":"app.launch","args":{"app":"org.gnome.TextEditor"}},
  {"action":"window.set_state","args":{"window":"$1","state":"grid",
  "cells":"0,0"}}]`; the sheet says "the new Text Editor window of step
  1" and where on the grid it goes;
- when it runs, each step is planned again from exactly those values:
  windows by id only (a window that is gone fails the step, nothing else
  is picked), the launch's desktop entry and program unchanged, and the
  words must be the ones approved (windows keep the labels the sheet
  showed), else the step fails. `$N` is the window of the launched
  process (the systemd unit the launch runs in, from the process id the
  compositor reports); only when none appears in 3 seconds is a single
  window of the same app that did not exist before the launch taken (an
  app that hands a launch to its running instance), the step's result
  says so (`by_app`), and a plan does not close such a window (it may be
  one the person opened meanwhile); several are refused. A launch whose
  window never appears fails the plan. A launched window that takes the
  keyboard when it maps (sway and niri focus a new window on the focused
  workspace, and neither lets a program started outside their own exec
  map without it) gives it back to the window that had it, unless the
  plan's last step focuses it;
- a launch's words name the exact desktop id first, then the entry's name
  (cleaned and cut), and say "from your home folder" for an entry there
  (any program of the person's can write one);
- the steps are shown one per line, numbered, with the shell's words; an
  agent's text is shown apart, quoted, on a line of its own, a
  notification's body cut with a count of what is not shown; a step that
  closes a window is marked. Window titles and app names are cleaned of
  such characters and cut;
- when the steps do not all fit, the list has a scroll bar, scrolls with
  the keyboard (Up, Down, Page Up, Page Down, Home, End) and says how
  many steps are below (counted from where the rows are), and Confirm
  takes no input until the list has been shown to its end. That is
  decided for each request anew, only once its own list was laid out
  (the rows are built again for every request) and from the scroll
  position then; `shell/tests/qml` checks it under Quickshell, offscreen
  (`make test-qml`);
- the approval is bound to the plan's hash, which covers every pinned
  value, every word shown (steps, quoted texts) and each launch's
  program: `decide` carries the hash of the plan the sheet showed and the
  daemon compares it with the one it stored. Where the approval gate
  decides, the hash is a line of the request's preview, which the claim
  must match; a plan is approved only by the person ("Approve and
  remember" is not offered, and a remembered rule that would allow one
  makes the daemon refuse it).

While it runs:

- a banner on every screen says which agent's plan runs and at which
  step, with a Stop button; Super+Shift+Escape (`control.stop`) stops it
  too;
- it stops when the screen locks (no step ever runs while it is locked;
  it does not resume afterwards) and when the agent's connection ends (a
  plan still waiting is withdrawn then);
- each step counts as agent input: the shell UI's own actions (the
  command bar, a launch, the dock, push to talk) are refused for 1.5 s
  after it, as after an agent's keys;
- the steps run in order and stop at the first failure; the agent gets a
  result per step (done, failed with the reason, skipped). The activity
  log records the plan with its steps and hash, each step's result and a
  stop (kind `plan.step`).

The rules of every proposal apply as well: no confirmation within 1.5 s
of synthetic input, expiry after 5 minutes.

## Audit log

`$XDG_STATE_HOME/basalt-shell/audit.jsonl`: one JSON record per line with
sequence, time, type (`request`, `confirm`, `apply`, `decline`, `expire`,
`refuse`, `fail`, `ask`, `start`), actor (`ui`, `commandbar`,
`agent:mcp`, `agent:ctl`, `assistant`), kind (what the record is about:
`proposal`, `network.wifi.join`, `voice`; absent in records of older
versions), text, data, the previous record's hash and its own SHA-256.
`basalt-shell audit verify` checks the chain. The activity feed in the
shell is this log.

Agents read a view of it, decided per kind in `internal/shell/activity.go`:
in full the records that name the reading agent (its requests, refusals
and what became of its proposals), every other record in a coarse, name
free form (a fixed text, data without names), never the hashes. The
person's networks, files, words, displays and devices stay in the
person's view. A unit test fails for a record written without a kind that
has such a rule. Details: [selinux.md](selinux.md), "Who reads the
activity log".

## Command bar

Free text goes to the daemon (`ask`):

1. Fixed phrases (deterministic rules, English and Portuguese) first:
   darker or lighter, light or dark mode, rounder or sharper corners,
   bigger or smaller text, spacing, accent color, a theme by name, panel
   position, shadows, blur, motion, open an app, close, focus, move to a
   workspace, arrange windows, open settings. Clauses compose: "make it
   darker with rounder corners" is one theme proposal with both changes.
   When they understand the whole request they are used: exact and
   instant.
2. Anything else goes to the local language model when one is configured
   (the system assistant's `[translator]` section in
   `/etc/basalt/assistant.conf`, the same basalt-llm service as `basalt
   ask`). Its output is constrained to a closed set of desktop intents,
   checked against the words of the request and turned into the same
   typed actions. Details and measurements: [command-bar.md](command-bar.md).
3. System questions ("why nginx", "disk", "snapshots", "selinux denials",
   "status", "pending", "show p-1a2b3c") go to the system assistant; with
   the model, its own translator (`basalt ask`) picks the command.

The result is a proposal shown with its diff; nothing runs until Apply.

## System assistant bridge

The `basalt` assistant (basalt-os repository) keeps its state root-only.
A pending proposal the assistant has not seen again for three days may
no longer apply (the person fixed it by hand): the Activity list shows
its age and "it may no longer apply", and the panel does not count it
as waiting. The assistant itself closes the proposals it can check
again (a unit running again, a disk with room again, a transaction that
finished).
The shell reads it through `/usr/libexec/basalt-shell/assistant-read`, run
with pkexec: it accepts only read commands (status, why UNIT, fix
selinux, disk, snapshots, pending, show ID, audit N). A polkit rule lets
local administrators (wheel, active local session) run it without a
password. When an answer contains a proposal, the shell shows the
assistant's own report with the exact commands and the confirmation code;
Apply starts the assistant's unit `basalt-apply@ID_CODE.service`
(`systemctl start`), so the person authenticates (an administrator's
password, in the shell's own polkit dialog) and the assistant's executor
runs `basalt apply ID --yes --confirm CODE`: it re-checks that the code
matches the commands, takes snapshots, runs, verifies and audits. The
shell never applies system changes itself and never runs dnf, rpm or
basalt apply in its own domains.

Where the approval gate decides the system assistant's proposals
(`apply`), Apply first queues the proposal in the gate (`assistant-read
submit ID`, which runs `basalt submit ID --json` as root: queueing changes
nothing), then the shell UI approves it at the gate (an administrator's
password through polkit, in the shell's own dialog), the gate starts the
assistant's executor (`basalt-gate-exec@REQUEST.service`, which applies
it with its snapshots, checks and audit record), and the shell follows
the request to its result. No pkexec of `basalt apply` then.

### Additional drivers

Settings, Additional drivers (pt-BR "Drivers adicionais") installs the
NVIDIA driver of Basalt OS's basalt-nonfree repositories for Turing and
newer GPUs without a terminal, and drives the same flow as `basalt
drivers` on the command line (basalt-os docs/nvidia.md). It decides
nothing: everything comes from `basalt drivers --json --cached`, the
report the assistant's root unit basalt-drivers-refresh.service writes
when the page opens (the shell never runs rpm or dnf, and
internal/assistant/policy_test.go refuses them in the read helper). Its
`page` block gives one state and the facts to word it; the page words it
in the person's language (shell/drivers.js maps it, shell/tests/drivers.test.js
covers every state):

| State | What the page shows |
|---|---|
| `none`, `unsupported` | no NVIDIA GPU, or one this driver does not cover (580 legacy, older, unknown): a sentence, no button |
| `unavailable` | why an install cannot work now (the reason of the assistant's read only check: the repository is not published or does not answer, packages are missing, no module for the running kernel, a newer kernel installed), what the person can do (wait for the module, check the network, the advanced kernel steps), "Check again"; never an Install button |
| `unavailable`, `testing_offer` | the stable channel is not published and basalt-nonfree-testing has the driver: the consent to preview builds and "Turn on preview builds of the drivers" (`channels.propose`, repo.enable with consent preview-builds-1), after which the page checks again |
| `ready` | the steps: 1 Secure Boot (only when the Basalt module CA is not enrolled), 2 the NVIDIA Driver License Agreement in full with an explicit accept, 3 what changes and Install |
| a change running | its real steps from `drivers.progress` (the snapshot, the channel check, the channel, the packages, the trial, the checks) |
| `restart` | installed, the next start is the trial: the snapshot taken, "Restart to finish", rollback |
| `trial` | this start is the trial; the page reads the report again until the check after the login screen is done |
| `active` | in use: Remove the driver, Roll back to the snapshot |
| `fallback` | why the trial failed (no GPU answered, the signature refused, no module, a hang, the check failed) with basalt-nvidia's own reason, Roll back to the snapshot, Remove the driver |

The license: Install sends the SHA-256 of the text the page showed
(`drivers.propose` with `license`, always: the read helper has no install
form without it); the assistant refuses any other text. The hash is public,
so the assistant records who sent it (the account, through pkexec) and the
person accepts the Agreement by approving the install: the page's sheet
and the shell's sheet both say that approving accepts the Agreement shown
in full on the page.

Preview builds: when the report's page block has `install_consent` (the
driver would come from basalt-nonfree-testing), the page asks the person,
every time and for this install only, to agree to a preview build of the
driver, and only then sends the token with the install (`drivers.propose`
with `consent`, `--consent preview-builds-1` to the assistant). The consent
is never kept between installs. A system without that field never asks.

Secure Boot: when it is on and the Basalt module CA is not enrolled, step
1 explains why the computer must learn Basalt's key once. "Get the
number" stores the assistant's mok.enroll proposal: the assistant makes an
8 digit one-time password (digits, because MokManager reads the keyboard
with the US layout, and a password nobody chose is not someone's real
password) and keeps only its SHA-512 crypt hash, which
`basalt-secureboot enroll-mok --password-hash` hands to mokutil. The page
shows the number once, in memory only, asks the person to write it down,
then applies the proposal like any other (the approval gate always asks
for mok.enroll). With an assistant that gives one, the page shows the
enrollment's check code next to the number; the daemon keeps it with the
proposal id (never the number) and, before the shell applies or queues the
proposal, reads the stored proposal (`basalt show ID --json`) and refuses
it when its mok.enroll action carries another code. The shell's sheet
shows the stored code too. It then rehearses the blue MokManager screen of the next
start step by step (press a key within 10 seconds, Enroll MOK, Continue,
Yes, the number, Reboot) with Restart now and Get a new number (which
replaces the waiting request). The daemon keeps which proposal was asked
for at which start (never the number); after the restart the page says
whether it worked: enrolled, still waiting, or not confirmed (try again).
The install may go ahead while the key waits: one restart does both.

Every change (the channel, the key, the install, remove, rollback) is the
assistant's proposal, stored through the read helper and applied with
assistant.apply: the assistant's unit `basalt-apply@ID_CODE.service` and an
administrator's password in the shell's polkit dialog, or the approval
gate where it decides. Agents may read `drivers.state` and
`drivers.progress` (like the other reports) but the daemon takes
`drivers.propose`, `drivers.mok`, `drivers.remove` and `drivers.rollback`
from the shell UI only, and records refusals; the assistant's MCP server
stores no driver change either (basalt-os).

Notifications (the daemon reads basalt-nvidia's state at the start of a
session, a few minutes later, then every 15 minutes): the driver fell
back (critical, opens the page), this start used nouveau, a kernel update
waits for its module, and the module arrived (restart to use the new
kernel). Every request is in the activity log.

### Updates and channels

Settings, Updates and channels (pt-BR "Atualizações e canais") shows
what the system assistant reports (`basalt updates`, `basalt channels`;
the basalt-os repository's `docs/updates.md`) and changes nothing by
itself: every button stores one of the assistant's proposals through the
read helper and shows it on a sheet, in plain words, with the exact
commands under Details; the person confirms it, and it is applied like
any other proposal: where the approval gate decides the assistant's
proposals, through the gate and its executor (basalt-gate-exec@.service);
otherwise the shell starts the assistant's unit
`basalt-apply@ID_CODE.service` and polkit asks for an administrator's
password in the shell's own dialog. The unit runs `basalt apply ID --yes
--confirm CODE` in the assistant's executor (basalt_apply_t). The shell's
domains never run dnf, rpm or basalt apply and never write a repository
file; a test (internal/assistant/policy_test.go) fails if the shell's
policy gains an rpm transition. Checking for updates starts
`basalt-updates-check.service` (no password for an administrator at the
computer); the page reads the report the assistant keeps.

An update set that replaces core packages (the kernel, systemd, dbus,
glibc, the package manager, the SELinux policy, Basalt's shell, login
screen and gate, Mesa, the compositor) installs offline: the page says
so in one sentence and its button is "Restart and update"; the packages
are downloaded and prepared, the computer restarts, dnf installs them
before the session starts, and the assistant records the result with the
snapshot after it (basalt-offline-finish.service). The restart never comes
without warning: once the update is staged, the power menu opens on its 60
second countdown ("Restarting to install updates", focused on Cancel);
when it ends, or with Restart now, the daemon starts
basalt-offline-reboot.service (`updates.restart`). Cancel keeps the update
staged and the page offers "Restart and update" again. Smaller sets without
core packages install live. Both take a snapshot before and after and can
be undone.

When the check could not check a repository. The assistant checks each
enabled repository on its own and records why one could not be checked
(field `check` of `basalt updates --json`; the basalt-os repository's
`docs/updates.md` has the causes and when each is said). The page says
"Basalt OS is up to date" only when every repository was checked by a
check younger than 48 hours (updates.js `checkView`: the daily check plus
one missed day); otherwise it says how old the last check is, that a check
is running, or that the last one did not finish. A repository that could
not be checked for a lasting reason gets a card: the repository (a source
the person added is labelled so), the cause in plain words, its last
successful check and what to do: "Open Date and time" when the clock looks
wrong, "Try again", and where to look for news. A passing reason (no
connection, a server error, a network sign-in page) is one quiet line
until it lasts; the outage counts from the first failed check. The
assistant files one report about a lasting problem of Basalt's or
Fedora's repositories; the daemon shows it once as a notification that
opens this page (tagged `update-check`, remembered across restarts in the
state directory) and withdraws it (`notify-clear`) when the assistant
closes the report. The package installs
`/usr/share/basalt-shell/features/update-check` so that the assistant
leaves the notification to the shell (and has basalt-notify show it
otherwise). The command bar answers "is the system up to date" and "why
are updates not arriving" from the same report, in the desktop's language,
naming sources the person added only as counted. `basalt-shell updates`
prints the state for support (`--json` as JSON): the outcome, the last good
check, whether NTP keeps the clock, and each repository that could not be
checked with its cause and dates; agents see the same without the names of
sources the person added.

- Updates: Check for updates (update.check, the last check's time), the
  updates grouped and explained (security updates highlighted, Basalt OS
  components, apps, system), with sizes and advisories behind "Show the
  list"; Install updates or Security updates only (update.install: a
  snapshot first; while it runs the page follows its steps); "Restart to
  finish" with a Restart now button when an update needs it; the history,
  with "Undo the last update" (update.rollback, back to the snapshot taken
  before it, at the next start). Automatic security updates are shown off:
  they become a rule of the approval gate once it runs scheduled jobs.
- Channels: a card per Basalt channel (what it is, who it is for, the
  risk, how it is signed: the OpenBasalt release key in short form) with a
  toggle where the person may change it. basalt is always on; basalt-nonfree
  is turned on by Additional drivers; basalt-nonfree-testing shows on
  hardware the NVIDIA driver supports, or after "Show all channels".
  Turning on a testing channel shows the consent sheet: "Preview builds can
  break things. A snapshot is taken before each update so you can go back."
  A driver channel can be turned on only once its own repository is
  published: basalt-nonfree-release can be installed long before a driver
  build is, and a channel turned on before that leaves dnf failing on a
  404. The daemon fetches the channel's `repodata/repomd.xml` (its baseurl
  with `$releasever`, `$basearch` and `/etc/dnf/vars` expanded, or the
  defaults basalt-nonfree-release ships; cached 30 minutes when found, 2
  when not) and adds `published` to the channel in `channels.state`. A
  channel that is not defined here yet also needs basalt-nonfree-release:
  until the drivers report says it is installed or offered by the enabled
  repositories (`state.release_package`, `state.nonfree_available`, from
  dnf's cached metadata), its toggle is disabled. Either way the card says
  "Not available yet: its packages are not published." A channel that is
  on can always be turned off.
- A change that did not work ends with one line in plain words (not
  published yet, the sources could not be reached, a failed signature
  check, a full disk, the approval not given, else "Nothing was changed, or
  not everything worked"); the assistant's report, with the raw dnf
  output, stays behind "Show the assistant's report" (`shell/updates.js`,
  with its tests). The assistant stops at the first failed command.
- Other software sources: the catalog of well-known sources (Flathub, RPM
  Fusion, Google Chrome, Visual Studio Code, Docker CE) with the address
  and key Basalt OS pins, a COPR project by name, or a custom source by the
  address of its `.repo` file or its address and key address (https only;
  the page refuses plain http before asking). The sheet says that software
  from a source can change the whole system, shows the key's fingerprint
  and owner, and says whether Basalt OS knows the source. Added sources
  have their own cards (on and off, Remove, when they were added and who
  decided); repositories added another way are listed, not changed.
- A link to "How updates are verified" (the basalt-os repository's
  `docs/security/updates.md`).

Requests that store proposals are refused right after agent input, like
every other confirmation, and each is in the activity log. A request in
natural language reaches only the reports (`basalt updates`, `basalt
channels`); checking and proposing start from the page.

### Snapshots

Settings, Snapshots (pt-BR "Snapshots") shows the system's snapshots and
lets the person go back to one, delete old ones and take one by hand. It
decides nothing: the system assistant's page report (`basalt snapshots
page --json --cached`, the basalt-os repository's `docs/snapshots.md`)
gives the entries, the keep rules and the cleanup list, and every change
is the assistant's proposal, applied like the drivers and updates ones:
stored through the read helper, confirmed on the shell's sheet (Settings
never confirms), applied by `basalt-apply@ID_CODE.service` with an
administrator's password or by the approval gate where it decides.

- The list: one entry per change. A package transaction's before and
  after snapshots are one entry; an entry says what made it (a software
  change with a count such as "14 installed" and the first package
  names, a change the assistant applied, a snapshot taken by hand with
  its description, a scheduled one, the one kept by a rollback, the first
  snapshot), when, the snapshot the system runs from and the one the next
  start uses, and the space it alone holds.
- Sizes come from btrfs quota groups and are measured by the assistant's
  unit `basalt-snapshots-report@list.service` (idle I/O priority; with
  the package summaries of new transactions) when the page opens and
  after each change. The list shows at once from the last report; the
  sizes and summaries follow (event `snapshots`). With quotas off the
  page says sizes are not measured on this system, shows the root file
  system's free space and size, and offers "Measure space" (`snapshots.state`
  with `measure`, the person only): one run of the assistant's
  `basalt-snapshots-report@space.service`, which measures what the kept
  snapshots hold with btrfs filesystem du, bounded, without turning quotas
  on. An entry that holds a whole older release (kept after a release
  upgrade) says so.
- Details: the packages that differ between an entry and the system now;
  the changed files only when asked, the first 500.
- Roll back: a card says in plain words what happens (the computer
  restarts into that state at the next start, /home and the other data
  volumes are not touched, /etc goes back with passwords, users, Wi-Fi and
  VPN connections, fstab, crypttab and the kernel command line, data written
  by newer software may not suit the older one, the current state is kept as
  a snapshot so it can be undone, software installed since is gone after the
  restart) and how to start a snapshot from the boot menu if the computer
  does not start. A pair rolls back to its before snapshot. The assistant
  refuses a snapshot none of whose kernels is still on /boot (it would start
  in emergency mode) and names the kernel it starts with; the shell's sheet
  shows that kernel, a missing NVIDIA module, the relabel a different
  SELinux policy needs (only the data volumes whose file contexts differ), and
  the package difference measured just before. After the apply a
  banner says a rollback waits for the restart and not to install updates
  before restarting (the assistant and dnf refuse package changes until then,
  and Settings, Updates offers none), with Restart now, which
  opens the power menu's restart confirmation (`settings.relay`
  `power-restart`). Started read only from the boot menu
  (`basalt.snapshot=N`), the page says so, offers nothing but "Keep this
  state" and gives the terminal command (`sudo basalt-rollback`, then
  restart). Keeping is not a proposal (the store is in the read-only root):
  Settings asks the shell (`settings.confirm` kind `snapshot-keep`, texts
  from the daemon, which checks the number against the kernel command
  line), the person confirms on the shell's sheet, the shell UI runs
  `snapshots.keep`, and polkit asks for an administrator's password for
  basalt-snapshot-keep.service. Restarting without keeping returns to the
  system as it was.
- Delete: the entries the person selects (both snapshots of a pair),
  never the snapshot the system runs from, the one the next start uses,
  the one started from the boot menu, or a transaction still running. The
  snapshot "Undo the last update" or the NVIDIA driver's rollback needs,
  and an unfinished change, are selected only on their own; the sheet says
  each snapshot's role in words and its local time.
- Clean up: the assistant's plan, shown before anything happens, with
  what it frees at least. Kept: the running and default snapshots, the
  newest 5 changes, the first snapshot, snapshots marked important, the
  ones taken by hand, the one "Undo the last update" returns to and the
  one the NVIDIA driver's rollback returns to. The proposal carries the
  list the preview showed; the assistant refuses it if the list changed.
- Take a snapshot now: a description (letters, digits, spaces and common
  punctuation, 80 characters at most), sent to the assistant as
  hexadecimal text; the assistant checks it again and passes it to
  snapper as one argument (snapshot.create).
- While a package change runs (the rpm lock, dnf, dracut, akmods,
  kernel-install), changes wait, and the assistant checks again when it
  applies. A declined proposal is closed (the read helper's `dismiss`, tried
  again when it fails; one still not closed expires),
  and each stored rollback or delete names its snapshots by number, date
  and subvolume UUID and expires after 30 minutes. With no btrfs, no
  snapper or an assistant older than the page, the page says so and offers
  nothing; on a layout rollbacks cannot work on (the top-level subvolume,
  `rootflags=subvol`, /boot inside the root's btrfs) it lists and deletes
  but offers no rollback.
- Notices: what the system did on its own (basalt-rollback's warnings, a
  default boot entry changed at shutdown, a relabel that gave up) are
  listed from the page report.
- Keep labels are the page's cleanup rules; entries snapper's own number
  cleanup can still remove say so. The undo's and the driver's snapshots,
  the first one and those taken by hand are out of that cleanup (basalt-os
  `docs/snapshots.md`).

Agents connected to the shell read the coarse summary only
(`snapshots.state`); the list, the details, keeping and every proposal are
the person's, and refusals are written to the activity log. The shell adds
no MCP tool for snapshots. This is not the whole picture: the system
assistant's own MCP server (basalt-mcp, which an administrator's MCP client
can start) returns the snapshot list with descriptions and the proposals'
evidence, and any process of an administrator can read the page and
package reports the assistant publishes for administrators. The file
report (paths of changed system files) stays root's and names only paths
under /usr, /etc, /opt and /boot. The page is loaded only while it is
shown.

## Keyboard

Settings, Keyboard (pt-BR "Teclado") is the person's keyboard, kept in
`~/.config/basalt/keyboard.conf` (next to voice-and-assistant.conf, only
the daemon writes it) and applied to the running session at once:

- Layouts: a list, the first is the default. "Add a layout" searches every
  layout and variant of the system's XKB registry by name (translated
  with xkeyboard-config's own catalog, with a few clearer names such as
  "Portuguese (Brazil, ABNT2)" and "English (US, international with dead
  keys)"), its English name or its code; Return takes the first match.
  Each row moves up or down or goes away. While the person has not
  changed them the list shows the system's layouts; "Use the system's
  layouts" goes back to them. At most four (XKB's limit).
- Switch layouts: Super+Shift+Space always (a compositor key binding),
  plus one XKB combination if the person wants it (Alt+Shift, Ctrl+Shift,
  both Alt keys). The panel shows the layout in use ("BR", "US"; a layout
  listed twice gets its position, "US1") when there is more than one; a
  click or Return on it switches to the next.
- Try typing: a field to type in, and which layout is in use.
- Caps Lock (Caps Lock, Ctrl, Escape, swapped with Escape, off), the
  compose key (none, right Alt, Menu, right Ctrl, Caps Lock) and key repeat
  (delay 150 to 1000 ms, 10 to 80 per second), as XKB options and the
  compositor's repeat settings.

Every value is checked against the XKB registry the system ships
(`/usr/share/X11/xkb/rules/evdev.xml` and `evdev.extras.xml`): a layout,
variant or option that is not there is refused before anything reaches
the compositor (internal/keyboard). The system's own XKB options that
these settings do not own (`terminate:ctrl_alt_bksp`) are kept.

How it reaches the session. sway: `input type:keyboard xkb_variant "",
xkb_layout "br,us", xkb_variant ",intl", xkb_options ..., repeat_delay,
repeat_rate` over IPC (the lists quoted: sway splits commands on commas;
the variant is cleared first, so every step compiles), and the same in a
start-up file the shipped config includes before the person's own
additions (`~/.config/basalt-shell/keyboard/sway.conf`), so the next
session types with them from the first key; an input block in
`sway.d/` still wins. niri: the managed include `basalt-keyboard.kdl` next
to the niri config (basalt-session creates it empty), which niri reloads
at once. When the person uses the system's layouts the start-up files do
not name any, so a later change of the system's layouts reaches them.
Virtual keyboards (wtype, an agent's input) keep the keymap their client
gives them, so the indicator reads a real keyboard (sway GET_INPUTS, niri
KeyboardLayouts) and follows input and KeyboardLayout events.

The login screen and new accounts. The system's keyboard is what
systemd-localed keeps (`/etc/X11/xorg.conf.d/00-keyboard.conf` and the
console's `/etc/vconsole.conf`); the login screen and every new session
start from it. "Use my layouts there too" stores the system assistant's
`keyboard.system` proposal (`basalt keyboard set br,us(intl) --options
... --json` through the read helper, which only stores it): the sheet
opens on Not now, says what changes in plain words and shows the exact
commands under Details. The person applies it like any other proposal:
where the approval gate decides the assistant's proposals, through the
gate (class C2, a system change) and its executor; otherwise
basalt-apply@ID_CODE.service and an administrator's password in the
shell's polkit dialog. The executor runs `localectl set-x11-keymap
--no-convert LAYOUTS MODEL VARIANTS OPTIONS` and `localectl set-keymap
--no-convert KEYMAP` (the console keymap localed would pick: kbd's
converted keymap of the first layout, else systemd's kbd-model-map), then
checks localed's files. The shell never runs localectl or talks to
systemd-localed (internal/assistant/policy_test.go refuses it in the
shell's code, session scripts, helper and policy). People who chose their
own layouts keep them.

One source for the layouts shown everywhere. The page, the panel's
indicator and the lock screen's layout chip read the daemon's keyboard
state (`keyboard.indicator`: the person's layouts, or the system's when
they chose none, labelled "BR", "US", "US1" and "US2" for a layout listed
twice, and the active one from a real keyboard) and switch through it;
the lock screen asks the compositor itself only while the daemon does not
answer. The lock screen runs inside the session, so it types with the
person's layouts; its chip switches them. The login screen has no person:
it shows and types with the system's keyboard (localed's file, the
page's "Login screen and new accounts" section), with the same labels.

First start. The installer writes the keymap the person chose: Basalt's
installer the console keymap (`/etc/vconsole.conf`, `KEYMAP=br-abnt2`),
a kickstart's `keyboard` command both localed files. The session and the
login screen use the X11 keymap when there is one, else the layout of the
console keymap (`br-abnt2` and `br` give `br`, `uk` gives `gb`, otherwise
the part before the first hyphen), so the first session already types
with the chosen keyboard and there is nothing to do; the page shows those
layouts as the system's. A keymap whose layout this mapping cannot tell
(a console keymap with a variant, such as `us-acentos`, gives plain `us`),
or a computer installed with US, is fixed from the page: the person's own
layouts at once, and "Use my layouts there too" for the login screen,
which also writes the X11 keymap, so the mapping is no longer needed.

## Displays

Settings, Displays (pt-BR "Telas") is the person's displays, modelled on
GNOME Settings, Displays. For each connected display:

- Scale, the main item: quarter steps from 100% to 300% that leave at
  least 800 by 480 logical pixels (GNOME's limit), plus a scale of the
  person's own from `sway.d` when there is one. The readable default
  (below) is marked "recommended".
- Resolution and refresh rate, from the modes the display reports (the
  largest first, the native one marked; six at first, "More resolutions"
  lists all), and the refresh rates of the chosen resolution.
- Orientation: landscape, portrait turned right (`transform 90`), portrait
  turned left (`transform 270`), landscape upside down (`transform 180`).
- With two displays or more, whether each one is in use (the last one in
  use cannot be turned off) and their arrangement: next to each other
  (left to right, tops aligned) or one above the other (top to bottom,
  centered), in an order the person changes with Move left and Move right
  (or up and down), with a drawing of the result. Positions always follow
  from the arrangement and the sizes the displays have after the change,
  so a new scale or resolution never leaves a gap or an overlap.
  Dragging the displays is not offered. Mirroring is not offered either:
  neither sway nor niri can show one output's picture on another (that
  takes a separate client such as wl-mirror), so displays always join
  into one desktop, and the page says so.

Choices are collected on the page and applied together with Apply
(`displays.apply`, the shell UI only, refused right after agent input).
Anyone may read `displays.state`, but agents get the view the desktop
state's outputs give them: labels, connectors, numbers, modes and the
arrangement, never the monitors' make, model and serial number (a stable
hardware identifier) or the keys built from them.
The daemon checks them against what the displays report (a mode a
display does not offer, a scale outside 0.5 to 4 or not a multiple of
1/120, an orientation it does not know, every display off, an
arrangement that leaves out a display in use: refused, nothing changes),
applies what each display uses, reads back the logical sizes, then
places them. A change that can leave a screen dark or unreadable (a
display turned on or off, a new mode, scale or orientation) then waits
on a sheet, "Keep these display settings?", that opens on Revert and
counts down: Keep changes (`displays.keep`) saves it, Revert or Escape
(`displays.revert`) puts the previous configuration back, and without an
answer the daemon puts it back by itself after 20 seconds, whatever
happens to the page or the screen. A change of arrangement alone is
saved at once. If the compositor refuses a step, what was already
applied is undone. Every step goes to the activity log.

Where it is kept. `~/.config/basalt/displays.json` (next to
keyboard.conf, only the daemon writes it) holds one layout per set of
monitors connected together, the way GNOME keeps monitors.xml: for each
monitor whether it is on, its mode, scale, orientation and position, at
most 32 sets (the oldest forgotten first). A monitor is named by its
identity, "Make Model Serial" as the display reports it (sway's own
name for it in an output block), not by its connector, so a monitor
gets its settings back on any port. Two monitors with the same identity
(same model, no serial), and outputs with no identity at all (virtual and
headless outputs), are named by identity and connector.

When it comes back. When the session starts, and whenever the set of
monitors connected changes (sway's output events; on niri, the
workspaces moving), the daemon applies the layout kept for exactly that
set. A set never seen together gets, for each monitor, its most recent
settings (turned on; the compositor places it), and a change still
waiting to be kept is undone first. If that would leave every display
off, they are all turned on. On sway the daemon also writes a managed
include, `~/.config/basalt-shell/displays/sway.conf`, which the shipped
config includes before the person's own additions in `sway.d/` (whose
output blocks win): each monitor's latest mode, scale and orientation by
identity, so the first frame of a session, and a monitor plugged in
again, already use them. Whether a monitor is on and where it is
depends on the other monitors, so that part is only applied by the
daemon. niri keeps changes made over IPC until its own configuration for
that output changes; the daemon applies the kept layout when the session
starts and when monitors change, and niri's own output blocks stay the
person's.

The readable default scale. A monitor with nothing kept that the
compositor runs at scale 1 gets a default scale, applied but not saved
(the page marks it, and it follows any later change of this rule):

    density = pixels along the diagonal / inches of diagonal
    scale   = density / 135 for a laptop's panel (eDP, LVDS, DSI),
              density / 110 for a monitor (seen from further away),
              rounded to the nearest quarter, between 1 and 3,
              then lowered by quarters while the shorter side would
              have fewer than 720 logical pixels

The physical size comes from the display's EDID
(`/sys/class/drm/card*-CONNECTOR/edid`: the first detailed timing
descriptor in millimeters, else the basic size in centimeters; with two
GPUs, the connected connector of that name); niri reports it itself.
Sizes that are not one give scale 1: none, smaller than 100 by 50 mm,
larger than 3 by 2 m, the aspect-ratio codes some EDIDs put in the size
fields (16 by 9 or 16 by 10 in centimeters or tenths of a millimeter),
or a shape far from the pixels' shape. Examples: a 16-inch 2560x1600
laptop panel (189 ppi) gets 150%, a 14-inch 1920x1080 panel (157 ppi)
125%, a 15.6-inch 1920x1080 panel (142 ppi) 100%, a 13.3-inch 2560x1600
panel (227 ppi) 175%, a 15.6-inch 3840x2160 panel (284 ppi) 200%, a
27-inch 3840x2160 monitor (163 ppi) 150%, a 27-inch 2560x1440 monitor
(109 ppi) 100%, a 24-inch 1920x1080 monitor (92 ppi) 100%. sway's own
rule only doubles a display of 192 ppi or more with at least 1200 rows,
which is why a 16-inch 2560x1600 panel started at scale 1. A display the
compositor already runs at another scale (sway's 2, niri's own
fractional default, an output block in `sway.d/`) is left as it is.

The login screen uses the same rule (greeter/logic.js, `defaultScale`,
with the same test cases) for monitors without a kept layout: when it
starts, the greeter reads the EDIDs and `swaymsg -t get_outputs` and
gives every display that its sway started at scale 1 the default scale.

The login screen's copy. The greeter runs before anyone logs in, as its
own user, and must not read people's home directories (with an encrypted
home it could not), so it cannot see displays.json. As GDM keeps a system
copy of monitors.xml, the shell keeps one for the login screen:
`/var/lib/basalt-greeter/displays.json`, root's, mode 0644. When a layout
is kept (Keep changes, or an arrangement saved), and when a session starts
on monitors whose kept layout the copy lacks, the daemon hands that one
layout to `/usr/libexec/basalt-shell/basalt-greeter-displays` through
pkexec. The helper reads one request on its standard input (at most 16
KiB, unknown fields refused, no arguments): the layout as numbers and
monitor identities, checked as the person's file is and more strictly (1
to 8 displays, identities of printable characters without quotes, at
least one display in use, the login card's display one of them), and
merges it into the copy (one layout per set of monitors, at most 16 sets),
writing a new file in the directory and renaming it over the old one.

Who may write it. The login screen is shared by everyone who uses the
computer, so only administrators may set it: the polkit action
`org.openbasalt.shell.greeter-displays` is allowed without a password to
members of `wheel` in an active local session (rules.d), and to nobody
else (its defaults are `no`); the daemon does not even try for anyone
else. A person who does not administer the computer keeps their layout
for their own sessions, and the login screen keeps the last layout an
administrator kept for that set of monitors, or its default rule. SELinux
gives the helper its own domain, `basalt_greeter_displays_t`, which may
write only `/var/lib/basalt-greeter` (`basalt_greeter_layout_t`); the
greeter (`basalt_greeter_t`) may read it and never write it.

The main display and the numbers. One rule in the daemon
(`internal/display`, ChooseMain) picks the main display, number 1:

1. the person's choice, Settings, Displays, Main display (shown with two
   or more displays; Automatic clears it). It is kept with the layout of
   that set of monitors, by monitor identity, never by number, and only
   counts while that display is in use;
2. else the laptop's built-in panel (connector eDP, LVDS or DSI) when it
   is in use: on a laptop the external monitor is the second display;
3. else the largest display in use (the physical diagonal from the EDID,
   else the logical area; an external monitor before a panel of the same
   size): a desktop, or a laptop whose panel is off with the lid closed.

The other displays follow from left to right, then top to bottom, then
by connector name, and displays not in use come last. The numbers are
the same everywhere a display is numbered or listed: the Displays page
(the drawing, the arrangement rows and each display's card), the desktop
state the other pages read (each output's `number` and `main`), the
Dock page and the panel's choice, where the main display comes first and
is marked as the suggestion for one display (a choice already made stays).
The compositor's own output order (sway lists HDMI-A-1 before eDP-1)
plays no part. Choosing another main display renumbers at once.

The login card's display. The copy names the display the login card
goes to: the main display. The greeter applies the same rule without a
copy, and never puts the card on a built-in panel behind a closed lid
while another display is in use. The card on
every display, as some login screens do, was not chosen: one password
field takes the keyboard, and copies of it on other displays would show
a field that does not get what is typed. The pointer moving onto another
display still takes the card along.

When the greeter starts, and whenever the set of outputs changes, it
reads the copy and `swaymsg -t get_outputs`, names the monitors the way
the shell does (Make Model Serial, with the connector for twins and
monitors without an identity), and when the copy has a layout for exactly
that set, applies it with one sway command (displays turned on and placed
first, then the ones turned off, so the screen never goes dark), moves the
card there and focuses that output (the pointer goes with it). Without a
layout for that set it applies the default rule above
(greeter/logic.js, `layoutPlan`).

## Network

The panel's network item, next to the status icons, shows the link in
use (wired, Wi-Fi with its strength, offline, airplane mode) and, while any
VPN or WireGuard connection is up, a VPN mark (muted and pulsing while one
connects). It opens the network popover, in the spirit of GNOME's quick
settings; quick settings' network tile opens the same view under its
tiles:

- Wired: each Ethernet device, its state (connected and its speed, cable
  unplugged, connecting) and a switch.
- Wi-Fi: on or off, the networks in range (the strongest access point of
  each name, the one in use first), and joining one: a saved network is
  brought up, a new one asks for its password in the popover (WPA2 and
  WPA3 personal; an 802.1X or WEP network points to the network editor).
- VPN: every NetworkManager VPN (OpenVPN, L2TP and the other plugins) and
  WireGuard connection with a switch, what it is doing (connecting,
  connected) and, after a failure, why, in the person's language (the
  server did not answer, the login was refused, no password was given).
- Airplane mode, where the computer has radios: every radio is blocked
  with rfkill (`/dev/rfkill`, which systemd gives to the person of the
  active local session), and unblocked again with Wi-Fi turned back on.

Settings, Network lists every saved connection (wired, Wi-Fi, VPN and
WireGuard, others) with its state and last failure, and offers connect
or disconnect, connect automatically or only when asked, forget (asked
first; a connection shared with the other people of the computer says
so), importing a VPN file (an OpenVPN `.ovpn` or a WireGuard `.conf`,
picked in the desktop's file chooser through the portal and imported by
NetworkManager), and the network editor (nm-connection-editor, on one
connection or all) for everything else. It is not a connection editor.

How. The daemon talks to NetworkManager over D-Bus (internal/dbus, a small
client of its own: the daemon has no third-party modules; internal/netman
for NetworkManager): the state is read at start and again on every signal
NetworkManager sends (debounced), the active connection's and VPN's state
changes give the reason of a failure, and the person's changes are method
calls NetworkManager checks with polkit. On the system bus any local user
may send the daemon a signal, so the client never drops its connection
over one message: a message it does not decode (too large, nested too
deeply, a signature outside the specification) is read whole and
skipped, and only a stream that is no longer D-Bus closes it. On the
session bus the answers the daemon waits for (the file chooser's
Response, the keyring prompt's Completed) are taken only from the
portal's and the Secret Service's own connections, not from another
program of the session sending the same signal. The
"network" event carries the state to the shell UI; nothing in QML runs
nmcli. Importing a file is the one place the daemon runs nmcli
(`nmcli connection import`): the parsers of `.ovpn` files live in the VPN
plugins' libraries, which only libnm clients load. It runs as a transient
service of the person's systemd user manager, like the VPN plugins'
authentication dialogs, so the plugins' C code reading a file from
outside never runs in the daemon's SELinux domain
([selinux.md](selinux.md)). Automatic connection is changed with `Update2` and the
settings NetworkManager gave, without secrets (NetworkManager keeps the
secrets it holds when an update carries none) and without the deprecated
forms of addresses, routes and DNS servers that would hide the current
ones.

The secret agent. NetworkManager asks a registered agent of the person
who activates a connection for the secrets it does not hold itself:
agent-owned ones (kept in the person's keyring; GNOME's choice for VPN
passwords) and those never saved (asked every time, such as a one time
code). The Basalt session had no agent (no GNOME Shell, no nm-applet), so
those VPNs failed at once with "no secrets". The daemon now registers one
on the system bus (`RegisterWithCapabilities`, with VPN hints) and
re-registers when NetworkManager restarts. For a request it:

1. answers only NetworkManager: the system bus lets only root send to the
   SecretAgent interface, and the agent also checks that the sender is the
   current owner of NetworkManager's name;
2. reads the saved values from the login keyring over the Secret Service
   (session bus), with the attributes GNOME's agents use
   (`org.freedesktop.NetworkManager.Connection`, connection-uuid,
   setting-name, setting-key), so a password saved under GNOME is found;
3. for a VPN, runs the plugin's authentication dialog (named in its
   `.name` file) in external UI mode, as GNOME Shell does: the dialog reads
   the connection's data and the known secrets on its standard input and
   prints a description of what to ask (labels, which values are secret,
   which must be asked), and shows nothing itself. The program must be in
   a system directory, owned by root and writable by nobody else; it runs
   with a small environment, as a transient service of the person's user
   manager (outside the daemon's SELinux domain, its standard input and
   output still the daemon's pipes), and its standard error is dropped.
   Without a usable dialog, the secrets the connection's flags name are
   asked;
4. asks the person for what is still missing in the shell's own dialog
   (SecretDialog.qml): a modal surface of the shell UI, with the
   connection's name, the plugin's labels, "Remember the password in my
   keyring" for an agent-owned password (never for a value that is not
   saved, such as a code), Cancel and Connect. A stored password is never
   sent to the UI to prefill a field; a retry after a refused login says
   so. Without a shell UI the agent answers "no secrets", so another agent
   of the person may answer;
5. saves agent-owned secrets NetworkManager sends with SaveSecrets, and
   forgets them with DeleteSecrets (and when the person forgets the
   connection).

Values go from the dialog to the daemon (`network.secrets.answer`, the
shell UI only, refused right after agent input; only the fields asked,
one line each) to NetworkManager, and nowhere else: never logged, never in
the activity log (which records that a request was asked, answered or
cancelled, and the connection's name), never in an event an agent
connection receives, not kept after the answer. While the dialog is up
the shell is modal, so the daemon refuses agent input.

Agents. Reading the network is limited to `network.status` (the MCP tool
`network_status`): online or not, the kind of link, the connectivity
check, whether a VPN is up, whether Wi-Fi is on. Everything else is the
person's: there are no typed actions or MCP tools to connect, disconnect,
join a network, import or forget a connection, read the full state, or
see or answer a secret request, and the daemon refuses those operations
from any connection but the shell UI's (and audits the refusal). The
activity log records the connection names of the person's changes, the
Wi-Fi networks joined and the VPN files imported for the person's view;
agents read those records only in their coarse form ("a Wi-Fi network
joined", whether it worked), with no names and no hashes.

## Mouse and touchpad

Settings, Mouse and touchpad (pt-BR "Mouse e touchpad"), quick settings'
Touchpad tile, the touchpad keys and a shortcut of the person's own:

- Touchpad (shown only where there is one): on or off; off while a mouse
  is connected (libinput's `disabled_on_external_mouse`); tap to click;
  natural scrolling; speed; disable while typing; scrolling with two
  fingers or along the edge; secondary click in the bottom right corner
  or with two fingers.
- Mouse (shown while one is connected): speed, acceleration (adaptive or
  flat), natural scrolling, left handed.
- A control shows only when a device reports the setting: sway's
  `get_inputs` lists, for each device, the libinput settings it has. While
  the person never changed a setting the page shows what the device uses
  and the daemon leaves it alone.
- The tile (Super+S) turns the touchpad on or off; so do the keys
  XF86TouchpadToggle, XF86TouchpadOn and XF86TouchpadOff, bound in the
  shipped configs, and "Turn the touchpad on or off" in Settings, Keyboard,
  Shortcuts (no key by default). Turning it on while a mouse keeps it off
  also ends "off while a mouse is connected".

Where it is kept. `~/.config/basalt/pointer.json`, written only by the
daemon (`internal/pointer`). Nothing goes into the person's sway or niri
config: on sway the daemon sends input commands on the device types
(`input type:touchpad events disabled`, `input type:pointer
accel_profile flat`) over IPC, which sway keeps for the session and
applies to devices plugged in later; on niri it writes the managed include
`basalt-pointer.kdl` next to the theme's, which the shipped config.kdl
includes after its own input section and niri reloads at once. The daemon
applies the settings when it starts and follows sway's input events (a
device plugged in or out). A file that cannot be used is reported on the
page and nothing of it applies, so the touchpad stays on.

The way back. A touchpad turned off while it is the only pointing device
still leaves the keyboard: the tile under Super+S, the touchpad key, the
shortcut. When that happens, and when the last mouse is unplugged while
the touchpad is off, a notification says so and how to turn it back on.
A mouse is a pointing device that is not the touchpad's own (a touchpad's
buttons and trackpoint report the touchpad's vendor and product ids) and
that moves the pointer (sway reports acceleration for it: the keyboard
interface some mice and keyboards add does not count). When a session
starts with the touchpad turned off and no mouse, the touchpad is left on
for that session and a notification says why; the saved choice is not
changed, and the next toggle applies again. The touchpad keys fall back to
sway's own command (`swaymsg input type:touchpad events toggle enabled
disabled`) when the shell UI is not running. If the touchpad still stays
off: from a text console (Ctrl+Alt+F3), delete
`~/.config/basalt/pointer.json` (and, on niri,
`~/.config/niri/basalt-pointer.kdl`) and log in again.

niri. Its IPC lists no input devices and sets no input settings: the
devices come from the kernel's list (`/proc/bus/input/devices`, a
touchpad and a mouse told apart by their event bits) without their
settings or what they support, so the page shows every control and says
that one a device lacks changes nothing; the settings go through the
include. The touchpad keys have no fallback there.

Agents. `pointer.status` (the MCP tool `pointer_status`) says whether
there is a touchpad and whether it is on, nothing else: no device names.
Changing it is the person's alone: there is no typed action or MCP tool
for it, `pointer.set` and `pointer.touchpad` are refused to any
connection but the shell UI's and Settings', and right after agent input
(an agent in a control session could press the touchpad key). Every
change is written to the activity log (kinds `pointer` and
`pointer.touchpad`); agents read those records coarse, with whether the
touchpad ended on and whether it worked.

## Bluetooth

The panel's Bluetooth item shows while Bluetooth is on, in the accent
while a device is connected, and opens the Bluetooth popover: on or off,
the paired devices with what each is doing and its battery, a click to
connect or disconnect, and Settings. Quick settings' Bluetooth tile turns
Bluetooth on or off and shows the connected device; its arrow (or the
Menu key, Shift+F10, a right click) shows the same list under the tiles.
Both lists are built only when shown (`LazyLoader`, a `Loader`): the
always-on shell holds the small `Bt` singleton and the panel item.

Settings, Bluetooth (pt-BR "Bluetooth"): on or off; visible to other
devices for two minutes (only needed when the other device starts the
pairing); My devices with connect or disconnect, battery, the device's
kind, and behind each row's second button, trust ("let it connect
without asking") and forget (asked first); Nearby devices, found by a
scan that runs while the page shows (a minute at a time, restarted while
it stays open, stopped when it goes), each with Pair. Paired at the
person's request, a device is trusted and connected, as GNOME does.
Errors are sentences: pairing refused, pairing cancelled, the device did
not answer (off or out of range), no adapter, blocked by airplane mode
or a switch, the Bluetooth service is not running (with the command an
administrator runs to start it).

How. The daemon talks to BlueZ (bluetoothd) over the system bus with the
shell's own D-Bus client (`internal/dbus`, `internal/bluez`): BlueZ's
object manager (`GetManagedObjects`) at start and after its signals
(InterfacesAdded, InterfacesRemoved, PropertiesChanged, debounced), only
from the current owner of `org.bluez`; bluetoothd starting or stopping
(NameOwnerChanged) is followed too. It never asks the bus to start
bluetoothd: without an owner of `org.bluez` the state says the service is
not running. Names and icons come from radios nearby, so they are
cleaned (printable, no direction overrides, at most 64 characters) and
objects whose paths are not BlueZ's forms are left out. The default
adapter is the first powered one, else the first. The "bluetooth" event
carries the state to the shell UI and Settings.

Airplane mode stays one switch. Airplane mode blocks every radio with
rfkill (the network's code). Turning Bluetooth on while its radio is
blocked in software unblocks only the Bluetooth radio
(`RFKILL_OP_CHANGE_ALL` for `RFKILL_TYPE_BLUETOOTH`), which ends airplane
mode, as on a phone, then powers the adapter; a hardware switch is
reported and not fought. Turning Bluetooth off powers the adapter off and
leaves rfkill alone.

The pairing agent. The daemon registers BlueZ's agent
(`org.bluez.Agent1`, `KeyboardDisplay`, the default agent) and registers
again when bluetoothd restarts. Every question is the person's, on a sheet
of the shell UI (BluetoothPrompt.qml, built only while a question waits):

| BlueZ asks | The sheet |
|---|---|
| `RequestConfirmation` | the six digits both devices show: Pair or Cancel |
| `RequestPasskey`, `RequestPinCode` | a field for the passkey or the PIN the other device shows |
| `DisplayPasskey`, `DisplayPinCode` | the code to type on the other device; it closes when pairing ends (`Cancel`) |
| `RequestAuthorization` | a device asks to pair by itself: Allow or Don't allow |
| `AuthorizeService` | a device that is not trusted asks for a service, named in words (audio, keyboard or mouse input) |

The agent follows the NetworkManager secret agent's hardening: the bus's
policy for BlueZ lets only root send to the agent interface, and the agent
also answers only the current owner of `org.bluez` (everyone else gets
AccessDenied); every call's signature and arguments are checked (device
paths of BlueZ's form, passkeys of six digits at most, PINs of 1 to 16
printable characters, what the person typed included) before anything is
shown; a failed check, a handler error or a panic is a refusal
(`org.bluez.Error.Rejected`). No answer within a minute is a refusal; a
device asking by itself is never accepted without the person, and without
a shell UI connected the answer is no. The sheet opens on its refusing
button (or on the empty code field, where Return does nothing), its
positive button takes no input for 0.7 s, and the shell is modal while it
is up, so the daemon refuses agent input.

Who may do what. The person changes Bluetooth from the shell UI and
Settings (`bluetooth.*`, never right after agent input except a scan),
each change audited with the device's name (kinds `bluetooth.adapter`,
`bluetooth.device`). Only the shell UI sees and answers a question
(`bluetooth-question` events go to its connection only;
`bluetooth.questions`, `bluetooth.answer`); the activity log records that
one was asked and the decision (kind `bluetooth.pairing`), never a code.
Agents read `bluetooth.status` (the MCP tool `bluetooth_status`): whether
there is Bluetooth, on or off, blocked, how many devices are connected by
type (audio, input, phone, other); no device names or addresses, since
they identify the person and the places they go, no pairing, no
connecting. They read the activity records coarse ("a Bluetooth device
paired, connected, disconnected or forgotten", the operation, whether it
worked).

Without bluez (a weak dependency of the package) or without an adapter,
the tile and the panel item stay hidden and the page says why. Tests: a
fake BlueZ (`internal/bluez/fakebluez`) on a private dbus-daemon for the
unit tests (the object tree, signals, every pairing method, an incoming
pairing with no answer, hostile callers and arguments) and for
`lab/bluetooth` in the dev container; in a lab VM, the kernel's virtual
controller drives a real bluetoothd (`lab/bluetooth/vm.sh`).

## Date and time

A click on the panel's clock (or Return on it from the panel's keyboard
mode) opens the calendar under it (CalendarPopover.qml, built only while
open): today's date and the time zone, then a month in the session's
locale, its first day of the week, its day and month names, with today
filled in the accent and the chosen day ringed. The arrows of the header
and Page Up and Page Down (anywhere in the card; with Shift, a year) move
the month; Today comes back. The month is one Tab stop holding the
chosen day: the arrows move a day or a week, Home and End to the week's
ends; screen readers hear the chosen day's full date. Escape or a click
outside closes it, back to the clock when it was opened from the
keyboard. It shows the calendar only: no events, no accounts. Its last
button, Date and time settings, opens Settings on that page. The
notification center keeps its own ways in: the bell and Super+N.

Settings, Date and time (pt-BR "Data e hora"): the time and date now;
automatic time (NTP) on or off, with whether the clock is synchronized;
the time zone, with a search over the system's zones (by city, region or
offset, "UTC-3"), each with its offset now; the date and the time by hand
while automatic time is off (day, month and year in the order of the
locale's short date, the time in 24 hours); and the hardware clock's mode,
local time or UTC, shown and never changed, with the note that local time
is normal on computers that also start Windows. The clock's format (24
hours or AM and PM) follows the session's language and region: the shell
has no separate setting for it.

How. The daemon asks systemd-timedated (`org.freedesktop.timedate1`) over
the system bus with the shell's own D-Bus client (`internal/timedate`):
its properties for the state, `ListTimezones` for the zones (else the tz
database's `tzdata.zi`, as timedated reads it), and `SetNTP`,
`SetTimezone` and `SetTime` for the changes, each with interactive
authorization allowed. timedated checks each change with polkit
(`org.freedesktop.timedate1.set-ntp`, `set-timezone`, `set-time`: an
administrator's password, kept for a few minutes; systemd's policy makes
the time's password also cover the time zone and automatic time), and
polkit asks on the shell UI's own dialog (PolkitDialog.qml), never in
Settings; the dialog names these three changes in the session's language
(polkit words them in the daemon's). A zone must
be one of the system's list; a time is read as the wall clock of the
system's zone, refused when it does not exist there (skipped by a daylight
saving change) or falls outside 2000 to 2199, and refused while automatic
time is on. Nothing runs timedatectl, date or hwclock, and `SetLocalRTC`
is never called.

Who may do what. The person, from the shell UI and Settings
(`datetime.state`, `datetime.zones`, `datetime.ntp`, `datetime.timezone`,
`datetime.time`): each change never right after agent input (an agent in
a control session can click in Settings), audited (kind `datetime`, with
the operation and whether it worked), and still behind polkit's password.
Agents get nothing: no typed action, no MCP tool, and every `datetime.*`
operation refuses their connections; they read the activity record coarse
("the system's date, time or time zone changed"). Without timedated the
page says the service is not available.

## Screen lock

Settings, Screen lock (pt-BR "Bloqueio de tela"): how long the computer
waits, unused, before it locks the screen (1, 2, 3, 5, 10, 15 or 30
minutes, or Never; 15 by default) and before it turns the screens off
(the same times, or Never, the default). Moving the pointer or pressing a
key turns the screens back on. Turning the screens off is experimental
in 0.12.0, and the page says so: a known issue on some laptops with two
graphics cards is under investigation, and Never stays the default. The lock before sleep (and on logind's
lock request, `loginctl lock-session`) is always on: the page shows it as
a line that cannot be changed. Its last section says what the session's
idle process uses right now, read from the running process, not only
what was saved; and whether a computer policy applies.

How. The person's times live in `~/.config/basalt/screen-lock.conf`
(`internal/idlelock`, written only by the daemon). The idle process is
swayidle, run by the user unit `basalt-idle.service`: its script
(`libexec/basalt-idle`) reads the person's file and the computer's
policy, applies the same rules as the daemon (a Go test runs the script
against them), turns the outputs on, and becomes swayidle:

    swayidle -w timeout LOCK*60 basalt-lock
                timeout OFF*60 'basalt-idle screen-off' resume 'basalt-idle screen-on'
                before-sleep basalt-lock after-resume 'basalt-idle screen-on'
                lock basalt-lock

(each timeout only when it is not Never). The outputs go off and on with
`swaymsg "output * power off|on"` (niri: `niri msg action
power-off-monitors`, `power-on-monitors`). systemd restarts the unit when
swayidle dies, and its `ExecStopPost` turns every output on, so the
screens never stay dark when swayidle stops or dies while they are off.
`basalt-session-init` starts the unit in a desktop session only (a nested
or a headless session has no idle lock, as before); without the unit it
runs the same script itself. After a change the daemon saves the file and
restarts the unit by name (`systemctl --user restart`: systemd stops the
unit's own process), then reads the new swayidle's command line back
(`/proc/PID/cmdline` of the unit's main process) and reports those times.
Nothing finds or stops a process by its name.

The daemon also keeps the unit running. systemd gives up on a unit that
failed too often (its start limit), does not restart one its start
condition skipped, nor one stopped by hand; so in a desktop session the
daemon looks at the unit when it starts and every 30 seconds, and when no
swayidle runs in it, clears the failure and starts it again (at most once
every 30 seconds). The outage is audited once when it starts and once
when it ends, and while it lasts the page, `idle.state` and `basalt-shell
idle` say the idle lock is not running. `basalt-session-init` checks that
the unit is active after starting it and runs the script itself when it
is not.

A swayidle of the session that does not run in the unit (one an older
`basalt-session-init` started before an update to this version, or the
start-up script's fallback) is found by the person's processes on the same
display and read, never stopped. Each timeout of every idle process fires
on its own, so what the page and the record show as in effect is all of
them together: the earliest lock and screen-off times, locking before
sleep when any does. A line names the other process and asks the person to
log out and in to end it, and "in effect" is no for the saved times.

After an update installed under a running session, the daemon and the
shell UI that run are the older ones until the shell is restarted (the
update notice) or the person logs out: the idle lock keeps the times the
session started with, Settings' Screen lock page shows only the restart
message, and `basalt-shell idle` says the running shell is older. After a
restart of the shell the new daemon starts the unit with the saved times;
the older swayidle keeps running beside it, shown as above, until the next
login.

The computer's policy. An optional file, `/etc/basalt/screen-lock.conf`,
owned by root, caps the lock time for every person on the computer:

    # The longest lock time allowed, in minutes (1 to 1440). With a
    # maximum, Never is not allowed either.
    max_lock_minutes = 10
    # Whether the lock may be turned off: yes (default) or no.
    allow_never = no

One `key = value` per line, `#` starts a comment; a value that is not
understood is ignored and reported (an `allow_never` that is not yes or
no reads as no; a file that exists but cannot be read is the strictest
policy: 15 minutes at most, no Never). Without the file there is no cap.
With it, Settings shows the longer choices (and Never) as not available,
"limited by this computer's policy", the daemon refuses them, and times
saved before the policy came are brought within it when the daemon reads
them (at its start and on each read of the state): the file is rewritten,
the change audited, and the running swayidle restarted on the new times.
The unit's script applies the policy too, so a session started before the
daemon is up is already within it. The screen-off time is not capped.

The record. `basalt-shell idle` prints the times in effect, as plain
text; `basalt-shell idle --json` as JSON (also `basalt-shell ctl
idle.state`, the daemon's full answer). The command runs confined as the
agents' client, which writes to the terminal or a pipe but not to a file
in the home folder: keep a copy with `basalt-shell idle | tee
screen-lock.txt`.

    Screen lock (host, user basalt, 2026-12-21T10:00:00-03:00)
      Idle process:         running (swayidle, pid 2345)
      Lock after idle:      5 min
      Screen off after:     10 min
      Lock before sleep:    yes
      Lock on request:      yes (loginctl lock-session)
      Saved setting:        lock 5 min, screen off 10 min (in effect: yes)
      Computer policy:      /etc/basalt/screen-lock.conf (maximum lock time 10 min, never allowed: no)

Who may do what. Anyone in the session reads the times (`idle.state`:
agents and `basalt-shell idle` included). Only the person changes them
(`idle.set`, from the shell UI and Settings), never right after agent
input, each change audited (kind `screen-lock`, with the times before and
after); no typed action or MCP tool changes them, so an agent cannot
lengthen or turn off the lock. The policy file is root's.

## Dock

The dock is a strip of application icons, in the spirit of GNOME's Dash
to Dock: the person's pinned applications first, then the running ones
that are not pinned, then a button for every application (the launcher).
It is drawn by the shell UI (`shell/Dock.qml`, one per display) and
owned by the daemon (`internal/dock`, `internal/shell/dock.go`), so its
rules are tested in Go and agents read the same state.

- Placement (Settings, Dock): bottom (the default), left or right; icon
  sizes of 20 to 64 logical pixels, smaller when they do not fit (at 20
  and 24 px a cell, the icon and its padding, is still 28 and 32 px, above
  the 24 px a pointer target needs; the running dots get smaller with
  them); the distance from the screen edge, 0 (flush), 4, 8 (the default,
  the look the dock always had) or 16 px, where flush makes the corners on
  the edge square; every display or one (a display that is not connected
  falls back to the first). It is a layer shell surface on the top layer inside what the
  panel leaves: it never covers the panel, and the compositor hides it
  under a fullscreen window. Sizes are logical pixels, so each display
  draws it at its own scale.
- Visibility: always shown with its space reserved (windows keep clear of
  it, as of the panel), hidden while a window of that display's
  workspace overlaps it (it comes back when the pointer reaches the
  screen edge under it, while its menu is open or it has the keyboard),
  or off. sway sends no event when a floating window is dragged, so
  while the dock hides the UI asks the daemon for the desktop state
  every 800 ms.
- Icons: a dot per window, up to three, on the side of the screen edge;
  the focused application's are longer and in the accent. A click starts
  the application, or focuses its window used last (bringing it back if
  minimized); a click on the focused application goes to its next
  window, or minimizes its only one where the compositor can
  (`dock.Plan`). A middle click opens a new window: the application's own
  `new-window` desktop action when it has one (single instance apps only
  raise their window when started again). The menu (right click, Menu,
  Shift+F10) lists the windows, New window, the entry's other desktop
  actions, Pin or Unpin, moves along the pins and Close. A pinned icon
  dragged along the dock moves it.
- Keyboard: Ctrl+Alt+Tab gives the keyboard to the panel and, pressed
  again, to the dock (as GNOME's goes from the top bar to the dash);
  Left and Right (Up and Down on a side) move, Return or Space press,
  Escape gives the keyboard back. Super+Alt+1 to 9 press the first nine
  icons from anywhere: Super+1 to 5 are the workspaces, and no layout
  switch key of Settings, Keyboard uses Super+Alt.
- Defaults: a web browser, the files, a terminal and Settings, the first
  installed of a list of known ids, else the first application of the
  category. They are resolved each time until the person changes the
  pins, so a browser installed later shows up.

Which application a window belongs to (`dock.Index`), the most certain
first: the desktop id as written, then in any case (Flatpak ids are
desktop ids); the entry's StartupWMClass against the app id, an X11
window's class or its instance; the last part of a reverse-DNS id on
either side; the program the entry runs; its icon name, then its name;
last, the systemd unit of the window's process (`/proc/PID/cgroup`): the
shell starts each application in `app-basalt-<id>-<random>.service`,
Flatpak runs in `app-flatpak-<id>-<n>.scope`, other launchers follow
`app-<launcher>-<id>`. A terminal's unit never claims a window, since
programs started from a terminal run in it. Windows no entry names get
an icon of their own while they run and cannot be pinned.

Everything after the desktop id is a name another program's window may
go by too: every Quickshell program's window is `org.quickshell`, which
Settings' entry gives as its StartupWMClass, so the installer's window
(Quickshell too) showed as Settings. Two rules let the window's process
speak instead (`dock.Index.MatchProc`), never against a desktop id:

- a StartupWMClass several entries give names none of them: the
  window's unit picks the one it names, else the first by name;
- a match by name gives way to the window's unit when the unit belongs
  to another entry and that entry runs the window's own program (the
  file name of `/proc/PID/exe` against the program of the entry's
  Exec): the installer's window runs quickshell, which its entry
  `basalt-installer` (`Exec=quickshell -p /usr/share/basalt-installer/gui`)
  runs and Settings' (`Exec=basalt-settings`) does not. An application
  started by another one runs in that one's unit (an image editor opened
  from the file manager) and is not the program the unit's entry runs,
  so it keeps its own match.

The daemon puts the answer on each window it lists (`app`, the desktop
id): the dock, the panel's window list, the power menu's list of open
apps and agents (`desktop_state`) name a window's application the same
way. Basalt's own programs set an app id equal to their desktop id where
the toolkit lets them: Security and Activity (Qt, `setDesktopFileName`),
and Settings through `QS_APP_ID`, which Quickshell reads from 0.3 on
(0.2.1, the version Fedora ships, ignores it); with that app id the
desktop id tier names them and the rules above are not needed.

Cases that stay wrong: two entries with the same program and no
StartupWMClass or unit to tell them apart (the first by name);
Quickshell programs started without a user manager (no unit: all of
them show as Settings, the entry that claims their class); an X11
application whose class matches nothing and that was started outside
the shell; Chromium and Electron web apps that share the browser's app
id; and games or wrappers whose window belongs to a child process with
another name (Steam games show as their own item).

State: `~/.config/basalt/dock.json` keeps the placement, the pins (null
until the person changes them) and launch counts for the launcher's
"Frequently used". IPC: `dock.state` for anyone (agents read the items,
the pins and the settings, never the launch counts); `dock.set`,
`dock.pin`, `dock.unpin` and `dock.move` only from the shell UI and not
right after agent input; `dock.activate`, `dock.launch` and `dock.close`
only from the shell UI and not right after agent input either (the
compositor's Super+Alt+N bindings reach the daemon through the shell UI,
so an agent in a control session could press them), run as the typed
actions the panel uses and written to the activity log. A refusal right
after agent input is written there too. Changing pins is not an agent action: a
typed action or an MCP tool for it would be a new design (CONTRIBUTING).

## The panel's displays and display names

Settings, Appearance, "Panel shows on" (with two displays or more): every
display (the default) or one. The choice is this computer's, not the
theme's, so the daemon keeps it in `~/.config/basalt/panel.json`: the
connector and the identity of the monitor on it ("Make Model Serial", the
key Settings, Displays uses), so the panel follows the monitor to another
connector. While the chosen monitor is not connected the panel shows on
every display and the page says so; the choice stays and applies again
when the monitor comes back. The UI never leaves the session without a
panel: a choice that matches no connected screen, or a daemon that says
nothing, means every display. IPC: `panel.state` for anyone (`outputs`,
where the panel is now; `choices`, the displays with their names;
`fallback`); `panel.set` only from the shell UI and not right after agent
input.

Where a surface opens: one opened by a pointer click on a panel or the
dock (or by Return while that panel has the keyboard) opens on the
display that was clicked, whichever display holds the focused window.
One opened by a key binding opens on the focused display: quick
settings, the notification center, the power menu, notification popups
and the update notice under its panel, or under the panel of the first
display that has one when it has none; the launcher, the command bar and
the voice cards on the focused display itself, under its panel only when
it has one. The window menu opens at the clicked entry and the dock's
menus at the clicked icon, as before.

Every page names a display the same way, from the daemon
(`display.Labels`, sent as `label` on the desktop state's outputs, on
`displays.state` and on `panel.state`): the model when the monitor
reports one ("LG ULTRAWIDE"), "Built-in display" for a laptop panel
(eDP, LVDS, DSI), the make when the model is only a product number, and
the connector when nothing else is known; two displays that would share a
name carry their connector in brackets. The shell UI does not read
Quickshell's screen model for this: it is the wl_output's, which sway
sends as "Unknown", and the Dock page showed "Unknown (HDMI-A-1)".

The launcher, before anything is typed, lists the six applications used
most (the pins fill the group while there are few launches), then every
application under its first letter.

## Screenshots

Print opens the shell's screenshot tool: the daemon freezes every
display at its native resolution, the shell UI shows the frozen frames
and the drawing tools, the daemon composes, hides, copies and saves. It
is the person's tool only (the shell UI's role; agents keep
`screen_capture`). Details, the comparison with flameshot, satty and
swappy, and the security rules: [screenshots.md](screenshots.md).

## Design tokens

One flat, closed set of tokens (`internal/theme/tokens.go`), each with a
kind, range and group:

| Group | Tokens |
|---|---|
| color (per mode) | bg, surface, surfaceAlt, border, text, textMuted, accent, accentText, success, warning, danger, scrim |
| typography | font.family, font.mono, font.size, font.scale (modular type scale) |
| shape | radius.sm (chips, panel buttons), radius.md (controls, cards), radius.lg (popovers), radius.xl (modal sheets), radius.window |
| spacing | spacing.unit (4 px grid), panel.height, panel.position, panel.opacity, panel.style (attached, floating) |
| elevation | elevation.shadow (strength), elevation.blur (softness) |
| motion | motion.fast, motion.normal, motion.slow (ms), motion.easing |
| windows | window.gaps, window.border, window.shadows, window.blur, window.dimInactive |
| apps | apps.iconTheme, apps.cursorTheme, apps.cursorSize, apps.palette (full, accent, off) |

A theme file (`themes/*.json`) has shared tokens and one color set for
light and one for dark. Tokens added after themes were written
(`radius.xl`, `panel.style`) have a default, so a theme the person saved
earlier still loads.

The panel is attached to the screen edge by default: full width, the
`panel.height` tall (40), no corners, a 1 px `color.border` hairline on
the side facing the windows, and an exclusive zone equal to its height;
`panel.style: floating` keeps the earlier pill (2 units from the edges,
`radius.lg`, a border all round, the zone grows by those 2 units).
Popovers (drawer 400 px, quick settings 400 (360 before 0.10.1), launcher 640 at 12 % of the
height, Ask bar 720 under the panel, power menu 360) sit 8 px from the
panel's edge and the screen edges with `radius.lg` corners, opaque `color.surfaceAlt` with a 1 px
edge and their own shadow (none with reduced motion). The panel is
translucent (`panel.opacity`) only where SwayFX blurs behind it,
otherwise opaque. Panel targets are 32 px; workspace chips are
neutral (the current one a text-colored fill), the focused window's
entry carries a 2 px underline in the accent used as a foreground; the
clock follows the session's locale and opens the calendar (see Date and
time); the notifications are the bell's. The bell carries the one count of
requests waiting for the person's decision (shell and assistant
proposals; a report with nothing to apply is not counted) and, with
something waiting, opens the drawer on Activity, where they are; with
nothing waiting a dot marks unread notifications. The person's settings
(`~/.config/basalt-shell/settings.json`) pick a theme, a mode and a motion
preference, and hold overrides (color overrides per mode). The resolved
set is: theme tokens, then the mode's colors, then overrides, then motion
(durations become 0 when motion is reduced). Unknown keys and values out
of range are rejected everywhere, so a model cannot invent a token.

Three sample themes: Basalt (ink and terra roxa, the brand), Lichen (moss
greens, rounder, calmer motion) and Tide (slate and sea blue, tighter
corners, panel at the bottom). A test checks WCAG contrast (4.5:1 for
text, 3:1 for muted text) for every theme and mode.

End users change tokens from Settings: Appearance (theme cards, light and
dark, accent swatches, corner roundness, text size, spacing, panel) for
everyone, Design tokens (every token, with its range, override marker and
reset) for the curious, and "Save as theme" writes the current look as a
new theme file. Themes are plain JSON and can be shared.

## Motion

Every animation in the QML binds its duration to a motion token. Motion
"auto" turns animations off when the hardware is weak: no GPU render node
(software rendering, as in a VM without 3D), very few CPUs or less than
3 GiB of memory (`internal/hw`); `BASALT_SHELL_WEAK=0|1` overrides it.
Reduced motion also turns off shadows drawn by the shell (expensive with
software rendering), the compositor's animations (niri) and GTK
animations (`enable-animations`).

## Compositor adapters

```go
type Adapter interface {
    Name() string; Version(ctx) string; Caps() Caps
    Windows(ctx) ([]Window, error); Workspaces(ctx) ([]Workspace, error); Outputs(ctx) ([]Output, error)
    Focus(ctx, id) error; Close(ctx, id) error; SetFloating(ctx, id, on) error
    MoveResize(ctx, id, Rect) error; MoveToWorkspace(ctx, id, Workspace) error
    SwitchWorkspace(ctx, Workspace) error; Spawn(ctx, argv) error
    ApplyStyle(ctx, Style) error; Subscribe(ctx) (<-chan Event, error)
}
```

- sway (the default): the i3 binary IPC on `$SWAYSOCK` (GET_TREE,
  GET_WORKSPACES, GET_OUTPUTS, RUN_COMMAND, SUBSCRIBE). Style through
  runtime commands: client colors, borders, gaps (inner from
  `window.gaps`, outer 0; the shipped config adds `smart_gaps` and
  `smart_borders`, so a lone tiled window fills the work area with no
  gap and no frame). sway 1.11 reports each window's foreign-toplevel
  identifier. Pointer fallback through `seat cursor` commands. On SwayFX
  the adapter also sets corners (`smart_corner_radius`: square on a lone
  tiled window), shadows (also on client-decorated windows; a 4 px drop,
  lighter on inactive windows, about half as strong in light mode), no
  separator line under title bars, blur and dimming of inactive windows
  from the tokens, and blur behind the shell's panel (`layer_effects
  "basalt-panel"`, with `blur_ignore_transparent` for the floating
  pill's margins; sent first and never cleared, since scenefx 0.5 crashes
  the compositor when a blurred layer loses it, fixed upstream in scenefx
  5c8fdc20). The popovers stay opaque with their own shadow: their
  layers cover the whole screen, and SwayFX's layer blur also fills a
  card's soft shadow, which then shows as a hard-edged dark block. SwayFX-only commands go
  through the daemon, never the config file, so plain sway starts
  without an error bar. On weak hardware (hw.Probe: software rendering,
  few CPUs, little memory, headless) shadows, blur, layer blur and
  dimming stay off, and the shell draws the panel opaque with its
  hairline (the same geometry with and without a GPU).
- niri: JSON requests on `$NIRI_SOCKET` (Windows, Workspaces, Outputs,
  Action, EventStream). niri has no runtime styling command, so the
  adapter writes `basalt-theme.kdl` next to the niri config (which
  includes it) and niri reloads it live: focus ring, corner radius,
  shadows, gaps, animations on or off, cursor.

`Caps` says what a backend can do so tools can be honest (for example
`config_reload` for niri, `live_corners` only on SwayFX among the sway
family). Applications are launched as transient services of the systemd
user manager (`app-basalt-<id>-<random>.service`, in `app.slice`), not
through the compositor, when a user manager runs. Not a scope: a scope
would run the program as a child of the daemon, in the daemon's SELinux
domain; a service is started by the user manager, in the person's own
domain (docs/selinux.md, "Applications the shell starts").

## Window decorations and window states

Every normal window can be closed with the mouse, and maximized and
minimized where the compositor allows it, on sway (SwayFX) and niri.

Who draws the title bar (package `internal/decor`): the app, whenever it
can draw a proper one with buttons (client-side decorations, CSD), in
the theme's colors:

- GTK 4 / libadwaita, GTK 3 headerbars, Firefox and Chromium ask for it
  themselves.
- Electron is the exception: a window with a frame (the default, as in
  Slack and Element) asks for server-side decorations whenever the
  compositor offers them, so on sway it gets sway's bar, a title and no
  buttons (seen on the first day of daily use, 2026-12, with Slack from
  Flathub, and reproduced in the lab with Element from Flathub on sway
  1.11). Electron decides this once, when the window is created: switched
  to client-side afterwards (sway's `border csd`) it draws no title bar
  at all, tested in the lab, which is worse than sway's bar. sway offers
  server-side decorations to every client or to none, so the shell
  leaves these windows with sway's bar and treats them like X11 windows
  (below). Electron apps without a frame (VS Code with its custom title
  bar, Discord) draw their own bar everywhere.
- GTK 3 windows without a header bar (Mousepad, older apps): the session
  sets `GTK_CSD=1`, so GTK 3 draws its own title bar (adw-gtk3) instead
  of asking for the compositor's.
- foot draws its own bar (`~/.config/foot/basalt-theme.ini`, included
  by a foot.ini the daemon creates only when there is none, says
  `[csd] preferred=client`): 26 px at the default spacing, as tall as
  sway's themed bar, in the theme's colors, with the title and a close
  button. sway's own bars cannot hold buttons, and 0.10.0's switch of
  foot to sway's bar left the terminal without a visible close (fixed in
  0.10.1). niri asks every app to draw its own bar, foot included.
- Qt asks for server-side decorations whenever the compositor offers
  them, so the daemon switches a new Qt window to client-side when the
  Adwaita decoration plugin of its Qt version is installed
  (`qt6-qtwayland-adwaita-decoration`, `qadwaitadecorations-qt5`, both
  required by the desktop edition; found through /proc/PID/maps and the
  plugin directories under /proc/PID/root, so Flatpak runtimes count
  too). The session sets `QT_WAYLAND_DECORATION=adwaita`.

So every app Basalt installs (Files, Text Editor, Firefox) and
every GTK, libadwaita, Qt or Chromium app draws its own title
bar with buttons. Apps show only the buttons that work
(xdg_toplevel wm_capabilities, and GTK's button layout
`org.gnome.desktop.wm.preferences button-layout`, which the daemon sets
to match): minimize, maximize and close with Basalt OS's SwayFX
(`appmenu:minimize,maximize,close`, below); only close with plain sway,
which advertises only fullscreen and ignores the rest (`appmenu:close`);
niri maximizes (to the screen's edges, as a tiled column; the button
again puts the window back where it floated), so maximize and close
(`appmenu:maximize,close`).

The buttons of those title bars, and a double click on them, ask the
compositor (xdg_toplevel set_maximized, set_minimized, show_window_menu;
the X11 equivalents). sway has no such states, the shell does: Basalt
OS's SwayFX (0.6-3 and later) sends the request to the daemon as a window
event over IPC (`client_window_requests`, turned on by the adapter), the
daemon applies it as from its own keys (`internal/shell/winrequest.go`),
and it tells the app when the shell holds its window maximized (the
`maximized` command, through the adapter's `Maximizer`), so the app draws
the right button. An app acts only on its own window and never takes the
keyboard that way; a window menu is accepted only right after a click;
at most ten requests per window in ten seconds go through. Each one is in
the activity log.

- sway draws a title bar for the rest: X11 apps, and tiled windows
  (sway grants client-side decorations only while a window floats, which
  is the default). sway cannot draw buttons on it, so the mouse gets
  there another way: a right click on it opens the window menu of that
  window, a middle click closes it (sway mouse bindings without
  `--whole-window` act only on title bars and frames, so clicks inside
  apps are untouched); a left click still drags. It is themed from the
  tokens: font (`font.family` SemiBold, one point under `font.size`),
  centered title, padding from `spacing.unit`, the focused title on
  `color.surfaceAlt` with `color.text`, inactive ones on
  `color.surface` with `color.textMuted`, 12 x 5 padding, no outline
  around the bar, a frame of `window.border` pixels (1 by default) in
  `color.border`, and on the focused window a strong border color (the
  muted text over the surface, at least 3:1 against the background and
  the surface). Re-applied
  on every theme change, by the person or a model; a window that draws
  its own decorations never gets a `border` command (that would switch
  it back to server-side).
- niri has no title bars: every app is asked for client-side
  decorations (no `prefer-no-csd`) and xwayland-satellite gives X11
  apps a title bar with maximize and close. The focus ring is the
  accent.
- Everywhere, the panel's window list has a close button on the entry
  under the pointer, and its right click opens the window menu, so any
  window, whatever draws its title bar, can be closed, maximized or
  minimized with the mouse.

The decision survives a restart of the shell. The adapter keeps the
windows that draw their own bar in memory, and sway reports a
client-decorated window as `csd` only while it floats; a new daemon
(after a crash, or `basalt-shell-ui restart` to finish an update) used
to give every window it did not know as `csd` a `border normal` with its
first style, and to a maximized one when it was restored, which switched
a tiled Qt window to sway's bar for good (the lab showed the same path
with Element: tile it, restart the shell, float it, and its own small
bar became sway's). Before it sends `border normal` to a window of the
desktop's own protocol, the adapter now asks the same rule (Qt with the
Adwaita plugin) and sends `border csd` to those instead.

Where sway draws the bar (X11 apps, Electron apps with a frame, tiled
windows) it cannot hold buttons. The window menu of such a window (right
click on its title bar, Super+Alt+Space, or the panel entry) says so in
one line: "The desktop draws this window's title bar, and it has no
buttons: right-click the title bar for this menu, middle-click it to
close." Close, maximize and minimize are in that menu, on the panel's
window list and on keys.

Why not draw buttons on sway's own title bars: sway has no buttons and
no way to add them from a config (patching SwayFX is a separate
decision). A layer of the shell drawing buttons over them was weighed
and left out: sway sends no event while a floating window is dragged or
resized, so buttons would trail or float away from their window; a
layer surface does not know the stacking of overlapping floating
windows, so a button would cover the window above; and every click on
it would have to be kept apart from the app below. With client-side
decorations for every toolkit that has them, sway's bar is left to foot,
X11 apps and tiled windows, where the right click menu and middle click
cover the same actions without any of those risks. Looked at again in
2026-12 for X11 and Electron apps: drawing them only for the focused
floating window (which sway raises, so it is on top) removes the
stacking problem, but a drag still sends no event, so the buttons would
lag behind until the next poll of the tree, and a poll fast enough to
hide that costs a full tree read many times a second for as long as such
a window has the focus. That is not robust enough for a release; the window menu's line
above is what those windows get.

Window states (`window.set_state`), the same everywhere: maximize and
snap to a half are floating placements on the usable area, the output
minus the panel's exclusive zone and an always shown dock's (sway's
workspace area; where the compositor reports none, as niri, the daemon
subtracts both): a maximized window
reaches the screen edges and the panel's hairline, and two halves keep
the `window.gaps` gap only between them (the shell keeps the size before
and reports `state` until the window is moved). A maximized window with
sway's title bar loses the bar and its frame (`border none`, through the
adapter's `Framer`) while it is maximized: the panel entry carries its
title and close. Restore puts them back before the old size, and so does
the daemon when the person drags or resizes the window out of its
place. Windows that draw their own header keep it;
minimize uses sway's scratchpad, and on niri (no minimized state) parks
the window on a workspace named "minimized" at the end of the output,
hidden from the workspace list. The panel's window list shows the
windows of the visible workspace and the minimized ones: click focuses,
minimizes the focused one or restores a minimized one; middle click
closes; hovering an entry shows its close button; right click opens the
window menu (minimize, maximize, snap, float or tile, move to workspace
1 to 5, a small window grid, close; English and Brazilian Portuguese),
also on a right click on a sway title bar and with Super+Alt+Space.
Opened with the mouse, the menu opens at the pointer: the panel entry's
right click gives its position; a right click on a sway title bar runs a
key binding that does not say where the pointer is (sway's IPC has no
pointer position), so the menu's surface, which covers the display, takes
it from the pointer entering it as it maps under the pointer, and falls
back to the title bar after 300 ms. From the keyboard it opens under the
title bar (its rectangle asked of the compositor at that moment) or the
panel entry. Either way it flips to the other side of that point when it
would not fit and stays whole on the display, in logical pixels, so it
is the same on displays of any scale. Keys: Super+Up maximize or
restore, Super+Left / Super+Right snap, Super+Down restore or minimize,
Super+H minimize; focus moves with Super+Alt+arrows. The command bar
understands "minimize firefox", "maximize", "snap terminal to the left",
"restore text editor".

Mouse: drag a title bar or headerbar to move, Super+drag anywhere,
Super+right-drag to resize. Basalt OS's SwayFX: every floating window
resizes from a zone of 8 pixels outside its edges
(`floating_resize_margin`), and a double click on a headerbar maximizes.
Plain sway: compositor title bars and frames resize from their frame
edge, one pixel wide; client-decorated windows cannot be resized from
their edges (sway does not route the pointer outside a window's geometry)
and a double click on a headerbar does nothing. niri: edges resize
client-decorated windows and a double click maximizes.

Dialogs (a window with a parent: the compositor's `transient_for`, from
Basalt OS's SwayFX) keep the size their app gives them: the shell does
not maximize, snap or grid them, and arranging a workspace leaves them
out, unless the app itself asks with its maximize button. SwayFX opens
them centered over their window and keeps them above it.

What is drawn under the pointer is what the app gets: SwayFX 0.6 drew
every window stretched to its container's size while input was not, so a
window whose app keeps a size of its own, or has its title bar on a
subsurface (foot), got its clicks away from where it showed them; the
packaged build draws it at its own size. `lab/windows` measures it for
every kind of window, state and display.

Floating by default: sway `for_window [app_id=".*"] floating enable` (and
for X11 classes); niri `window-rule { open-floating true }`. Tiling stays
one key away (Super+T per window) and per workspace (`windows.arrange
tile`, the Windows settings page, or "tile windows" in the command bar).

New floating windows stay inside the usable area on sway: sway centers a
floating window on the whole output and lets it be as large as the
output, so a window as tall as the screen (IntelliJ IDEA restoring the
size it had, an X11 app asking for position 0,0) had its toolbar under
the panel. The daemon checks each new floating window in its first
seconds (at once, then after 0.4, 1.5 and 4 s, since X11 and Java apps
resize themselves after they map) and, when it does not fit the
workspace's usable area (the output minus the panel's exclusive zone),
shrinks and moves it inside. Fullscreen windows and windows that fit are
left alone.

The panel's window list never runs under the clock: entries shrink down
to their icon, and when even icons do not fit the list is clipped before
the clock and scrolls with the mouse wheel or a drag, keeping the
focused window's entry in view. Its entries stay keyboard stops of the
panel: Left and Right reach the ones scrolled out, and the list scrolls
to the entry with the keyboard focus.

## Window grid

The work area of a display (the output minus the panel and an always
shown dock) divided into cells, 3x3 by default, places the focused
window with the keypad: Super and a digit put it on the cell at that
digit's place on the keypad, and a second digit while Super is still
held makes it cover the block from the first cell to that one.

| Keys | What it does |
|---|---|
| Super+7, 8, 9 / 4, 5, 6 / 1, 2, 3 (keypad) | the top, middle or bottom row's left, middle or right cell |
| Super+7 then 9 | the top row (4 then 6 the middle row, 7 then 1 the left column, 1 then 9 the whole area, 7 then 5 the top left 2x2 block) |
| Super+0 (keypad) | restore the size before the grid, snap or maximize |
| Super+Enter (keypad) | maximize, again to restore |
| Super+plus, Super+minus (keypad) | one column wider or narrower, keeping the screen edge the window is against |
| Super+Ctrl+7, 8, 9 / U, I, O / J, K, L | the same cells without a keypad (the keypad printed on many laptop keys); Super+Ctrl+M restores. Off until turned on in Settings, Windows (sway) |

Both keysyms of each keypad key are bound (KP_7 and KP_Home), so the keys
work with Num Lock on and off. Placements are `window.set_state` with
the state `grid` and `cells` "column,row,width,height" on the display's
grid, like the snapped halves: floating, in logical pixels on the
display's own work area (correct on displays of different scales), the
`window.gaps` gap only between cells (two columns are exactly the snapped
halves), the geometry from before the first placement kept for restore,
and `state` "grid" reported until the window is moved. Agents and the
command bar reach it through the same action and the same confirmation.

The Super+Ctrl keys are off by default (`window.gridLetterKeys`): Ctrl
with J, K, L, U, I and O is an everyday key in editors, terminals and
chat apps, and a Super key brushed while typing one placed the window
and put the keyboard in the grid's mode. A keyboard's keypad cannot be
told from its key codes (laptop keyboards report keypad codes they have
no keys for), so the person turns them on. On sway the daemon writes
them to a managed include, `~/.config/basalt-shell/grid/sway.conf`,
loaded before the person's own files, and binds or unbinds them at once
(only when that changes what sway loaded). niri still binds them in its
shipped config.

Settings, Windows: the grid on or off (`window.grid`), its columns and
rows (`window.gridColumns`, `window.gridRows`, 1 to 8 and 1 to 4), and
the columns of wide displays (`window.gridWideColumns`, for displays at
least twice as wide as tall, such as a 2560x1080 ultrawide). On a grid
that is not 3 wide the keypad's columns reach the first, the middle (two
middle ones when the count is even) and the last column, and plus and
minus reach the others; the window menu's grid has every cell (a click,
or a drag from one cell to another).

The sequence (package `internal/wingrid`, daemon `internal/shell/grid.go`):
the keys go to the shell UI (`ipc call shell grid KEY`) and on to the
daemon (`grid.key`, shell UI only; a key that moves or resizes the
window is refused right after agent input, Escape and the end of the
sequence never are), which keeps the first digit, the window and the
time. A digit within 1.2 s of the last one extends; after
that, or after the sequence ended, a digit starts again. While it lasts a
light grid over that display shows the chosen cells (`GridOverlay.qml`;
no input, no keyboard; it fades with the motion tokens, at once when
motion is reduced).

On sway the first digit also enters the `basalt-grid` binding mode,
where the digits extend. sway cannot report Super's release there: it
arms a `--release` binding on a key press, and Super was pressed before
the mode began. So sway itself leaves the mode on the next press of
Super (a new sequence, or any other Super shortcut, then works as
usual), on Escape and on the keys that end a sequence, and the daemon
leaves it 1.2 s after the last digit, only if sway is still in it (the
voice mode is never touched). The keyboard is never left in the mode,
even when the shell is not running. Super released between two digits
starts a new sequence, since the second digit comes with a new press of
Super. niri has no binding modes or release bindings: the same keys, and
the sequence ends by its timeout.

The mode never outlives the sequence, whatever path a key took. sway
enters it from the binding itself, before the key reaches the daemon (or
when it never does: the shell UI busy, a refusal). So every path that
ends a sequence early (a refusal right after agent input, an unknown key,
no focused window, the grid off, a placement slower than the timeout)
leaves the mode too, and a watchdog follows sway's `mode` events: when
sway is still in `basalt-grid` 0.5 s after the sequence's own end (1.7 s
after the last key), the daemon leaves the mode, hides the hint and logs
it as a bug (`grid watchdog:` in the daemon's journal). The hint has its
own guard in the UI: its surface is unmapped a moment after its fade
starts, whether or not the animation ran, and a hint the daemon did not
end 2 s after its last update is dropped and the sequence ended. It never
takes the keyboard and its input region is empty. `lab/grid/stuck.sh`
checks that 2 s after any key sequence (typed by accident with Super
held, released early or late, key repeat, over the shell's own surfaces,
right after a window maps) the mode is `default`, no hint is mapped, and
clicks and Alt+Tab move the focus.

## Regular applications

| Need | How |
|---|---|
| File chooser, app chooser | xdg-desktop-portal-gtk on both compositors |
| Settings portal (color-scheme, accent-color) | -gnome first, -gtk second (the GTK backend does not publish accent-color) |
| Screenshot | -wlr on both (on niri, -gnome 50 asked for permission and never answered) |
| Screen sharing (PipeWire) | -wlr on sway / SwayFX, the output chosen on a sheet in the shell (`basalt-shell choose-output`, audited); -gnome on niri (niri implements the Mutter screen cast API, with its own chooser) |
| Dark/light and accent for every app (Flatpak too) | org.freedesktop.appearance color-scheme and accent-color through the portal, from gsettings written by the daemon |
| Privacy | a panel indicator while any app captures the screen, a camera or the microphone (PipeWire input streams) |
| GTK 4 / libadwaita | the portal settings live; exact palette for both modes (libadwaita CSS variables under a prefers-color-scheme media query) in a managed block of ~/.config/gtk-4.0/gtk.css, read when an app starts |
| GTK 3 | adw-gtk3 / adw-gtk3-dark switched with the mode; the accent in a managed block of ~/.config/gtk-3.0/gtk.css |
| Qt 5 / 6 | qt5ct and qt6ct (QT_QPA_PLATFORMTHEME=qt6ct:qt5ct) with a generated color scheme and fonts, when the app starts |
| Apps with their own colors | KeePassXC's default theme ("Automatic") follows the portal's color-scheme when it starts; FeatherPad's text area ignores the palette, so the daemon sets its `darkColorScheme` to the mode in `~/.config/featherpad/fp.conf` (read when it starts; not when the `apps.palette` token is `off`) |
| Icons, cursor, fonts | gsettings (icon-theme, cursor-theme, cursor-size, font-name, monospace-font-name) and the compositor's cursor |
| X11 apps | XWayland on sway; xwayland-satellite on niri (started on demand by niri) |
| Electron | Ozone Wayland (ELECTRON_OZONE_PLATFORM_HINT=auto), dark mode from the portal |
| Polkit agent | the shell's own (Quickshell polkit service), themed |
| Secrets | gnome-keyring (Secret Service and the Secret portal), unlocked at login by pam_gnome_keyring in greetd's PAM stack (gnome-keyring-pam) |
| Tray | StatusNotifierItem host in the panel |
| Notifications | org.freedesktop.Notifications served by the shell; sandboxed apps (Flatpak) through the notification portal, whose GTK backend hands them to the shell (below, Notifications) |
| Clipboard | wl-clipboard, cliphist history |
| Idle and lock | swayidle (basalt-idle.service) runs basalt-lock after the time of Settings, Screen lock (15 minutes by default, capped by the computer's policy), before sleep and on logind's lock request, and can turn the screens off; the shell's own lock screen (ext-session-lock-v1, PAM), swaylock in the theme's colors only as the fallback (below, Lock screen) |
| Autostart | basalt-session.target wants xdg-desktop-autostart.target |
| Flatpak apps | the session adds the Flatpak export directories to XDG_DATA_DIRS (login shells do it through profile.d; greetd starts no login shell), so the launcher and the panel find their launchers and icons, and those of RPMs whose scripts put icons there (Google Chrome) |
| Keyboard layouts | the session starts with the system's layouts (XKB_DEFAULT_* from /etc/X11/xorg.conf.d/00-keyboard.conf, as the login screen does), then the person's own from Settings, Keyboard (below); Super+Shift+Space switches to the next one |
| Java (JetBrains IDEs) | native Wayland by default in the 2026 IDEs; new windows are kept inside the usable area (above) |

## Settings, a program of its own

Decided 2026-12-04, after measuring the shell UI (docs/performance.md):
Settings is not part of the shell UI's process. It is `basalt-settings`,
a Quickshell program with the shell's own QML (`settings.qml` as its root,
the same theme, translation catalog and components), that starts when
Settings opens and ends when its window closes. The pages were built at
the shell UI's start even when never opened; the next pages (snapshots,
Bluetooth, mouse and touchpad, an app center) land in this program, not
in the always-on shell. The screenshot tool and the app center can later
move out the same way: a root QML file, a launcher, a daemon role.

How it fits:

| Part | Where |
|---|---|
| Program | `basalt-settings [PAGE]` (bin/), which runs `basalt-settings-launch` (libexec/basalt-shell): the only entry point of the SELinux domain `basalt_settings_t`. Like the UI's launcher it pins Quickshell from the system, the QML installed next to it, and an environment without plugin, import or preload paths (internal/uilaunch); it sets `BASALT_APP=settings`, which the QML reads (App.qml) |
| Window | a normal toplevel; Quickshell 0.2.1 names every program's window `org.quickshell`, so the desktop entry `org.basalt.Settings` gives `StartupWMClass=org.quickshell`, and the dock tells Settings from the installer (Quickshell too) by the unit and program of the window's process (the dock's matching rules). The launcher sets `QS_APP_ID=org.basalt.Settings`, the window's app id from Quickshell 0.3 on. The entry's id stays the same, so dock pins and the input guard's list keep working |
| One per display | the launcher takes `$XDG_RUNTIME_DIR/basalt-settings.DISPLAY.lock` and writes its pid there; a second launch on the same display sends `settings open PAGE` to the running one over Quickshell's IPC and ends. The daemon brokers the shell's own requests: `settings.launch` goes to the running program (event `settings-page`, and the daemon focuses its window by pid) or starts it |
| Started by | the daemon, as a transient service of the user manager (`app-basalt-org.basalt.Settings-*.service`, launch.go), never as a child of the daemon or the shell UI: a restart of the shell does not close Settings |
| Entry points | the panel's and quick settings' buttons, Super+comma (a toggle: the daemon closes the program), the launcher and the dock (the desktop entry, `Exec=basalt-settings`), notifications that open a page, `basalt-shell-ui ipc call shell settingsPage PAGE`, the update notice, and the typed action `settings.open` (an agent's, after the person confirms): all reach `settings.launch` or the program directly |
| Daemon role | `settings` (below) |
| Stays in the shell UI | confirmation sheets, the network's password dialog, the Bluetooth pairing sheet, polkit's password dialog, the chooser, the power menu's countdown, the lock screen. The keep-or-revert timer of Displays is the daemon's (displays.go): closing Settings, or Settings crashing, during the countdown reverts the change when the time runs out, as before |

The settings role. The daemon grants it to a peer of the same user in
`basalt_settings_t` running Quickshell (`selinux` mode), to Quickshell by
program name in `exe` mode, and to one connection at a time (as the ui
role). It may read what the pages show and make the person's own
settings changes, the ones the shell UI made when the pages lived there:
`execute` of the appearance and windows controls only (`theme.*`,
`motion.set`, `windows.arrange`), `theme.save_as`, `reload`, `keyboard.set`,
`keyboard.system`, `displays.*`, `panel.set`, `dock.set`, `shortcuts.set`,
`pointer.*`, `network.*` except the secret answers, `bluetooth.*` except
the pairing questions and answers, `voice.settings.set`, `models.*`,
and storing the system assistant's proposals (`drivers.*`, `updates.*`,
`channels.propose`, `fallback.propose`, `snapshots.propose`). It receives the events its pages
show (desktop, theme, displays, keyboard, dock, panel, voice settings,
models, network, update, pointer, bluetooth) and not proposals, the activity log,
notifications, choices, agent activity, push to talk or the network's
secret requests. It may not confirm: `decide`, `edit`, `chosen`,
`assistant.apply`, `assistant.submit`, the approval gate, the secret
answers, the Bluetooth pairing questions and push to talk stay the shell
UI's.

What Settings cannot confirm goes to the shell. Applying a system
assistant proposal (Additional drivers, Updates, Keyboard's login screen
layouts, the login screen of About) and a model download the approval
gate asks about are sent as `settings.confirm`; the daemon shows the
person a confirmation on the shell UI's sheet, with the assistant's own
title and evidence lines for the proposal (not a text from Settings), and
the code the assistant gives for it. The shell UI then applies it exactly
as it did before (polkit's password, or its decision at the gate as the
desktop decider) and answers `settings.confirmed` with the result, which
the daemon hands back to the page. The daemon accepts gate requests only
when it made them for this Settings program's own model downloads. A
confirmation waiting on the sheet counts as an open dialog (agent input
waits), a shell UI that restarts gets it again in its `state`, and it is
withdrawn at once when Settings closes (the wait follows Settings'
connection). A change the person confirmed and the shell UI is applying
is not withdrawn: the log says Settings closed while it was being
applied, and records its result when it ends. While Settings records a key shortcut, the shell's key
bindings tell it the key through the daemon (`settings.relay`,
`ui.relay`); a restarted shell UI learns that from its `state` too.

Records of what Settings prepares or changes (the system changes it
stores for the assistant, a theme saved, a model removed) name it as
the actor (`settings`), not the shell UI.

| Op | Who | What |
|---|---|---|
| `settings.launch`, `settings.close` | ui | open Settings on a page, close it |
| `settings.focus`, `settings.confirm`, `settings.relay` | settings | focus its window; ask the shell for a confirmation; tell the shell its page, a shortcut recording, the restart into staged updates |
| `settings.confirmed`, `ui.relay` | ui | the person's answer to `settings.confirm` and its result; the key a binding saw |

## Session

`basalt-session sway|niri|headless` sets the toolkit environment and
starts the compositor with the shell's config; the wayland-sessions
entries "Basalt" (sway) and "Basalt (niri)" call it, and
`basalt-headless.service` runs the headless session. `basalt-session-init`, started by
the compositor, exports the session's environment to the systemd user
manager (apps run in their own scopes and need DISPLAY, the Wayland and
Qt variables and the Electron hint), stops portals left from an earlier
session and starts basalt-session.target, the clipboard history and the
idle lock. Local additions: `~/.config/basalt-shell/sway.d/*` (sway) and
`~/.config/basalt-shell/niri/local.kdl` (niri). On sway they come last,
so a binding there replaces the shell's for the same keys, and quietly:
sway reports a duplicate binding as a config warning, with its red bar
and an "Exit sway" button, so the config's `swaynag_command` is
`basalt-shell-ui config-errors`, which drops the "Overwriting binding"
warnings of the person's files and of the managed includes (shortcuts,
displays, keyboard, grid; the shortcuts the daemon writes carry
`--no-warn` as well) and hands anything else to the shell: a notification
names each file and line. Only when no shell UI takes the report within
a minute does sway's own bar show it. When NVIDIA's kernel module
is loaded (the NVIDIA driver, even on a laptop where the integrated GPU
drives the display), sway and SwayFX start with `--unsupported-gpu`,
without which they refuse to start; niri needs no flag. The desktop profile of the Basalt
installer uses greetd with the Basalt login screen, basalt-greeter
([greeter.md](greeter.md)), and tuigreet as its text fallback. Run inside another desktop (a nested
window), the session does not export anything to the host's systemd user
manager and does not change the host's application settings.

### Starting, restarting and updating the shell

In a desktop session the daemon and the UI run as the user units
`basalt-shelld.service` and `basalt-shell-ui.service`. The compositor's
configuration runs `basalt-shell-ui start`, which writes the session's
environment to `$XDG_RUNTIME_DIR/basalt-session/shell.env` (what the
compositor gave it: WAYLAND_DISPLAY, SWAYSOCK or NIRI_SOCKET, the toolkit
variables) and restarts both units; they are part of
graphical-session.target and stop with the session. A UI or a daemon that
crashes comes back after a second or two, at most five times a minute;
then it stays down until `basalt-shell-ui restart`. The UI unit starts
after the daemon's and connects again until its socket is there.
Applications started from the shell run in their own units, so a restart
or a crash of the shell leaves every window open. Nested and headless
sessions, and systems without a user manager, run the two as plain
processes, as before (`BASALT_SHELL_NO_UNITS=1` does the same).

`basalt-shell-ui restart` stops the running UI and daemon and starts the
installed ones in the same session, in that order (the UI stops first,
the daemon starts first). It also takes over a shell that runs as plain
processes (a session started before the units, or a UI started by hand):
it stops those by PID, with the environment of the running daemon, and
starts the units. The work runs in a transient unit
(`basalt-shell-restart`), outside the UI that may have asked for it.
`basalt-shell restart` only points to it: that program runs confined as
the agents' client and never starts or stops the shell.

An upgrade under a running session: dnf replaces the daemon, the QML and
`/usr/share/basalt-shell/version` while the old pair keeps running. The
installed UI does not reload its QML by itself (shell.qml turns
Quickshell's file watching off; the launcher keeps it on only for a
development tree or with `BASALT_SHELL_DEV=1`), so the old UI keeps
talking to the old daemon. The daemon looks for a new installation every
ten seconds (the version file, and its own program replaced on disk) and
the UI sends its version in its hello; when the versions differ, or when
the daemon answers an operation of the UI with "unknown op" (a UI newer
than its daemon), the UI shows one notice under the panel, "Basalt shell
was updated. Restart the shell to finish.", with Restart the shell and
Later, and pages show that message instead of the daemon's error. IPC:
`update.state` (`pending`, `reason`, the daemon's, the UI's and the
installed version).

One shell UI per Wayland display: the launcher takes a lock in the
runtime directory named after the display, held by Quickshell for as long
as it runs, and refuses a second start with "the shell is already running
on this display" (exit status 3, which the unit does not restart on). A
headless session of the same user has its own display and starts its own
UI.

### Power menu

The power button at the right end of the panel, the one in quick
settings and Super+Shift+E open a small menu: Lock screen, Log out,
Suspend, Restart, Power off (icons, keyboard: Up, Down, Return, Escape).
Log out, Restart and Power off ask first: a card counts down 60 seconds
and then goes ahead by itself (as GNOME does), with the button to do it
now and Cancel, and lists the open app windows so the person saves their
work. Lock and Suspend run at once. Typed or spoken requests ("restart
the computer", "reiniciar o computador", "shut down", "desligar", "log
out", "sair da sessão", "lock", "bloquear a tela", "suspend") become the
same action as a proposal the person confirms (the translator's intents
are `lock_screen`, `log_out`, `suspend`, `restart`, `power_off`).

Everything goes through logind from the person's session: `systemctl
suspend|reboot|poweroff` and `loginctl terminate-session`, with the
system's polkit rules (an active local session may restart or power off
without a password when nobody else is logged in; otherwise polkit asks
through the shell's dialog). Lock runs `basalt-lock`, as Super+L, and
the idle lock (swayidle) also answers logind's lock request. Without a
running shell UI, Super+Shift+E falls back to the compositor's own
confirmation (swaynag on sway, niri's quit dialog).

### Lock screen

Locking never shows a blank screen. The shell UI locks the session
through the compositor's session lock (ext-session-lock-v1, Quickshell's
WlSessionLock; sway and niri): from the first frame every output shows
the blurred wallpaper with the time and the date (shell/LockSurface.qml),
and the main display also shows the card, in the login screen's look
(the same rule as the login screen: the display chosen in Settings,
Displays, else the built-in panel in use, else the largest; the output
that had the focus when the daemon does not answer). The other displays
are dimmed and show the time and the date only: the person's picture (AccountsService, else `~/.face`) or
initials, their name, and the password field with the keyboard already
in it and its hint, "Type your password to unlock" ("Digite sua senha
para desbloquear"). Under the field, one line says what the person
should know: Caps Lock (from the keyboard's LED, else guessed from the
typed letters), "That password did not work. Try again." after a refusal
(the card shakes and the field is cleared; after three, it points at
Caps Lock and the keyboard layout), "Too many attempts" when PAM says so,
and PAM's own messages (a fingerprint reader's prompt, an expiring
password). While PAM checks, the field says "Checking" and the button
spins. At the top right: the keyboard layout (press it to switch when
there are several), the network and the battery. The compositor gives
the keyboard to one lock surface (the first that appears, or the one
clicked), so keys typed on any output go into the card's field.

Keyboard: Return sends (only once something was typed), Escape clears
the field and the message, Tab moves between the field, the show
password and unlock buttons and the layout button, with the focus ring
on each (design rules above); nothing traps the focus.

Nothing from the desktop shows while locked: the compositor draws only
the lock surfaces, and they carry no notification text, window list or
preview. Volume keys work (niri's `allow-when-locked`); no other key
binding runs, so push to talk cannot start, and the daemon refuses it
anyway, with agent input and agent screenshots, while the UI reports the
lock (`ui.state`, which only the shell UI may send) or a locker program
runs.

Authentication is PAM's, in the UI process (Quickshell's PamContext,
service `basalt-lock`, `/etc/pam.d/basalt-lock`: system-auth, so
pam_unix checks the password through unix_chkpwd and a fingerprint
module added by authselect works through the same conversation); the
password goes from the field to PAM and nowhere else (never to the
daemon, never logged), and is cleared as soon as it is sent. The session
is unlocked in one place, after PAM's success for an answer the person
sent; the IPC target `lock` has only `lock` and `state`, there is no
unlock call, and shell/tests/lock.test.js checks both rules. While
locked the shell does not reload its files (an update installed meanwhile
waits until the unlock): rebuilding the lock surfaces under a held session
lock made Quickshell drop the lock in the lab, which the compositor turned
into its red "lock client gone" screen. The lock state is also kept in
PersistentProperties, should a reload happen anyway.

`basalt-lock` (Super+L, the power menu, swayidle on idle, before sleep
and for `loginctl lock-session`) asks the running shell UI (`ipc call
lock lock`), waits until the compositor confirms the lock (so the
computer never sleeps unlocked) and leaves a small guard. If the shell
UI stops while the screen is locked (a crash, or a restart to finish an
update), the compositor keeps the session locked and shows a plain
color; the guard waits for the shell UI to come back (its unit restarts
it; after two seconds the guard starts it itself), asks it to lock, and
the same lock screen is back, with the card and the field, still locked
the whole time (the compositor lets a new locker take over an abandoned
lock, and no step can unlock). Only when it does not take the lock over
within ten seconds (`BASALT_LOCK_RELOCK_WAIT`), or stops again within a
minute, swaylock takes the lock over, so the person can still unlock;
the shell UI is started again after that. A shell UI that is starting
when the lock is asked for (its unit restarting it) gets two seconds,
then swaylock locks instead. Without a running shell UI, swaylock locks
at once: the theme's colors over the wallpaper, its indicator always
visible (`--indicator-idle-visible`), the keyboard layout, Caps Lock and
failed attempts shown. Each lock is written to the journal (`journalctl
-t basalt-lock`).

Why the lock stays in the shell UI, and swaylock only as the last resort
(decided after the first day of daily use, 2026-12): the screen the
person found hard to read, a ring with only the keyboard layout under it
and no name, field or hint, was swaylock. The shell's own lock screen had
crashed with the rest of the UI (a dangling pointer in the notification
center's model, fixed in the same release) or had been restarted for an
update while locked, and the guard then handed the lock to swaylock for
the rest of that lock. The shell's lock screen keeps every guarantee
swaylock gives: it holds the lock through ext-session-lock-v1, so the
compositor sends input to the lock surfaces only and keeps the session
locked if the UI dies; the password goes to PAM in the UI process and is
never logged or sent to the daemon; the daemon refuses agent input,
agent screenshots, the screenshot tool and push to talk while the UI
reports the lock or a locker program runs. Moving the lock into a
separate locker process would not add a guarantee, and swaylock cannot
show a name, a picture, a visible field or a sentence: its options set
colors, the ring, the layout text and the background image only. So the
change keeps the shell's lock screen in front in all but the rarest
case (a UI that cannot start at all), and leaves swaylock's look as it
was.

Between the request and the first frame of the lock surfaces the
compositor shows a plain black screen (sway and niri blank every output
as soon as a session lock starts, before its surfaces arrive): about a
quarter of a second in the lab VM, from `loginctl lock-session` to the
clock and the field. If the shell UI dies, sway shows red and niri dark
red until the restarted shell UI takes the lock over (the time the UI
takes to start, a second or two on real hardware).

### Notifications

The shell UI is the notification server (Quickshell's, in
`shell/Notifs.qml`). It advertises what it implements: plain text bodies,
actions, images and persistence (the notification center keeps them);
no markup, links, action icons or inline replies. A Flatpak app (Slack,
any Electron app, anything that uses libnotify inside a sandbox) sends
through the notification portal; on sway and niri the portal's GTK
backend serves `org.freedesktop.impl.portal.Notification` (named in
`sway-portals.conf` and `niri-portals.conf`) and calls the shell's server
with an empty app name, the app id as the `desktop-entry` hint and the
default action as an action `default` with an empty label.

- The sender: the daemon resolves the installed application
  (`notification.app`, internal/shell/notifications.go) from the
  `desktop-entry` hint (the portal's app id), the sender's systemd unit
  when it gives its pid (`sender-pid`), its app name (also the entry's
  untranslated name), then its icon name, with the dock's matcher. The
  notification shows the entry's name in the session's language and its
  icon; the notification's own image (an avatar) stays the big picture
  with the app's icon next to its name. Nothing resolved: the sender's own
  name, a name made from its desktop id, or no name; never a generic
  "App".
- Buttons: the app's actions with a label. The default action is never a
  button, an action without a label is never one.
- A click on a notification, or Return on it in the notification center,
  opens it: the app's window is brought forward (its workspace and output
  shown, restored if minimized, the dock's rule for the window used last
  but never a minimize), the app gets its default action, and the
  notification closes. The notification server cannot give the app an
  activation token (Quickshell sends no `ActivationToken`) and sway gives
  the focus to a window that asks for it only when configured to (its
  default marks it urgent), so the shell moves the focus itself. Without a
  default action a click only brings the app's window forward; when the
  app has no window either, the notification does not look clickable and
  a click does nothing. The chevron shows a long body in full; it never
  opens the notification. The close button, or Delete, dismisses it.
- Agents: every click and button goes to the daemon first
  (`notification.activate`, the shell UI only). Right after agent input
  it is refused and audited, as the shell UI's other operations are, so an
  agent in a control session cannot open a notification or press its
  buttons as the person; the app is told only after the daemon's yes.
  Each click is written to the activity log with the app and the action,
  never the notification's text.

## Desktop shortcuts

Every key the shipped sway and niri configs bind, in one place
(`config/sway/config`, `config/niri/config.kdl`; the screenshot keys
come from the shortcuts include). Super is the logo key. The same keys
work on both compositors except where the last column says otherwise.
A shortcut recorded in Settings, Keyboard, Shortcuts cannot take any of
these (`internal/shortcuts` keeps the list in step with the configs).

| Keys | What | Notes |
|---|---|---|
| Super+Space, Super+D | launcher | |
| Super+A | command bar | |
| Super+S | quick settings | |
| Super+N | notifications | |
| Super+Comma | Settings | |
| Super+Escape | close the shell's open surface | |
| Ctrl+Alt+Tab, Super+B | the panel takes the keyboard; again, the dock | |
| Super+Shift+Space | next keyboard layout | |
| Super+V | push to talk: hold and speak | niri: press to start and stop |
| Super+Shift+Return, Super+Shift+BackSpace | type or drop the dictation waiting on the voice card | |
| Super+Shift+A | send the dictation waiting on the voice card to the assistant instead | |
| Super+Shift+Escape | stop an agent's control session | |
| Super+Return | terminal (foot) | |
| Super+E | files (Nautilus) | |
| Super+L | lock the screen | |
| Super+Shift+E | power menu | |
| Super+Q | close the window | |
| Super+F | fullscreen | |
| Super+T | floating or tiled | |
| Super+Up | maximize, again to restore | |
| Super+Down | restore; a normal window is minimized | |
| Super+Left, Super+Right | snap to the left or right half, again to restore | |
| Super+H | minimize | |
| Super+Alt+Space | window menu (with the grid picker) | a right click on a sway title bar opens it at the pointer |
| Super+keypad 1 to 9 | window grid: the focused window on a cell (7 8 9 the top row) | a second digit with Super held spans |
| Super+keypad 0 | restore the size before grid, snap or maximize | |
| Super+keypad Enter | maximize, again to restore | |
| Super+keypad plus, minus | one grid column wider or narrower | |
| Super+Ctrl+7 8 9, U I O, J K L | the grid without a keypad; Super+Ctrl+M restores | |
| Super+Alt+Left, Right, Up, Down | focus the window in that direction | niri: column or monitor, window or workspace |
| Super+Shift+Left, Right | move the window 40 px, or the column on niri | |
| Super+Shift+Up, Down | move the window 40 px | sway only |
| Alt+Tab | next window | |
| Super+O | overview | niri only |
| Super+1 to 5 | workspace 1 to 5 | |
| Super+Shift+1 to 5 | move the window to workspace 1 to 5 | |
| Super+Alt+1 to 9 | the dock's first nine icons, as a click | |
| Print | screenshot of an area, with drawing tools | Settings, Keyboard, Shortcuts changes it |
| Shift+Print | screenshot of the whole display | changeable |
| Alt+Print | screenshot of the focused window | changeable |
| Volume and brightness keys | volume, mute, backlight | |
| Touchpad keys (XF86TouchpadToggle, On, Off) | the touchpad on or off | sway falls back to its own command without the shell UI |

While the screenshot tool shows its frozen picture, the keys that would
open a shell surface over it or move windows under it (the launcher,
the panel and dock, the dock's icons, window states and the menu, the
window grid) do nothing until it closes.

## Keyboard and focus

Every surface of the shell and the login screen works with the keyboard
alone, the same way everywhere, and shows where the keyboard is.

### The model

| Key | What it does |
|---|---|
| Tab, Shift+Tab | the next or previous group or control, in visual order (left to right, top to bottom) |
| Left, Right | inside a row of choices or actions (a group); at the start of a Settings row, Left goes back to the sidebar |
| Up, Down | inside a menu, a list, the Settings sidebar; Up and Down move a row in a grid (quick settings tiles) |
| Home, End | the first or last control of the group or menu |
| a letter | in the Settings sidebar and the power menu, the next entry that starts with it |
| Return, Enter, Space | press the focused control |
| Menu, Shift+F10 | the context menu of the focused entry (a window in the panel, a tray icon) |
| Escape | close the sheet, menu or surface and put the focus back on the control that opened it; in Settings, from the page back to the sidebar |
| Ctrl+W | close Settings |
| Ctrl+Alt+Tab, Super+B | the panel takes the keyboard (Escape gives it back) |

A group (a row of theme cards, of accent swatches, of options; a menu;
the Settings sidebar; the quick settings tiles) is one Tab stop: Tab
enters it on the selected control (or the one focused there last), the
arrows move inside it, Tab leaves it. This keeps Settings short to cross
with Tab and follows the roving tab stop of the WAI-ARIA patterns.

### Where the focus starts and where it goes back

- Settings opens on the current page's entry in the sidebar; Up and Down
  move along the sidebar and the page follows; Right, Return or Tab go
  into the page.
- The calendar opens on today in its month (the month is one stop; the
  arrows move the chosen day).
- Quick settings opens on its first tile, the power menu and the window
  menu on their first entry, the launcher and the command bar in their
  text field, the drawer on its tab.
- A surface opened from the panel or from quick settings goes back to
  the button that opened it when it is closed with Escape (power menu,
  then quick settings, then the panel). Opened from a key binding, it
  gives the keyboard back to the window that had it.
- Every surface that asks for approval opens with the focus on its
  negative action, with the ring showing, so a stray Return never
  approves anything: a confirmation sheet from an agent (also with
  "Approve and remember") on Decline; a proposal or a permission (a
  folder, a mailbox, a site) in the command bar on Ignore, Don't allow
  or Discard, and the system assistant's Apply on Ignore; the drivers
  confirmation in Settings on Cancel; a model or voice download offer
  on Not now; the screen-share chooser on Cancel; the power menu's
  countdown on Cancel. The polkit dialog opens on its password field,
  where Return submits only once something was typed. The arrows keep
  the visual order (Right or Left, Shift+Tab, reach the positive
  button). The positive buttons of a confirmation sheet take no input
  for 0.7 s after it appears (keys included); Escape declines.
- A card that asks something by itself (a model download offer) takes
  the keyboard only when no surface or sheet has it, with Not now
  focused and Escape as Not now.
- The focus is never lost to nowhere: every card is a focus scope, so
  when the focused button disappears (it hid after being pressed) the
  card keeps the keyboard and Escape and Tab still work.

### The pointer stays where the person put it

The focus moving never moves the pointer. sway's default
(`mouse_warping output`) puts the pointer in the middle of the focused
window whenever the focus goes to a window on another display, and the
shell's sway config turns that off (`mouse_warping none`). With it on,
on a laptop with a monitor (daily use, 2026-12): a click on the dock's
icon of an app whose window was on the other display focused the window
and took the pointer there; so did any focus the shell asks for over IPC
(the dock, a notification, the window list's restore, a window menu's
choice), a window closing or opening on the other display, and an
application asking to be activated. These cannot be told apart from a
focus move made with the keyboard (Super+Alt+arrows, Alt+Tab, the
launcher), so none warps: the focus does not follow the mouse, so where
the pointer rests never changes which window gets the keys. A person who
wants the old behavior sets `mouse_warping output` in
`~/.config/basalt-shell/sway.d/` (included last). niri does not warp
unless its config asks (`warp-mouse-to-focus`), and the shipped one does
not.

`lab/pointer/run.sh` checks it on two headless outputs laid out like the
laptop and monitor where it was seen (150 % and 100 %, side by side, a
window ending exactly at the boundary): clicks on the dock, the panel's
window list, title bars (left, at the boundary, right with the window
menu, middle, a drag), an application's own maximize, restore and
minimize, shell surfaces closed with Escape and by a click outside, and a
window on the other display closing by itself. After each, a lab client
(`lab/pointer/where`, a transparent overlay that sway reports the pointer
to) reads where the pointer is; any change the click did not make fails
the run. `MOUSE_WARPING=output lab/pointer/run.sh` shows what it catches
with sway's default.

### The focus ring

- 2 px wide, 2 px away from the control's edge, following its corners.
- Its color is the accent used as a foreground (`color.accentFg` when a
  theme defines it), moved toward white in dark mode or black in light
  mode until it has at least 3:1 against the page, panel and card colors
  (WCAG 2.2, 1.4.11 and 2.4.13), whatever accent the person picks
  (`Theme.focusRing`). High contrast on the login screen uses its yellow.
- It shows only for the keyboard: a click focuses a control without the
  ring, the next key shows it again (the focus-visible rule of the web,
  `Ui.focusVisible`). Text fields show it whenever they have the focus.
  The login screen is used with the keyboard first and shows it always.
- Scrolling areas that clip what is outside them (the activity feed, a
  long report, the NVIDIA license) draw it on their inner edge.

### Building a new screen

A model given to a ListView or a Repeater (a JavaScript array) holds
plain data only, never a QObject (a notification, an action, a screen, a
desktop entry, a tray item) inside its objects: Qt keeps such an array as
variants with plain QObject pointers, and an object deleted while it is
there crashes the UI when a delegate is created. Keep the object apart,
by an id, and drop it when it goes. The notification center did this:
an app closed a notification with buttons, Quickshell deleted its action
objects, and opening the center (then a click on the panel's clock, now the bell's job) wrapped
the dangling pointer (SIGSEGV in QV4::QObjectWrapper::wrap). Notifs.qml
now keeps the live notifications by key and gives the models text only.

The behaviour lives in shared components (`shell/`), so a new screen
gets it by using them:

| Component | Use it for |
|---|---|
| `Pressable` | anything that does something when pressed (a tile, a swatch, a card, a menu row, a panel entry): Tab stop, Return and Space, context menu keys, focus ring, click focus without ring, screen reader role, name, description and checked state |
| `Btn` | buttons (a Pressable with icon, text and variants) |
| `Field` | one line of text: Tab stop, focus ring, name for screen readers; Escape goes on to the surface |
| `Slider` | numbers: Left, Right, Up, Down, Page Up, Page Down, Home, End; ring on the knob |
| `NavRow`, `NavFlow`, `NavColumn` | a group with one Tab stop and arrows (rows and wrapping rows of choices, menus and lists; `typeAhead` for letters) |
| `FocusRing` | the ring, for a control not built on Pressable |
| `Nav` | `initial` (focus a surface's first or named control when it opens), `groupKey` (arrows for any container: add `navRoving` and `tabStop`), `scrollKey`, `reveal` (scroll a focused control into view, done by the components) |
| `Surface` | cards: a focus scope; put the surface's Escape on it |

Rules for review:

1. No Rectangle with a MouseArea as a control: use Pressable or Btn.
2. Every icon-only control sets `accessibleName` (in the catalog, Tr.t);
   toggles and choices set `checkable` and `checked` or `active`.
3. Choices in a row go in a NavRow or NavFlow; menus and lists in a
   NavColumn. Each control in them is a direct child (a Repeater
   delegate counts).
4. A surface that takes the keyboard (`WlrKeyboardFocus.Exclusive` while
   open, never OnDemand: OnDemand only gets the keyboard after a click)
   calls `Nav.initial` when it opens and handles Escape on its Surface
   with `Ui.dismiss()` (or its own decline or cancel).
5. Open a surface from a control with `Ui.openFrom(surface, page, from,
   key)` (or `toggleFrom`), so Escape comes back to that control.
6. Never move the focus to a control the person did not reach (no
   focus theft from apps): surfaces take the keyboard only while they
   are open, and cards that ask by themselves wait for open surfaces.
7. Approval surfaces open focused on the negative action (Decline,
   Don't allow, Cancel, Not now), never on Confirm, Allow or Approve:
   a stray Return must never approve anything. A text field focused
   first ignores Return while it is empty.

### Tests

`lab/keyboard/run.sh` runs the shell in a container with sway headless
(Fedora's sway, the pixman renderer; SwayFX needs a GPU) and types with
wtype, as a person would, through the compositor: Settings (sidebar,
type-ahead, every group of the Appearance page, the slider, back to the
sidebar, the Voice and Additional drivers pages, Ctrl+W), quick settings
(tiles grid, themes, buttons, the power menu and back), the panel
(Ctrl+Alt+Tab, along it, the power menu and quick settings from it and
back), the window menu, the launcher, the command bar (a proposal
opens on Ignore and Return declines it; Left and Return apply one), an
agent's proposal (the sheet opens on Decline and Return right away
declines; Right to Confirm and Return confirms; Escape declines), the
screen-share chooser (opens on Cancel, Return cancels, Shift+Tab and
Return choose), the drawer's tabs, the Keyboard page (the picker, a layout
added, moved and removed, the switch key, the try field) and the panel's
layout indicator, in dark and light mode. After
each step the shell's IPC says which control holds the keyboard
(`ipc call shell focused`) and which surfaces are open (`surfaces`);
screenshots go to the output directory. `lab/greeter/e2e-fake.sh` does the
same for the login screen (the top bar and the language menu with the
keyboard alone, then the login), and `lab/lock/run.sh` for the lock
screen (two outputs, the real PAM stack: the field focused at once, a
wrong password, Escape, Caps Lock, the right password, the shell UI
killed while locked, the swaylock fallback).

## Packaging

`basalt-shell` RPM (spec in `packaging/`): daemon, client, UI launcher,
Settings (`basalt-settings` and its launcher), QML, themes, session files, portal configuration, polkit policy and
helper; `basalt-shell-selinux`: the `basalt_agent_base` and
`basalt_shell` modules. Every dependency (sway, Quickshell, niri,
xwayland-satellite, the portals, grim, wtype, wayvnc, qt5ct, qt6ct,
gnome-keyring-pam) is in Fedora 44's own repositories: no COPR.
