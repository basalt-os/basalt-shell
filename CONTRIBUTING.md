# Contributing to the Basalt shell

Thank you for helping. This repository is the desktop shell of
[Basalt OS](https://basalt-os.org); the distribution itself (packages,
installer, system assistant, agent confinement) lives in
[basalt-os/basalt-os](https://github.com/basalt-os/basalt-os).

Security problems: do not open an issue, follow [SECURITY.md](SECURITY.md).

## Before you start

- Bugs and small fixes: open a pull request directly, or an issue first if
  you are not sure it is a bug.
- New typed actions, new MCP tools, new dependencies, or changes to what
  needs confirmation, what is audited or what the SELinux policy allows:
  open an issue first to agree on the design. The shell's rules come
  first: agents ask through typed actions, the person confirms every
  change, every change is written to the activity log, and only the shell
  UI's SELinux domain can confirm ([docs/design.md](docs/design.md),
  [docs/selinux.md](docs/selinux.md)). Contributions keep these properties.
- Looks: every color, size, radius and duration comes from the design
  tokens (`internal/theme/tokens.go`); QML does not hard-code them.

## Development setup

You need Go (the version in `go.mod` or newer), make, and for the UI
Quickshell with Qt 6. The quickest way to see a change without installing
anything is a nested session from a Fedora container:

```sh
make build test
scripts/try-podman.sh sway     # or niri
```

`make test` runs `go vet` and the unit tests (a fake compositor adapter
stands in for sway and niri where a test needs one). For the SELinux module,
`scripts/build-selinux.sh` builds it in a Fedora container; it needs the
agent family's base module `basalt_agent_base` from
[basalt-os/basalt-os](https://github.com/basalt-os/basalt-os)
(`packages/basalt-agent/selinux`), checked out next to this repository or
named with `BASALT_AGENT_SELINUX=DIR`. `make rpm` builds the packages the
same way.

The `lab/` directory holds the scripts used to build a Basalt OS desktop VM
and to capture the screenshots in `media/`. They run on a lab host you
configure in a `.env` file (`lab/env.example`); nothing in them points at a
particular machine.

## Tests

Tests never touch the machine they run on. A developer's desktop often
runs this very shell, and a test that reached the real `systemctl`
started a real unit (and raised a password prompt); one that read the
installed voices or units passed in CI and failed on a computer with
Basalt installed. So:

- The code runs programs and finds them only through `internal/host`
  (`host.Command`, `host.CommandContext`, `host.LookPath`), and calls
  `host.CheckSocket` before dialing a Unix socket. Outside tests these are
  os/exec's functions. In a test binary a program runs only from the
  temporary directory (where a test writes its fakes, `t.TempDir`) or when
  it is a harmless tool (`sh`, `true`, `sleep`, `cat` and the like);
  anything else never starts (its error is `host.ErrRefused`, and a line
  on standard error names it), `LookPath` finds only fakes, and sockets
  outside the temporary directory (the system and session buses, sway,
  niri, the approval gate, greetd) are refused. `TestNoDirectExec` fails
  when code calls os/exec's `Command`, `CommandContext` or `LookPath`
  directly.
- A path of the machine the code reads (`/etc/basalt/...`, unit
  directories, `/sys`, `/proc/net/route`, `/usr/share/...`) is a package
  variable, and the tests point it at their own directory. The packages
  with many such reads do it once in `TestMain` (`internal/shell`,
  `internal/assistant`, `internal/mcp`); the session's sockets and
  `HOME` are replaced there too.
- A fake goes where the code looks for the real thing: a script in
  `t.TempDir()` named by the package's variable (`assistant.Systemctl`,
  `crashreport.RPM`), or on `PATH` (`t.Setenv("PATH", dir+":"+...)`).
- Times: compare with the clock read around the action (before and
  after), never with a second reading that may fall on the other side of
  midnight; set `TZ` and `LANG` in a test that depends on them.
- A test that runs against a real session on purpose is skipped unless
  asked (`BASALT_LIVE_SYSTEMD_RUN=1` in the lab VM) and calls
  `host.Live(t)`. `TestSystemRegistry` reads the machine's XKB registry
  only in CI or with `BASALT_TEST_SYSTEM_XKB=1`.

`make test` runs the suite with a fake `HOME`, no D-Bus session and no
session sockets, the way CI does.

## Pull requests

- Keep them focused; one topic per pull request.
- `make test` passes and `gofmt -l .` prints nothing. Add or update tests
  with the change.
- A change that a person sees comes with a screenshot (sway or niri) in the
  pull request.
- Code comments, documentation and commit messages in English.
- Do not commit secrets, real host names or addresses, not even in tests:
  use documentation addresses (192.0.2.0/24, `example.com`).
- Commit messages: a short summary line, then what changed and why.

By submitting a contribution you agree that it is licensed under the
Apache License, Version 2.0, this repository's license (see [LICENSE](LICENSE)
and [NOTICE](NOTICE)), as section 5 of that license provides. Artwork
contributions to `shell/wallpapers` are CC-BY-SA-4.0
([LICENSE-artwork](LICENSE-artwork)).

## Code of conduct

Be respectful and constructive. The OpenBasalt code of conduct
([CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)) applies to this repository.
