# Confirmation boundary: SELinux domains and peer checks

Agents may ask the desktop for anything in the closed set of typed
actions; only the person confirms. This page describes how that is
enforced, what was tested and what it does not cover.

## Domains

| Domain | Entered by | Role |
|---|---|---|
| `basalt_shell_t` | executing `/usr/bin/basalt-shelld` (`basalt_shell_exec_t`) | the daemon: owns desktop state and every change, checks each peer of its socket |
| `basalt_shell_ui_t` | executing `/usr/libexec/basalt-shell/basalt-shell-ui-launch` (`basalt_shell_ui_exec_t`) | the shell UI (Quickshell). The only domain whose connections may confirm |
| `basalt_settings_t` | executing `/usr/libexec/basalt-shell/basalt-settings-launch` (`basalt_settings_exec_t`) | Settings (Quickshell), only while its window is open: the person's own settings changes, never a confirmation (below) |
| `basalt_agent_mcp_t` | executing `/usr/bin/basalt-shell` (`basalt_agent_mcp_exec_t`) | the shell's MCP server and command line: an agent domain |

Files: the daemon's socket directory `$XDG_RUNTIME_DIR/basalt-shell` (and
`basalt-shell-headless`) is `basalt_shell_runtime_t`, created by the
daemon through a named type transition.

The session (greetd, `unconfined_t` on Fedora) starts the three programs
and the kernel moves each into its domain. The UI launcher pins what runs
in the UI domain: Quickshell from `/usr/bin`, the QML installed next to
the launcher, and an environment without plugin, import or preload paths
(`QT_PLUGIN_PATH`, `QML2_IMPORT_PATH`, `LD_*`, `BASALT_SHELL_QML` and the like).

## The check on the socket

Every connection is classified by what the kernel says about the peer,
not by what the client claims:

- `SO_PEERCRED`: same uid as the daemon, else the connection is closed;
- `SO_PEERSEC`: the peer's SELinux context; the `ui` role (confirm,
  decline, answer a choice, act directly) is granted only when its type is
  `basalt_shell_ui_t` and its executable is Quickshell;
- one UI connection at a time: a second process asking for the `ui` role
  while the shell UI is connected is refused (the same process
  reconnecting replaces its old connection);
- the `settings` role (Settings' own changes, no confirmation) is granted
  the same way to `basalt_settings_t` running Quickshell, one connection
  at a time.

Every other connection is an agent: it can read, propose and wait. Each
refusal is written to the activity log with the peer's pid, program and
context. The daemon picks the mode at start (`BASALT_SHELL_UI_CHECK`):

| Mode | When | Who may confirm |
|---|---|---|
| `selinux` | the `basalt_shell` policy is loaded (default when it is) | peers in `basalt_shell_ui_t` running Quickshell |
| `exe` | no policy (containers, systems without SELinux) | any process named `quickshell` of the user: weak, shown as such in Settings |
| `insecure` | development and unit tests only | any process of the user |
| `none` | `selinux` required but the policy missing | nobody |

The audit actor carries what the kernel says about the agent, for
example `agent:mcp#3f9a0c12de41 (basalt_agent_mcp_t)`: the client's own
label (`mcp`), the agent's identity and its domain. Only the identity and
the domain decide anything; the label is for the person to read.

### Agent identity

An agent is the process at the other end of the socket. The identity is
a hash of the boot, the process id from `SO_PEERCRED` and that process's
start time (`/proc/PID/stat`), so a later process that gets the same
process id is another agent. One `basalt-shell mcp` server (the MCP
server one agent session starts) is one agent; each `basalt-shell ctl`
call is one too, the same unit the control sessions are bound to. Two
agents in one domain that send the same label (every MCP server sends
`mcp`) are still two agents: each reads only its own requests in full
(below). A process that reconnects keeps its identity.

Where the kernel gives a pidfd for the peer (`SO_PEERPIDFD`, Linux 6.5 and
later, Basalt's kernels) the daemon reads the start time while the pidfd
shows the process alive, so the identity is the connecting process's
own, and a peer that is gone before that is refused. On older kernels it
falls back to the process id the kernel recorded at connect time: a peer
that exits at once, and whose process id a new process takes before the
daemon reads it, would be given that new process's identity.

Limits of this unit: the identity is the process, not the program or the
person behind it. Two MCP servers of one agent application (two sessions
of it) are two agents; a `ctl` call does not read in full what an
earlier `ctl` call asked (the person reads that in the shell's Activity
list). A process that hands its connection to another (passing the
socket) shares its identity with it, as with any credential it chooses
to share. Records written before identities existed (an actor without
`#`) match no agent's actor, so no new agent reads them in full; they
stay in the chain, which still verifies.

## What the agent domain may do

`basalt_agent_mcp_t` may connect to the daemon's socket and nothing else
of the desktop: no Wayland socket (so no input injection, screen capture
or clipboard of its own), no X11 socket, no D-Bus session bus, no
PipeWire, no files in the home directory, no network, no transition into
the UI or daemon domains. Screenshots and input exist only through the
daemon, which applies the confirmation, control-session and audit rules
(design.md, "Agents' last resort"). It writes nothing on disk:
`basalt-shell screenshot` writes the PNG to stdout, MCP clients get it
inline.

## Applications the shell starts

An application started from the launcher, the command bar or an agent's
confirmed `app.launch` runs in the person's own domain, the one their
session runs in (`unconfined_t` for an unconfined user, the login domain
of a confined one), never in `basalt_shell_t`. The daemon does not execute
the program itself: it asks the systemd user manager to start a transient
service (`systemd-run --user`, unit `app-basalt-<id>-<random>.service` in
`app.slice`, `Type=exec`, `ExitType=cgroup`), and the manager, which runs
in the person's domain, starts it. A scope (`systemd-run --scope`) would
not do: the program would be a child of the daemon and inherit
`basalt_shell_t`, which versions up to 0.3.1 did. Without a user manager
(containers, nested test sessions) the compositor starts the program, also
outside the daemon.

Why it matters: the daemon's type is its identity. A program in
`basalt_shell_t` could not confirm (only `basalt_shell_ui_t` can), but it
would carry whatever the daemon's domain is allowed, now or once it is
confined, and its denials and audit records would name the shell. The
session's environment (display, toolkit and compositor variables) is
passed to each service explicitly, so headless sessions work the same.

## The agent family (shared with basalt-agent)

`basalt_agent_mcp_t` is a member of the Basalt agent family. The family's
base module, `basalt_agent_base`, lives with basalt-agent ([basalt-os](https://github.com/basalt-os/basalt-os),
`packages/basalt-agent/selinux`, package `basalt-agent-selinux`): the
attribute `basalt_agent_domain`, the baseline `basalt_agent_domain_type()`,
helpers such as `basalt_agent_use_terminals()`, and the neverallow rules
of every agent (no credentials, no home or user runtime sockets, no
escalation). This module builds on it and adds the shell's part of
"agents request, the person confirms":

| In `basalt_shell` | Use |
|---|---|
| `basalt_shell_request(domain)` (interface) | let an agent domain reach the daemon's socket (search the user runtime directory, write the `basalt_shell_runtime_t` socket, `connectto` `basalt_shell_t`); given to `basalt_agent_mcp_t`, available to basalt-agent's domains |
| `basalt_shell_mcp_run(domain, role)` (interface) | let another agent domain run the shell's MCP server in `basalt_agent_mcp_t` |
| neverallow rules | no `basalt_agent_domain` may transition into, trace, execute the entry point of, or connect to `basalt_shell_ui_t`, or transition into the daemon |

The confirming side is the daemon's check, not a policy attribute: a
daemon that accepts confirmations (the shell today, the system assistant
later) reads `SO_PEERSEC` and accepts only its UI domain, as
`internal/shell/peer.go` does; the policy keeps every agent out of that
domain.

Fedora's policy store does not check `neverallow` at install time
(`expand-check = 0`); the tests below check the same things by behaviour,
and `sesearch` shows no transition, `connectto` or `ptrace` from
`basalt_agent_mcp_t` to the UI or daemon domains besides `connectto` on
the daemon's socket.

(The first version of this work had its own small base module with the
same name; it was replaced by the one from basalt-agent before release.)

## Tests (lab VM, enforcing, `lab/demo/security-test.sh`)

| Test | Result |
|---|---|
| T1 an `unconfined_t` process (python) asks for the ui role and confirms an agent's request | refused: domain `unconfined_t` |
| T2 a copy of python named `quickshell` (passes the old program-name check) | refused: domain `unconfined_t` |
| T3 `basalt-shell ctl` (`basalt_agent_mcp_t`) with the ui role | refused: domain `basalt_agent_mcp_t` |
| T4 the MCP server: no tool can confirm; the request stays pending | pending |
| T5 unconfined code switching itself to `basalt_shell_ui_t` (setcon) | denied by SELinux (`dyntransition`) |
| T5b a second, genuine shell UI started while the first runs | refused: another shell UI is connected |
| T6 to T9 `basalt_agent_mcp_t` connecting to the Wayland, D-Bus, X11 and PipeWire sockets | permission denied (SELinux; the base policy does not audit these) |
| T10 the request after all attempts | still pending |
| T11 the person presses Enter on the confirmation sheet | applied, decided by `ui` |
| T12 an agent's confirmed `app.launch` (foot); the launcher (Firefox) | each in its own `app-basalt-*.service`, running in `unconfined_t`, the session's domain |
| T13 processes in `basalt_shell_t` after the launches | only `basalt-shelld` |

AVC denials during normal use (session start, shell UI, command bar, MCP
tools, screenshots and a control session, the headless session, apps
started from the shell, among them Firefox playing audio with realtime
threads from rtkit): 0. The only denials are those of T5 to T9, the
attacks being refused (depending on the base policy version they are
logged or hidden by `dontaudit` rules, visible with `semodule -DB`).
Retested on the 0.3.1 live desktop image (SwayFX, enforcing) with the
launch change: T1 to T13 pass.

Before that change, an app started from the shell ran in
`basalt_shell_t`. Firefox asks rtkit for a realtime audio thread at
start, and `rtkit_daemon_t` may not set the scheduler of `basalt_shell_t`:
the likely source of the rtkit AVC seen on the first live desktop image,
gone since apps run in the person's domain (rtkit now grants Firefox's
thread, no denial).

## Voice and skill domains (0.4)

Seven more domains hold the voice service, its synthesizer and downloader, and the skills' workers. They
form the attribute `basalt_skill_family` and are started by the shell
daemon (the voice service by the user unit):

| Domain | Program | May | May not |
|---|---|---|---|
| `basalt_voice_t` | basalt-voiced | PipeWire (its socket type `basalt_pipewire_sock_t`), its runtime directory, the speech models | network, home files, Wayland, D-Bus |
| `basalt_skill_index_t` | basalt-skill-index | read plain home content (`user_home_t`) of granted folders, write the index | network, keys, configuration |
| `basalt_skill_t` | basalt-skill | read the index; web, IMAP and DNS ports in a per-job network session | home files, credentials, SMTP |
| `basalt_skill_send_t` | basalt-skill-send | SMTP and DNS in a session that allows only the account's server | the index, the mailbox, web ports, home files |
| `basalt_skill_files_t` | basalt-skill-files | list, create and rename in plain home content | open, read, write or delete a file; network |
| `basalt_voice_tts_t` | Piper (`/usr/libexec/basalt-voice/piper/piper`, run by the voice service) | read voice files (the system's and the person's `basalt_user_voice_t`) and the phoneme data, write the WAV files in the voice service's runtime directory | any socket (network, PipeWire, the session), writing a voice, running a program, other home files |
| `basalt_voice_get_t` | basalt-voice-get (run by the daemon after the person confirmed a catalog voice) | HTTPS and DNS, the CA certificates, the catalog snapshot in `/usr`, the files of `~/.local/share/basalt/voices` | other home files, the settings, running a program |

The person's own voices (`~/.local/share/basalt/voices`, type
`basalt_user_voice_t`, given to the directory when the daemon creates it)
are written only by the daemon (a voice file the person adds) and the
downloader, and read by the synthesizer; the voice service only lists
them. A voice is a model file that onnxruntime parses, and one a person
added is data Basalt did not check beyond its size and checksum, so the
program that parses it has the narrowest domain of the family: a parser
bug reached through a hostile file finds no network, no microphone, no
socket and no other file of the home directory.

The person's voice and assistant settings (`~/.config/basalt`, type
`basalt_user_conf_t`, given to the directory when the daemon creates it)
are read and written only by the daemon; none of these domains opens
them (they get the values with each request), and `neverallow` rules
keep every agent domain and every domain of the family from writing
them.

None of them may run a general program. The few tools they need get
types of their own, `basalt_voice_tool_exec_t` (whisper-cli, pw-cat;
Piper is the entry of its own domain, `basalt_voice_tts_exec_t`), `basalt_pdf_tool_exec_t` (pdftotext, pdfinfo) and
`basalt_browser_exec_t` (Chromium), which every other domain may still run
as before. `neverallow` rules keep `bin_t`, `shell_exec_t`, the setuid
helpers' types (sudo, su, passwd, chfn, mount, fusermount and others;
pkexec and newgrp are `bin_t`), `usr_t`, `etc_t`, running a library or the
dynamic loader as a program, and running anything they can write (home,
temporary and memory files) out of these domains. The workers and the
voice service also set `no_new_privs`. Fedora's `corecmd_exec_bin` is
not used: on Fedora it grants every `base_ro_file_type`, the shell
included. The lab's escape matrix (`lab/voice/tests/escape-test.sh`)
checks each domain against what it may do.

## The login screen (basalt_greeter, 0.7)

The graphical greeter has its own module, `basalt_greeter` (package
basalt-greeter-selinux), independent of the agent family. greetd's
greeter runs in `xdm_t` on Fedora; executing
`/usr/libexec/basalt-greeter/basalt-greeter` (`basalt_greeter_exec_t`)
moves it, its sway and Quickshell into `basalt_greeter_t`, a confined
domain (not `unconfined_domain`). It may use the DRM and input devices
logind hands over, connect to greetd's socket (`xdm_var_run_t`), read
`/etc/passwd`, AccountsService pictures, session files, themes, fonts and
the X11 keyboard configuration, talk to logind, NetworkManager and UPower
on the system bus, run systemctl for suspend, restart and power off
(logind and polkit decide), and manage `/run/basalt-greeter`
(`basalt_greeter_runtime_t`, also its XDG runtime directory) and
`/var/cache/basalt-greeter` (`basalt_greeter_cache_t`). It is given no
access to `shadow_t`, home directories or user runtime directories, no
session bus and no network sockets. Qt's probe for executable memory
(QML and regular expression JIT) is refused and not audited: QML runs
interpreted. The text fallback (`greeter-session` running tuigreet)
stays in `xdm_t`, so a broken policy cannot lock anyone out.

Lab (Basalt OS VM, enforcing, `lab/greeter/`): boot with the splash and a
LUKS prompt, the greeter, two people, wrong passwords, the session and
power menus, restart from the greeter, on virtio-gpu with virgl and
without a GPU (llvmpipe): no denials for `basalt_greeter_t` with the
dontaudit rules in place; with them off (`semodule -DB`), only the JIT
probe and Quickshell's file watch, both deliberate.

### With the proprietary NVIDIA driver

Measured on a laptop with driver 595 (Intel panel, an external monitor on
the NVIDIA GPU, enforcing), the first boot of the login screen recorded
four kinds of denials for `basalt_greeter_t`, decided one by one in
`selinux/basalt_greeter.te`:

| Denied | What it is | Decision |
|---|---|---|
| `execute` on `basalt_greeter_cache_t`, `create` and `write open` on `tmp_t` | NVIDIA's GL library writes code to unlinked temporary files (`.glXXXXXX`) and maps them executable: its cache directory first, then `$TMPDIR` or `/tmp`; refused, it falls back to slower paths | The launcher points `TMPDIR` and `__GL_SHADER_DISK_CACHE_PATH` at one directory, `/var/cache/basalt-greeter/cache/nvidia`, with its own type `basalt_greeter_nvidia_t` (a directory named `nvidia` created in the cache gets it at once). Only there may the greeter map files executable, never run them (`execute` without `execute_no_trans`); the rest of the cache and `/tmp` stay data. Fedora lets GDM's `xdm_t` execute everything in `/var/lib/gdm` and `user_tmp_t`; this is narrower, and the domain already holds `execmem` |
| `search` on `sysctl_dev_t` | the libraries read `/proc/sys/dev` | allowed (`kernel_read_device_sysctls`), read only, as for `xdm_t` |
| `execute` on `xserver_exec_t` (`nvidia-modprobe`) | the setuid helper that creates missing device files and loads modules; the libraries run it when a device file is missing | not allowed: running it means a transition to `xserver_t`, an unconfined domain on Fedora. The device files are created before the greeter instead: greetd runs `/usr/libexec/basalt-greeter/nvidia-nodes` as root first (`ExecStartPre` in its drop-in), which runs nvidia-modprobe for each GPU, modeset, uvm and the capability files when the NVIDIA module is loaded, and does nothing otherwise. The denial stays audited, so a missing device file shows |

The rules that name types of other modules (`xserver_misc_device_t`,
`xserver_exec_t`) sit in optional blocks, so the module builds and loads
without them. The shell UI and the lock screen run in `basalt_shell_ui_t`,
which is an unconfined domain for now, and the session's sway in the
person's own domain: none of these three behaviours is refused there.

After a boot with the driver, `journalctl -b | grep 'avc: *denied' | grep basalt_greeter`
should print nothing.

## The approval gate (0.8)

On Basalt OS with basalt-gate installed, the gate decides who decides,
from the kernel's view of each peer: `basalt_shell_ui_t` is one of its
desktop deciders, `basalt_shell_t` one of its trusted relays (it may say
it asks for the person, the assistant, an agent or an app) and the
executor of the shell's actions. Agent domains, including
`basalt_agent_mcp_t`, may ask the gate but never decide there (the gate
refuses and records it; its SELinux module keeps agents out of its
decider domains and its rule store). The shell module connects the daemon
and the UI to the gate's socket when the gate's policy is loaded
(`optional_policy`).

## The lock screen (0.9.2)

The lock screen checks the person's password with PAM inside the UI
process (`basalt_shell_ui_t`, PAM service `basalt-lock`). pam_unix cannot
read `/etc/shadow` as the person, so it runs `unix_chkpwd`; the module
moves that helper into `chkpwd_t` (`auth_domtrans_chk_passwd`), the
standard domain for it, as swaylock's check does from `unconfined_t`.
Neither the UI nor the daemon reads the shadow file, and the password
never reaches the daemon. Tested in the lab VM, enforcing: lock and
unlock on sway and niri, wrong and right passwords, the shell UI killed
while locked and restarted by basalt-lock's guard (back in
`basalt_shell_ui_t`), with no AVC denials.

## The network and the login screen's layout (0.10)

The network page and popover add no socket and no new domain to the
desktop: the daemon (`basalt_shell_t`, an unconfined domain) reaches
NetworkManager on the system bus and the Secret Service and the file
chooser portal on the session bus, and exports one object on the system
bus, NetworkManager's secret agent. What keeps agents out:

- The system bus's policy for NetworkManager lets only root send to the
  `org.freedesktop.NetworkManager.SecretAgent` interface, so no process of
  the person (an agent included) can call the agent; the agent also
  answers only the current owner of NetworkManager's name.
- `basalt_agent_mcp_t` and the rest of the agent family have no session
  bus (above): they cannot ask the keyring for a saved VPN password, nor
  watch the session bus while the daemon reads one.
- On the daemon's socket every network change, the full network state
  and the secret requests and answers are the shell UI's
  (`basalt_shell_ui_t`) only; agents get the coarse `network.status`.
- The activity log keeps the person's network names (the Wi-Fi networks
  joined, the connections changed, the VPN files imported, the
  connection a password was asked for), but agents read it through a
  view: those records reach an agent connection only in a coarse, name
  free form ("a Wi-Fi network joined", whether it worked), with no
  hashes. See "Who reads the activity log" below.
- The VPN plugins' authentication dialogs and `nmcli connection import`
  (which loads a VPN plugin's parser for the file the person picked) do
  not run in the daemon's domain: the daemon starts them as transient
  services of the person's systemd user manager (`systemd-run --user
  --pipe --wait`), the way it starts applications, so they run in the
  person's own domain (`unconfined_t`, or the login domain of a confined
  user) and never in `basalt_shell_t`, which the approval gate trusts as a
  relay and the ledger names as the shell. Their standard input and
  output are still the daemon's pipes: a dialog gets the connection's data
  and saved secrets on its standard input, never on a command line, and
  the dialog runs with a small environment of its own (`env -i`). Only a
  dialog in a system directory, root's and writable by nobody else, is
  run. The arguments reach the program exactly as given: `systemd-run`
  runs with `--expand-environment=no` (since systemd 254 it expands `$VAR`
  and `${VAR}` in a command's arguments by default, which would change a
  file name or a connection name with `$` in it), and nmcli is named by
  its path (`/usr/bin/nmcli`), not found through the user manager's
  `PATH`. When the daemon gives up on one (its time is up), it stops the
  unit itself, not only `systemd-run`. Without a user manager
  (containers, development sessions) both run as children of the daemon,
  as before, and the daemon logs it.

The login screen's layout copy has a domain of its own, in the
`basalt_greeter` module:

| Type | What |
|---|---|
| `basalt_greeter_displays_t` | `/usr/libexec/basalt-shell/basalt-greeter-displays` (`basalt_greeter_displays_exec_t`), entered from the daemon (through pkexec, which keeps the caller's domain) or an administrator's shell: reads one request on its standard input, writes `/var/lib/basalt-greeter` and nothing else |
| `basalt_greeter_layout_t` | `/var/lib/basalt-greeter` and the copy: written by the helper, read by `basalt_greeter_t` (never written by it) |

Who may run the helper as root is polkit's decision
(`org.openbasalt.shell.greeter-displays`: administrators of the active
local session, no one else).

## Bluetooth and the mouse and touchpad (0.11)

Bluetooth adds one peer on the system bus and no new domain. The daemon
(`basalt_shell_t`) talks to bluetoothd (`bluetooth_t`) and exports BlueZ's
pairing agent; `basalt_shell.te` states it with the reference policy's
interface in an optional block, `bluetooth_dbus_chat(basalt_shell_t)`
(send and receive messages with bluetoothd, both ways, since bluetoothd
calls the agent), left out where the bluetooth policy module is absent.
The daemon is an unconfined domain today, so the rule states the intent
and keeps working once it is confined. The shell UI, Settings and the
agent domains never talk to bluetoothd: they talk to the daemon.

What keeps agents out of pairing:

- The system bus's policy for BlueZ (`/usr/share/dbus-1/system.d/bluetooth.conf`)
  lets only root send to the `org.bluez.Agent1` interface, so no process
  of the person can call the shell's agent; the agent also answers only
  the current owner of `org.bluez` (AccessDenied for anyone else).
- `basalt_agent_mcp_t` and the rest of the agent family have no system or
  session bus access of their own: they cannot reach bluetoothd to pair,
  connect or watch scans.
- On the daemon's socket every Bluetooth change and the full state are the
  shell UI's and Settings', the pairing questions and answers the shell
  UI's only; agents get the coarse `bluetooth.status`, with no names or
  addresses.

The mouse and touchpad settings need no rule: on sway they go over the
compositor's IPC socket the daemon already uses, on niri into an include
in the person's config directory the daemon already writes; on niri the
daemon reads `/proc/bus/input/devices`.

Tested in a lab VM with SELinux enforcing (`lab/bluetooth/vm.sh`): the
kernel's virtual Bluetooth controller (`hci_vhci`, BlueZ's `btvirt`)
under a real bluetoothd, the daemon in `basalt_shell_t`; the AVC denials
of the run are listed in the pull request.

## Screen lock

Settings, Screen lock adds no domain and no rule. The idle process
(swayidle, through `libexec/basalt-idle`, `bin_t`) runs in the user unit
`basalt-idle.service`, in the user manager's domain (the person's own,
`unconfined_t`), as it ran before from the session's start-up script: it
reads the person's `~/.config/basalt/screen-lock.conf`
(`basalt_user_conf_t`) and the machine policy
`/etc/basalt/screen-lock.conf` (`etc_t`), and runs `basalt-lock` and
`swaymsg`. The daemon (`basalt_shell_t`, unconfined today) writes the
person's file, reads the policy, restarts the unit with `systemctl
--user`, and reads the unit's main process's `/proc/PID/cmdline` for the
times in effect. `basalt-shell idle` (`basalt_agent_mcp_t`) only asks the
daemon (`idle.state`); like every command of that client it writes to a
terminal or a pipe, not to a file in the home folder. A run of
`lab/lock/idle-vm.sh` in enforcing mode had no AVC denial.

## Date and time

Settings, Date and time adds one peer on the system bus and no new
domain. The daemon (`basalt_shell_t`) reads systemd-timedated
(`systemd_timedated_t`) and asks it for the person's changes;
`basalt_shell.te` states it with the reference policy's interface in an
optional block, `systemd_dbus_chat_timedated(basalt_shell_t)`. The daemon
is an unconfined domain today, so the rule states the intent and keeps
working once it is confined. The shell UI, Settings and the agent domains
never talk to timedated: they talk to the daemon.

What keeps agents from changing the system's time:

- timedated checks every change with polkit, which asks for an
  administrator's password on the shell UI's dialog; `basalt_agent_mcp_t`
  and the rest of the agent family have no system bus access of their
  own, so they cannot call timedated.
- On the daemon's socket every `datetime.*` operation is the shell UI's
  and Settings'; agents get none of them, and a change right after agent
  input is refused before timedated is asked.

## Who reads the activity log

The activity log (`$XDG_STATE_HOME/basalt-shell/audit.jsonl`) is the
person's. Every record names its kind (a proposal, a Wi-Fi join, a voice
turn, a screenshot), and the daemon decides per kind what a connection
reads of it (`internal/shell/activity.go`):

- the shell UI (`basalt_shell_ui_t`) reads every record as written, and
  only the shell UI receives records as events;
- an agent connection (`activity`, `state`; the MCP tool
  `activity_recent`) reads in full the records that name it: its own
  requests and refusals, and what became of its proposals (the person's
  decision, the gate's, the result). Every other record reaches it in its
  coarse form: the kind's fixed text and only data that carries no names
  (whether it worked, a kind of link, a count). So agents learn that the
  person joined a Wi-Fi network, answered a VPN password request, took a
  screenshot or typed in the command bar, never which network, which
  connection, which file or which words. Records written before kinds
  existed reach agents with no text and no data;
- agents never get the records' hashes, which would let them confirm a
  guessed name offline; `audit.verify` checks the chain in the daemon
  for anyone;
- in the same way `pending`, `proposal` and `wait` give an agent its own
  proposals in full and only the id, origin and status of the others (the
  command bar's and the voice's proposals carry the person's words);
- the reports of Settings' pages reach agents coarse too (`agentview.go`,
  a test seeds identifying values and fails if one comes through):
  `drivers.state` without PCI ids, slots, GPU names or the license text;
  `updates.state` with the counts, sizes and times, not the packages or
  the history; `channels.state` with Basalt's own channels and only how
  many sources the person added; `shortcuts.state` with which shortcuts
  have a key, not the keys; `keyboard.state` and the indicator with how
  many layouts and which one is active, not the layouts.

An agent is told apart by its actor, whose identity part comes from the
kernel (above, "Agent identity"): two agents in one domain that choose
the same label do not read each other's records. A new kind of record
needs a rule there; a unit test fails for a record written without one.
From a terminal the person reads the whole log in the file itself.

Some records are not shown to agents at all: the person's answers to a
network password request (asked, confirmed, declined). Their exact time
says when the person typed a VPN or Wi-Fi password, and agents have no use
for it: what agents may know of the network is in `network.status`
(whether a VPN is up). Agents read records without the log's sequence
numbers, so a hidden record leaves no gap that would date it. Launches
from the dock reach agents without the desktop action they used.

The same rule holds for the other state an agent may read
(`internal/shell/agentview.go`): push to talk gives agents whether it is
listening, never the words heard or the window they go to; the skill
grants their kind and expiry, never the folder, mail account or site; a
control session another agent holds, without the reason it gave the
person; the panel's kept monitor, the displays' problems and errors, the
dock's and the shortcuts' problems not at all; the system assistant's
proposals by id, kind and status, never the report (`assistant.show` is
the shell UI's). A unit test (`agentops_test.go`) calls every op the
daemon dispatches as an agent, with the person's network names, file
paths, words, window titles, mail, monitor serials and another agent's
requests in the state, and fails when one comes back or when an op it
does not know appears. Window titles in the window list (`desktop`,
`toplevels`) are readable by design: agents name windows by them.

## Bounds on what agents hold

Every connection that is not the shell UI's counts against the agents'
bounds (`internal/shell/limits.go`): at most 8 connections per agent and
32 in all; at most 4 requests running at once per connection, 16 per
agent and 64 in all, after which the daemon stops reading that
connection until one ends; a request line must arrive whole within 10
seconds of its first byte (a connection with nothing to say may stay
open), and the line's buffer grows as it arrives. With requests of at
most 1 MiB, all agents together hold at most about 96 MiB. The shell UI's
connections (its domain) draw on a separate reserve, so no number of
agent connections or requests keeps the UI from being served. Refused
connections are logged once a minute at most.

## Keys an agent's input may not press

A control session lets an agent use a virtual keyboard, and the
compositor forwards some key combinations to the shell. Those that start
what an agent may not do directly are refused as input, and the shell
UI's operations behind them are refused right after agent input (1.5
seconds), as a confirmation is:

| Binding | What it does | How it is covered |
|---|---|---|
| Print, Shift+Print, Alt+Print, Alt+Sys_Req and the person's own screenshot shortcuts | the screenshot tool | refused as input; `shot.begin` and `shot.finish` refused after agent input |
| Super+V (sway: press and release, niri: toggle) | opens the microphone | refused as input; `voice.press` refused after agent input |
| Super+Shift+Return, Super+Shift+BackSpace | types or drops the dictation | refused as input; the dictation's `decide` refused after agent input |
| Super+Shift+A | sends the waiting dictation to the assistant instead | refused as input; `voice.ask` refused after agent input and to any connection but the shell UI |
| Super+A | the command bar (its words are the person's) | refused as input; `ask` refused after agent input |
| Super+Shift+E | the power menu (log out, restart, power off) | refused as input; `execute` (the menu's actions) refused after agent input |
| Super+L | the lock screen | refused as input; while the screen is locked all agent input is refused, so the lock screen's password field never gets an agent's keys |
| Super+Space, Super+D | the launcher | `execute` (the launch) refused after agent input |
| Super+Comma | Settings, a program of its own | its window is Quickshell's (app id `org.quickshell`): agent input into it or onto it is refused, like a terminal's; its changes are refused right after agent input too |
| Super+S, Super+N, Super+B, Ctrl+Alt+Tab | quick settings, notifications, the panel | each change behind them refused after agent input (`execute`, the network, displays, keyboard, shortcuts, dock, panel, voice settings, models, drivers, updates, fallback, theme save and reload ops; the full list of the Settings program's writes and why a few are not refused is in `internal/shell/settingswrites_test.go`) |
| Super+Up, Down, Left, Right, H, Super+Alt+Space, a right click on a title bar | window states and the window menu | `execute` refused after agent input |
| Super+Alt+1 to 9 | the dock's items | `dock.activate`, `dock.launch` refused after agent input |
| Super and the keypad, Super+Ctrl and the letters | the window grid | `grid.key` refused after agent input |
| Super+Shift+Escape, Escape while listening | end a control session, cancel listening | allowed: they only take power away |
| Super+Return, Super+E | a terminal, the file manager (the compositor runs them) | a terminal is never given an agent's input (focus check); the file manager is an ordinary app in a control session |
| Super+Q, F, T, workspaces, focus and move keys, media keys, Super+Shift+Space | the compositor's own window, workspace, volume, brightness and layout keys | allowed in a control session, like the pointer |

A unit test keeps the refused keys and the shipped sway and niri
configurations in step.

## Settings, a program of its own

Settings runs as its own program (design.md, "Settings, a program of its
own") in `basalt_settings_t`, entered only by executing its launcher,
which pins what runs there as the UI's launcher does. Who can reach that
domain: the person's session (`unconfined_t`, `unconfined_run_to`), which
is how the user manager starts it for the shell and the launcher, and
nothing else; `sesearch -T -t basalt_settings_exec_t` shows only
`unconfined_t`. The module adds `neverallow` rules: no agent domain may
transition into, trace, connect to or run the launcher of
`basalt_settings_t`, and no domain of the voice and skill family may
become or trace it. Like the UI's domain it is `unconfined_domain` for
now: its type is its identity, the boundary is the daemon's role check.

The domain is not a sandbox. `basalt_settings_t` is an
`unconfined_domain`, like the UI's and the daemon's: as a process it can
do whatever the person can (read and write their files, talk to the
session bus, start programs). What is narrower is what the daemon lets
it do on the shell's socket: the daemon gives `basalt_settings_t` the
`settings` role, never `ui`. It cannot decide a proposal, answer a
choice, apply a system assistant proposal, decide at the approval gate
(the gate's deciders do not include it, and it is not given the gate's
socket) or answer the network's secret requests. Where a page needs one
of those, the person confirms on the shell UI's sheet and the shell UI
acts (`settings.confirm`). So the type is an identity at the daemon's
boundary: an agent cannot start a Settings process (it cannot enter the
domain at all), and Settings adds no one to who can answer a
confirmation. A copy of Settings' QML started directly with Quickshell
runs in the caller's domain and gets the agent role.

Planned, not done: a confined `basalt_settings_t`. Settings needs far
less than the person: Qt and Quickshell's files, its QML, the fonts and
icon themes, the Wayland socket and the GPU (Mesa and NVIDIA's libraries
and caches, as the greeter's policy lists them), the daemon's socket, the
session bus for the portals and the keyring it does not use today, and
read access to the person's theme and wallpaper files. It does not need
the rest of the home directory, the network, or to run programs (it asks
the daemon, which starts what Settings opens as services of the user
manager). The steps: drop `unconfined_domain(basalt_settings_t)`; give it
the Wayland, GPU and font interfaces of the greeter's module; a type for
its QML disk cache; run the Settings lab with every page open and the
keyboard, displays, network, Bluetooth, drivers, updates and voice
flows in enforcing mode; and add each needed rule with the page that
needs it, written down here.

Tests (lab VM, Fedora 44, enforcing, `lab/settings/vm.sh`):

| Test | Result |
|---|---|
| Settings opened from the shell, from a terminal and from its desktop entry | `basalt_settings_t`, role `settings`, in its own `app-basalt-org.basalt.Settings-*.service` |
| an `unconfined_t` process asks for the settings role | refused: domain `unconfined_t` |
| Settings' QML started directly with Quickshell | runs in `unconfined_t`, gets the agent role |
| `basalt-shell ctl settings.launch`, `settings.confirm` (`basalt_agent_mcp_t`) | refused |
| `sesearch`: agent domains executing the launcher, transitioning into or tracing `basalt_settings_t` | no rule |
| Settings open across `basalt-shell-ui restart` | the same process, back with the settings role |
| AVC denials for the shell's domains during the run | 0 |

## Limits

- This is a boundary against confined agents. Code running unconfined as
  the same user (`unconfined_t`) is outside SELinux's control: it can run
  the UI launcher, trace processes or send input through the kernel
  (uinput, with access to it). The one-UI rule makes a takeover visible
  (the running shell would have to go away first), it does not prevent
  it. Confined user roles (`staff_u`/`user_u`) and confined agent
  launchers (basalt-agent) are the way to shrink what runs unconfined.
- The daemon, the UI and Settings are `unconfined_domain` for now: their
  types identify them, they are not themselves confined (a confined
  Settings domain is planned, above).
- An agent CLI that is not confined can bypass the MCP server and talk to
  the socket directly; it is still only an agent there.
- The VPN import and the VPN plugins' dialogs leave the daemon's domain
  but run with the person's own privileges: a memory safety bug in a
  plugin's parser, reached through a hostile VPN file, runs code as the
  person, without the shell's identity at the gate. A dedicated, narrower
  domain for them is planned, not done: nmcli's import reads files the
  person picks anywhere (and the certificates a configuration names next
  to it), writes the certificates it copies into the home directory and
  talks to NetworkManager on the system bus; the dialogs use the session
  bus and the keyring, and some (OpenConnect's) open web pages to log in.
  Confining that needs a type for nmcli and each plugin's dialog and
  rules from NetworkManager's and the desktop's policy modules, tested
  against every plugin Basalt ships.
