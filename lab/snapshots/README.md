# Lab: Settings, Snapshots

Two runs: the page in a headless session with a stand-in system
assistant (no VM), and the page on a real Basalt system in a VM, where
the snapshots, sizes, the rollback and its undo are real.

## Without a VM: `page-run.sh`

`lab/snapshots/page-run.sh [OUTDIR]` (podman and the dev image; no
network) builds this checkout in the dev container, starts a headless
session and runs `page.sh` there. A stand-in `basalt` answers the page
report of each scenario and stores proposals; a stand-in `systemctl`
plays the report and apply units. The page is driven by keyboard only
(wtype), checked by what it shows (`basalt-settings ipc call settings
snapshotsView`) and which control holds the keyboard, and captured with
grim:

- every state: the list, quotas off, a transaction running, a rollback
  waiting for the restart, started from the boot menu, no btrfs, no
  snapper, an assistant older than the page;
- an agent reads counts, dates and the total size only, and cannot store
  a delete;
- details (the packages, then the files on request, through the
  assistant's units), take a snapshot, delete a pair, clean up with the
  preview's list, roll back, Restart now opening the power menu's
  restart confirmation, a change declined on the shell's sheet.

52 checks. Captures in OUTDIR.

## On a real system: `vm-page.sh`

A VM laid out like a daily Basalt machine, SELinux enforcing:
`vm-layout.ks` installs Fedora 44 with UEFI, /boot/efi on vfat, /boot on
its own ext4 partition (kernels stay outside the snapshots), root and data
subvolumes on btrfs (/var/log, /var/cache, /var/tmp, /var/lib/containers,
/srv), /home on a LUKS2 ext4 volume opened by a key file listed in the
root's crypttab, and only the release repository (so a kernel update can be
installed later, one at a time). Replace `@PASSWORD@` and
`@SSH_PUBLIC_KEY@`, put it on a volume labelled OEMDRV next to the netinstall
image, and boot the installer. Then:

- the Basalt repositories (basalt, basalt-testing) and their key;
- `basalt-snapshots-setup` (it removes `rootflags=subvol` and makes the root
  subvolume the default), the assistant and this shell from the branches
  under test, `basalt-desktop`, wtype, grim, jq; snapper-cleanup.timer on,
  Basalt's template (NUMBER_LIMIT 20, NUMBER_LIMIT_IMPORTANT 5), quotas off;
- greetd's `initial_session` starting `basalt-session sway` for the person
  (in `/etc/basalt/greetd.toml`).

Then, as the person, inside the VM (an administrator; `PASS_FILE` holds
their password, typed into the shell's polkit dialog):

```
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh list OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh create OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh delete OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh cleanup OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh rollback OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh restart OUT     # the VM restarts
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh undo OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh restart OUT     # the VM restarts
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh rollback-decline OUT
PASS_FILE=~/.lab-pass lab/snapshots/vm-page.sh measure OUT
```

The rollback phase also checks that dnf refuses a package change while
the rollback waits for the restart; measure checks the free space and
Measure space (quotas off).

The snapshot start from the boot menu, on the real GRUB configuration: as
root, take a snapshot, then `grub2-reboot "basalt-snapshots>basalt-snapshot-N"`
and restart (the next start only). In that start, `vm-page.sh readonly OUT`
(the page says where you are) and `vm-page.sh keep OUT` (the shell's sheet,
polkit, basalt-snapshot-keep.service); a plain restart without keeping
returns to the system as it was.

Kernel checks (root, from a terminal of the VM): with a snapshot taken
before a kernel update, `basalt snapshots propose rollback N` names the
older kernel and the system starts with it; after `dnf remove` of that
kernel the same request is refused, a rollback stored before the removal
fails at its apply with nothing changed, and `basalt-rollback --yes N` is
refused too. basalt-os `scripts/lab/snapshots-keep-test.sh` checks
snapper's number cleanup past the limit.

Kernel updates while a rollback waits (root): after applying a rollback,
`dnf upgrade kernel` and the update proposals of Settings, Updates are
refused, and PackageKit (`pkcon get-updates`) stops with the same reason;
`dnf --disableplugin=actions upgrade kernel` then makes the new kernel the
default entry, and at the restart basalt-boot-entry-check.service makes
the newest kernel the rolled-back root has modules for the default again
(a notice on the page). Without the fix this restart stops in emergency
mode (/boot/efi and the encrypted /home cannot be mounted).

Relabel across policies: take a snapshot, install container-selinux, put
many files in /var/lib/containers; the rollback names only the data volumes
whose file contexts differ, and the next start relabels them (the time is
in /var/log/basalt/snapshots.log) and removes the unit.

Prepared updates: `dnf install --offline PACKAGE` (no restart) stops a
rollback; a snapshot taken with one prepared rolls back without it.

Check as root after each restart: `findmnt -no SOURCE /` (the snapshot
the system runs from), `rpm -q` of the package the rollback removed or
brought back, and `journalctl -o cat _TRANSPORT=audit --since START |
grep -c 'avc:  denied'` (the journal lives in /var, which a rollback
does not touch).

Each phase opens Settings fresh. The rollback phase rolls back over the
newest software change; make a small one first (`dnf install tree`) so
the desktop itself is not what the rollback removes.
