# Lab: the lock screen

The shell's lock screen, headless, in a container: no VM, no GPU, no
network. Nothing here is installed by a package.

| File | What |
|---|---|
| `run.sh` | on the host: starts the dev container (Fedora's sway, swaylock, Quickshell, PAM, wtype, grim), runs the three scripts below, removes the container |
| `prep.sh` | in the container, as root: the lab person's password (`basalt-lab-pass`) and the `basalt-lock` PAM service |
| `../keyboard/session.sh` | in the container: builds and installs this checkout, starts `basalt-session headless` |
| `idle-vm.sh` | in a lab VM, as root: the screen lock times (below) |
| `drive.sh` | in the container: a second output, `basalt-lock`, the keys, a check after each step and the screenshots |

```sh
lab/lock/run.sh build/lock
LANG=pt_BR.UTF-8 lab/lock/run.sh build/lock-pt
```

What it checks: the lock is confirmed by the compositor before
`basalt-lock` returns, the password field has the keyboard at once (on
the output that had the focus; keys typed on the other output reach it),
`ipc call lock unlock` does not exist, a wrong password keeps the session
locked (real PAM: pam_unix through unix_chkpwd), Escape, Caps Lock
(guessed from the typed letters: the host's LEDs are hidden), the hint
after three wrong passwords, the screenshot tool and an agent's
screenshot refused while locked, the right password unlocks; a terminal
behind the lock that records every key it gets (none of the typed text
may reach it); the shell UI killed while locked (the restarted shell UI
takes the lock over, keys typed while it was gone reach nothing, wrong
and right passwords), killed twice within a minute (swaylock takes the
lock over, the right password unlocks it, the shell UI comes back);
`basalt-lock` without a shell UI (the swaylock fallback). In the container swaylock cannot load the
wallpaper (its image loader's sandbox needs namespaces), so it shows the
theme's color there.

The screen lock times (Settings, Screen lock) need a VM: `idle-vm.sh`,
as root in a lab VM with SELinux enforcing and this checkout's packages
(see below), with a desktop session of the person on sway. It checks the
user unit `basalt-idle.service` and `basalt-shell idle` against the
running swayidle, an agent's `idle.set` refused, a lock after one minute
and not before, the unit stopped with systemctl and then driven into the
failed state (swayidle killed by the unit's main PID until the start
limit) coming back by itself through the daemon and locking again, Never (no idle lock, the lock before sleep kept), the
screen turned off after one minute and turned on again when swayidle is
stopped while it is off, the machine policy (`/etc/basalt/screen-lock.conf`)
bringing a saved time down and the unit's script applying it, and no AVC
denial. It waits for the person to unlock three times. Steps for the person:
in Settings, Screen lock, each choice applies at once (the "In effect"
line and `basalt-shell idle` follow); with a policy the longer choices
cannot be chosen; and `systemctl suspend` locks first even with Never
(`journalctl -b -1 | grep -E 'basalt-lock|suspend entry'`).

```sh
lab/lock/idle-vm.sh basalt
```

What needs a VM (logind, idle, sleep, SELinux, niri, the keyboard LED):
lock with `loginctl lock-session`, an idle lock through swayidle, the lock
before suspend (`journalctl -t basalt-lock` shows it before the kernel's
"suspend entry"), Caps Lock from the LED, the same steps on niri, and
`ausearch -m AVC` empty. The lab VMs of `lab/updates/` (an overlay on an
installed desktop disk) serve for that, with the RPMs of this checkout
(`scripts/build-rpm.sh`) installed over the published ones.
