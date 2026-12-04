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
| `agents.py pinned` | a plan that switches to workspace 2 and then arranges "the focused workspace": the sheet names workspace 2 and its 2 windows, and workspace 1's window does not move |
| `agents.py hidden` | a 20 step plan on a 1024x768 display: the list scrolls and says how many steps are below; Confirm takes no input until the list was scrolled to its end (Shift+Tab to the list, End), then the plan runs |
| `agents.py surfaces` | in a control session, with the launcher, the command bar, quick settings and the notification center open in turn: what sway reports as focused (the editor behind), and the agent's input refused while the panel holds the keyboard |
| `agents.py stop` | a running plan stopped with Super+Shift+Escape, and a plan stopped when the agent's MCP server process ends |
| `agents.py restart` | a request waiting on the sheet across `basalt-shell-ui restart`: shown again, then confirmed |
| `vm.sh SRC OUT` | as root in the VM: the lab's desktop entries for the person, every scenario above, and the AVC denials of the run |

The VM is the one of `lab/network` (`run-net-vm.sh`, `vm-prep.sh`,
`dev-install.sh`, the `basalt_agent_base` and `basalt_shell` modules
loaded), with `mousepad` installed and the person logged in on the login
screen.

```sh
# in the VM, as root, with the source tree at /root/src:
bash /root/src/lab/agent/vm.sh /root/src /root/agent-out
```

## The run (2026-12-04, third round)

Fedora 44, sway 1.11, Quickshell 0.2.1, virtio-vga without a GPU,
SELinux enforcing, the shell built from this tree: 44 checks, all pass.
The lab's window is a small GTK 4 program (`/usr/local/bin/lab-window`,
app id `lab-window`, desktop id `org.example.LabWindow`): a plan does not
launch terminals.

```
== plan
PASS a plan of 6 steps (3 launches, 3 placements) ran: applied
PASS one confirmation for the whole plan (sheets seen: 1)
PASS a result for each step: ['done', 'done', 'done', 'done', 'done', 'done']
PASS three windows, side by side on the grid (x [0, 642, 1284])
PASS the launched windows did not keep the keyboard: the person's editor has it (org.xfce.mousepad)
PASS a last step that focuses the launched window: applied lab-window
PASS a declined plan runs nothing (declined)
PASS a plan stops at the step that fails: failed ['failed', 'skipped', 'skipped'] (no window of org.example.NoWindow appeared)
PASS a plan with a control session, a step that changes nothing, a focus on a window it did not launch,
     a shell surface, a line break in a text, a reference to no launch is refused
PASS the activity log has a record per step
PASS activity_recent with limit 5: the 5 most recent records, newest first
== pinned
PASS the sheet names workspace 2 and its 2 windows: ['Arrange 2 windows of workspace 2 (lab-window, lab-window): columns']
PASS workspace 1's window did not move
== window
PASS an ambiguous desktop id lists the windows; window_set_state by the desktop id: applied
== hidden
PASS Confirm takes no input before the list was scrolled; the list takes the keyboard (Shift+Tab);
     confirmed once the last steps were shown: applied
== control
PASS the first key right after the grant; typing is cut when Settings opens mid-text; no input into Settings
== surfaces
  launcher open: sway reports focused: no window
PASS launcher, command bar, quick settings, notification center open: agent input refused; all closed: input again
== stop
PASS Super+Shift+Escape stops the running plan: stopped by the person
PASS the plan stops when the agent's connection ends
== restart
PASS the restarted shell shows the waiting request again, confirmed after the restart
== SELinux
PASS no AVC denials for the shell's and the agents' domains during the run
```

On sway 1.11 no window is marked focused in the tree while a panel of
the shell holds the keyboard, so the focus check already refused there;
the shell UI's own report (`surface`) covers compositors that keep
naming the app window. niri is not in this VM.

Screenshots: `media/agent/plan-sheet.png` (a plan with a launch, a grid
placement, a notification quoted apart and a step that closes a window),
`media/agent/plan-many-steps.png` (20 steps on a 1024x768 display: the
scroll bar, the steps below, Confirm not yet armed),
`media/agent/plan-running.png` (the banner with the step and Stop).

`lab/settings/vm.sh` in the same VM afterwards: 32 checks, all pass, 0
AVC denials. Quickshell had written no QML disk cache in the session
(only Qt's GPU pipeline cache, `~/.cache/quickshell`); the launchers turn
the QML disk cache off as defence in depth.

`basalt-shell-ui restart` starts the daemon again too, so a request
waiting on the sheet ends with it (the agent is told); the restart case
above is the shell UI's process alone ending, as a crash does.

Not covered in the VM: a confirmation asked by Settings across a restart
of the shell UI (`settings.confirm` needs the system assistant or the
approval gate, which the VM does not have); the daemon's side is covered
by `internal/shell/agentround_test.go` (`TestSettingsConfirmSurvivesUIRestart`,
`TestSettingsConfirmEndsWithConnection`).
