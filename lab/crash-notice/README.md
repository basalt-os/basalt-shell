# Lab: the crash notice

`check.sh` runs on a Fedora host with systemd-coredump (a lab machine or a
VM, not a desktop in use), as an administrator (a member of wheel, who
reads the system journal):

1. builds the daemon of this checkout;
2. starts a test component three times (a copy of `sleep` named
   `basalt-voiced`, so the daemon takes it for the voice service) and kills
   it with SIGSEGV each time: systemd-coredump writes three journal entries
   with their stack traces;
3. starts the daemon with the fake compositor, its own socket and state
   directory, the notice forced on (`BASALT_SHELL_CRASH_NOTICE=1`) and the
   last look set to the check's start (older crashes of the account are
   not part of it);
4. connects as the shell UI and waits for the notice;
5. asks for the problem list and the sheet's text, checks that it is one
   report counted three times, without the host name, the account name or
   the home directory, and prints the text;
6. answers "Save only" and checks the saved copy.

```sh
lab/crash-notice/check.sh [OUTDIR]     # default: build/crash-notice
GO=/path/to/go lab/crash-notice/check.sh
```

The killed copies leave three small core files in systemd-coredump's
store (`coredumpctl list basalt-voiced`); systemd-coredump removes them
with its own limits. The daemon is stopped by its process id at the end.
