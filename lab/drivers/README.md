# Lab: Settings, Additional drivers

The page end to end on a Basalt OS desktop VM with Secure Boot on (OVMF
with the Microsoft keys, shim), a TPM, no NVIDIA GPU, and lab copies of
the driver repository. What it shows: each reason an install cannot work,
the testing channel turned on from the page, the Basalt kernel module CA
enrolled from the page and confirmed in MokManager, the license, the
install with its steps, the trial after the restart (without a GPU it
falls back, and the page says why), the rollback and the removal.

- `make-repos.sh DIR`: copies of basalt-nonfree-testing (read from
  obpkg.org, checked against the OpenBasalt release key) as scenarios:
  `full`, `missing` (no nvidia-driver, no basalt-nvidia), `nomodule` (no
  module for kernel 7.3.6), `newer` (the kmod-nvidia-open that follows
  7.3.4); their metadata is signed by a throwaway lab key made there.
  Serve DIR on the host (the VM reaches it at 10.0.2.2 on QEMU's user
  network).
- `scenario.sh` (root, in the VM): `trust KEYFILE` once, then a scenario:
  `unpublished-offer` (basalt-nonfree 404, basalt-nonfree-testing has the
  driver), `unpublished`, `unreachable`, `missing`, `nomodule`, `newer`,
  `testing-full`.
- `fake-gpu.sh install` (root, in the VM): a fake RTX 4060 Laptop GPU that
  only basalt-drivers-refresh.service sees.
- `wait-serial.py`: waits for MokManager's prompt on the serial log and
  presses a key in time (the firmware console is mirrored there).

Run, with the branch's shell and assistant installed over the packages:

1. The VM follows the stable channels with basalt-nonfree-release
   installed (from basalt-testing). For each scenario: `scenario.sh NAME`,
   then Settings, Additional drivers (or Check again): the reason, what
   the person can do, no Install button.
2. `unpublished-offer`: Turn on preview builds of the drivers, the sheet,
   the administrator's password: the page now offers the install.
3. Step 1: Get the number, I wrote the number down, Continue, the
   password; Restart now; on the blue screen: a key, Enroll MOK,
   Continue, Yes, the number, Reboot. After the start the step says Done.
4. Accept the license, Install, the password; the steps; Restart to
   finish. After the start the notification and the page say why the
   trial fell back (no GPU); Roll back to the snapshot, the password,
   Restart to finish: the driver is gone. Install again, restart, Remove
   the driver.

Check afterwards, as root: `basalt drivers`, `basalt-nvidia status`,
`mokutil --list-enrolled`, `basalt audit 30`, `ausearch -m AVC -ts boot`.
Screens of a run: media/drivers/.
