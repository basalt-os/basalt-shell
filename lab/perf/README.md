# Lab: the shell UI's memory

Repeatable measurements for [docs/performance.md](../../docs/performance.md).

| File | What |
|---|---|
| `mem.py PID` | one line of a process's memory from `/proc` (RSS, PSS, anonymous, private dirty, GPU and shared memory mappings, the PSS of its forks); `--detail PID` groups the mappings by kind |
| `measure.sh` | inside a session, as the person: opens each surface through the shell's IPC, reads the shell UI's memory open and closed, every Settings page, Settings opened and closed 20 times, the lock screen (`LOCK_PASS`); one table on stdout, with the Settings program's own rows when it runs |
| `run.sh` | on a host with podman: the dev container's headless session (sway, Qt software rendering), one output, then a second one at 2560x1440 |
| `bisect.sh` | inside the dev container: what each always-on surface weighs (shell.qml without it, the UI restarted with the session's own environment) |

```sh
GO_ROOT=$HOME/sdk/go1.27.4 lab/perf/run.sh
STEPS="rest settings20 rest" lab/perf/measure.sh      # in a desktop session
LOCK_PASS=... STEPS="rest lock" lab/perf/measure.sh
```

Settle time between steps: `SETTLE` (default 3 seconds). Values are MiB;
compare runs of the same renderer, output sizes and uptime.
