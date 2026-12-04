# Lab: agents driving the desktop through MCP

An agent (a real `basalt-shell mcp` server, driven by `agents.py`) and the
person answering on the shell's sheet with the keyboard (`wtype`), in a
desktop session of a lab VM with SELinux enforcing. Nothing here is
installed by a package.

| File | What |
|---|---|
| `agents.py plan` | a plan of three launches and three grid placements (`$N` names the launched window) with one confirmation; a declined plan runs nothing; a plan whose launch opens no window stops there (failed, skipped, skipped); plans holding a control session or a reference to no launch are refused before the sheet; the activity log's step records; `activity_recent` with `limit` |
| `agents.py window` | `window_set_state` by the desktop id an app was launched with (`org.example.LabWindow`, windows with the app id `lab-window`, as Google Chrome's are `google-chrome`): ambiguous with three windows (the error lists them), then applied with one |
| `agents.py control` | the first key of a control session right after the person grants it (no pause for the sheet to close); typing into an editor; a long text while Settings opens in the middle of it: the typing stops, and no input reaches Settings |
| `agents.py restart` | a request waiting on the sheet across `basalt-shell-ui restart`: shown again, then confirmed |
| `qmlcache.sh [N]` | as the person: the shell UI's start (its process ended, its unit starts it again) with and without Qt's QML disk cache, N times each |
| `vm.sh SRC OUT` | as root in the VM: the lab's desktop entries for the person, every scenario above, and the AVC denials of the run |

The VM is the one of `lab/network` (`run-net-vm.sh`, `vm-prep.sh`,
`dev-install.sh`, the `basalt_agent_base` and `basalt_shell` modules
loaded), with `mousepad` installed and the person logged in on the login
screen.

```sh
# in the VM, as root, with the source tree at /root/src:
bash /root/src/lab/agent/vm.sh /root/src /root/agent-out
```

## The run (2026-12-04)

Fedora 44, sway 1.11, Quickshell 0.2.1, virtio-vga without a GPU,
SELinux enforcing, the shell built from this tree:

```
PASS SELinux enforcing
== plan
PASS a plan of 6 steps (3 launches, 3 placements) ran: applied
PASS one confirmation for the whole plan (sheets seen: 1)
PASS a result for each step: ['done', 'done', 'done', 'done', 'done', 'done']
PASS three windows, side by side on the grid (x [0, 642, 1284])
PASS a declined plan runs nothing (declined)
PASS a plan stops at the step that fails: failed ['failed', 'skipped', 'skipped'] (the window of org.example.NoWindow did not appear in time)
PASS a plan with a control session is refused
PASS a plan with a reference to no launch is refused
PASS the activity log has a record per step (9 plan.step records)
PASS activity_recent with limit 5: the 5 most recent records, newest first
== window
PASS an ambiguous desktop id lists the windows: 3 windows match "org.example.LabWindow": lab-window (id 19), lab-window (id 20), lab-window (id 21); give the window id
PASS window_set_state by the desktop id (window app id lab-window): applied ['Maximize lab-window (id 19)']
== control
PASS the person granted the control session
PASS the first key right after the grant: Press ctrl+End
PASS typing into the editor
PASS typing is cut when Settings opens mid-text: typing stopped after 80 of 390 characters: Settings is opening; try again in a moment
PASS no input into Settings: input refused: Settings opened
== restart
PASS the request is on the sheet
PASS the shell UI's process ended, its unit started it again
PASS the restarted shell shows the waiting request again
PASS confirmed after the restart
== SELinux
PASS no AVC denials for the shell's and the agents' domains during the run
```

`lab/settings/vm.sh` in the same VM afterwards: 32 checks, all pass, 0
AVC denials. `qmlcache.sh 3`: 2751, 2887, 2759 ms with the cache, 2641,
2765, 2735 ms without (the unit's 1 s restart delay included); Quickshell
had written no QML disk cache (only Qt's GPU pipeline cache), and the
launchers now turn it off. The plan's sheet: `media/agent/plan-sheet.png`.

`basalt-shell-ui restart` starts the daemon again too, so a request
waiting on the sheet ends with it (the agent is told); the restart case
above is the shell UI's process alone ending, as a crash does.

Not covered in the VM: a confirmation asked by Settings across a restart
of the shell UI (`settings.confirm` needs the system assistant or the
approval gate, which the VM does not have); the daemon's side is covered
by `internal/shell/agentround_test.go` (`TestSettingsConfirmSurvivesUIRestart`,
`TestSettingsConfirmEndsWithConnection`).
