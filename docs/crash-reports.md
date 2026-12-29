# Problem reports

When a part of the desktop crashes, the shell tells the person at once
(or at the next login, when the compositor itself went down and took the
session with it), shows the exact text a report would carry, and lets
them open a prefilled public issue. There is no Basalt server and no
account kept by Basalt: a report is a GitHub issue the person sends from
their own browser, or a text file that stays on the computer.

## What is noticed

The daemon looks at the journal 10 seconds after the session starts and
every 2 minutes after, for crashes since its last look, of Basalt's own
desktop parts:

| Part | How it is recognised |
|---|---|
| the compositor (sway or SwayFX, niri) | the person's process `sway` or `niri` |
| the shell UI | Quickshell in `basalt-shell-ui.service` |
| Settings | Quickshell in its `app-basalt-org.basalt.Settings-*` unit |
| the shell daemon | `basalt-shelld` |
| the voice service | `basalt-voiced` |
| the login screen | sway or Quickshell of the login screen's account (greetd) |

Sources, all readable by an administrator without root:

- systemd-coredump's journal entries: the stack trace text it already
  wrote, the signal, the time and the package (`journalctl` is asked for
  these fields only, never for the command line, the environment, the
  open files or the memory maps of the process);
- the kernel's `segfault at` lines, for a system without systemd-coredump;
- the shell's user units killed by a crash signal.

No core file is ever read or uploaded.

Crashes with the same signature (the part, the signal and the top five
frames) are one problem: three identical crashes are one notice with a
count. A crash of the shell UI or Settings within a minute after a
compositor crash is its consequence (they lose their display), counted
on the compositor's report and not reported on its own.

## What the person sees

One notice per problem, "The desktop stopped unexpectedly at HH:MM",
with Review. The sheet says that reports are public, shows the whole
text in a box the person can read and select, and offers:

- Report: the text is saved, copied to the clipboard, and the browser
  opens a new issue of the right repository with the title and the text
  filled in (basalt-os/basalt-os for the compositor, which Basalt OS
  packages; basalt-os/basalt-shell for the shell's parts). A text too long
  for a link (about 8000 bytes) is cut at a line, says so, and the full
  text is on the clipboard to paste. The person can paste the issue's
  link back into the sheet.
- Save only: kept in `~/.local/state/basalt/reports`, not offered again.
- Not now: offered once more, in a later session; then not again.
- Never for this problem: this signature is never offered again.

A problem already reported is not offered again: its next notice says it
was reported, with the link the person pasted, or else the date.
Settings, About, Problem reports turns the notice off (crashes while it
is off are not offered later either).

## What a report carries

Component and package versions (rpm), the kernel, the compositor, the GPU
drivers' names and versions (no model), the number of outputs and their
scales (no make, model or serial), the stack trace of the crashing
thread at symbol level, the signal, the times, and the last few log lines
of that component: only lines of known shapes (QML warnings with their
source location, Qt's platform messages, the daemon's lines about the
compositor), the rest left out and counted.

Never: the host name, the account name, home paths (written as `~`), file
names, window titles, the names of apps that were open, network names,
addresses, command lines of other programs, the environment. Every line,
the trace included, goes through one sanitising function
(`internal/crashreport/sanitize.go`): paths under a home, `/tmp` and
removable media, the account and host names, IPv4 and IPv6 addresses,
MAC addresses, e-mail addresses, URLs, and strings shaped like secrets
(service tokens, JSON web tokens, `password=` and similar pairs, long
hexadecimal or base64 strings).

## When the desktop stops answering

A compositor that stops answering does not crash: there is no core dump
and nothing to report above. Three logs in the journal describe it
instead; none needs root for the person's own session.

The compositor's own messages (sway's and wlroots', or niri's), which
`basalt-session` sends to the journal for a desktop session:

```sh
journalctl -b -t basalt-compositor
journalctl -b -1 -t basalt-compositor   # the previous start
```

sway logs its errors only by default. For more, set
`BASALT_COMPOSITOR_LOG` in the session's environment, or write one word
to `~/.config/basalt-shell/compositor-log`, then log out and in again:
`verbose` (sway `-V`), `debug` (sway `-d`, or `RUST_LOG=debug` for
niri), `off` (nothing is kept), `default`. Both `verbose` and `debug`
log each configuration line and IPC command the compositor runs,
including the command lines of the programs it starts: they are for
chasing one problem, not for daily use. At the default level sway logs
only errors (renderer setup, a failed output change). Programs the compositor starts
itself (its key bindings, such as the terminal) write under the same
identifier; apps opened from the launcher have units of their own.

The idle lock's screen-off and screen-on, two lines each: the power of
every output before and after, how long it took, and how many repeated
"power on" requests were needed:

```sh
journalctl -b -t basalt-idle
```

The daemon's record of a compositor that stopped answering, written once
before the daemon exits (after three failed connections to the
compositor's socket, 2 seconds apart):

```sh
journalctl -b --user -u basalt-shelld -g 'hang record'
```

It says either "compositor process is alive but does not answer" or
"compositor process is gone", with the compositor's PID (the peer of its
socket, or the PID in the socket's name), whether the socket file exists
and the connection error, each thread's state and context switch counts
read twice 500 ms apart (counts that move: a busy thread; counts that
stay: a blocked one), each thread's kernel wait channel when the kernel
shows it (it does not for a compositor with file capabilities, such as
SwayFX with cap_sys_nice: the record then says so), the idle lock's last
screen-off or screen-on and the outputs' power then, and the seconds
since the last unlock. It is read from `/proc` without privileges and
never signals the compositor.

## Agents

Agents cannot read reports, list problems, send a report or turn the
notice off: every `crash.*` operation is the person's (the shell UI or
Settings), each answer is refused right after agent input (a synthetic
click on Report does nothing), the shell is modal while the sheet is up,
and the activity records of the person's answers are hidden from agents.

## Files

- `~/.local/state/basalt/reports/state.json`: what was looked at, each
  problem's occurrences and the person's answer, mode 0600.
- `~/.local/state/basalt/reports/crash-DATE-SIGNATURE.txt`: saved reports.

## Lab

- `lab/crash-notice/check.sh`: three crashes of a test component on a lab
  host give one notice, the sheet's text, and Save only keeps that text.
- `lab/effects-stress/`: the SwayFX blur stress that found the crash this
  feature was first built for.
