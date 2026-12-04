# Lab: Settings as its own program

Settings (`basalt-settings`) runs as its own Quickshell program, in the
SELinux domain `basalt_settings_t`, only while its window is open
(docs/design.md, "Settings, a program of its own"). Nothing here is
installed by a package.

| File | What |
|---|---|
| `smoke.sh` | in the dev container, after `lab/keyboard/session.sh`: opened from the shell on a page, its daemon role, a second open (the same process goes to the new page), `basalt-settings PAGE`, the toggle that closes it, its process gone |
| `vm.sh` | as root in a lab VM with SELinux enforcing (the VM of `lab/network`: `run-net-vm.sh`, `vm-prep.sh`, `dev-install.sh`, the `basalt_agent_base` and `basalt_shell` modules loaded): every entry point, the domain, its own service of the user manager, one per display, closing the window ends it, Settings open across a restart of the shell, an agent's confirmed `settings.open`, what an unconfined process and an agent cannot do, `sesearch` on the policy, and the AVC denials of the run |

```sh
# dev container (as lab/keyboard/run.sh does), then:
podman exec NAME bash /src/lab/settings/smoke.sh
# lab VM:
bash vm.sh /root/settings-out
```

## The run (2026-12-04)

`smoke.sh`: 12 checks, all pass. `vm.sh` (Fedora 44, sway 1.11, virtio-vga
without a GPU, enforcing): 32 checks, all pass, 0 AVC denials for the
shell's domains.

The settings pages' own labs (`lab/keyboard`, `lab/displays`, `lab/dock`,
`lab/drivers`, `lab/network`) drive Settings in its own window: their `ui`
helper asks Settings' IPC (`basalt-settings ipc call settings focused`,
`driversView`) when the shell has no focused control. `lab/displays`
also closes Settings during the keep-or-revert countdown and checks that
the daemon reverts the change by itself.

Not covered here: applying a system assistant proposal or a model
download the approval gate asks about from Settings (the confirmation on
the shell's sheet): the VM has neither the assistant nor the gate; the
daemon's side is covered by `internal/shell/settingsapp_test.go`.
