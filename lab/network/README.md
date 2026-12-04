# Lab: network, VPN and the login screen's layout

The panel's network popover, the password dialog of the secret agent,
Settings, Network, and the login screen applying the display layout an
administrator kept, on a VM of their own: Fedora 44 Cloud with the shell
built from this tree, SELinux enforcing with the `basalt_agent_base`,
`basalt_shell` and `basalt_greeter` modules loaded. Its VPN endpoints and
Wi-Fi access point live in network namespaces inside the VM; nothing
reaches a real VPN or network. Nothing here is installed by a package.

| File | What |
|---|---|
| `run-net-vm.sh` | the VM: a copy of the cloud image, an overlay on it, cloud-init for the person `basalt` (wheel) and SSH, virtio-vga, no TPM device |
| `vm-prep.sh` | in the VM, once: sway, Quickshell, greetd with the Basalt login screen, gnome-keyring and its PAM module, NetworkManager with the OpenVPN plugin, WireGuard, hostapd, dnsmasq, mac80211_hwsim |
| `dev-install.sh` | in the VM: the shell from a build of this tree, at the packages' paths |
| `lab-up.sh`, `lab-down.sh` | in the VM: an OpenVPN server (user name and password), a WireGuard peer, a WPA2 access point on the second mac80211_hwsim radio with DHCP, and the connections `basalt-net-vpn-saved` (password in the keyring), `basalt-net-vpn-ask` (asked every time), `basalt-net-vpn-wrong` (a wrong password in the keyring) and `basalt-net-wg` |
| `run.sh greeter OUT` | the layout copy: a kept layout of two displays, the login, the copy written through pkexec and the helper, who may write it, the login screen applying it when the second monitor appears, the card's display focused, no SELinux denials |
| `run.sh network OUT` | the popover driven with the keyboard (wtype) and checked with nmcli: each VPN up and down, the dialog, the failure's reason, WireGuard, joining the Wi-Fi network, no password in any log, what agents may read and do |
| `run.sh security OUT` | after `network`: what agents read of the activity log (the MCP tool `activity_recent`), another local user's signals on the system bus (`bus-probe.py`, a raw socket), the SELinux domain of the VPN plugin's dialog and of `nmcli connection import`, an agent streaming bytes without a newline, the displays agents read |
| `run.sh recheck OUT` | after `network` (`TEST_BIN`: the userunit test binary, `go test -c ./internal/userunit`): systemd-run giving a program `$`, `${...}`, `$$`, `%`, spaces and a newline as they are, a VPN named with `$` (the dialog's arguments), a VPN file named with `$` and spaces imported, the voice key from an agent's control session (`mcp-agents.py control`), two agents with their own MCP servers reading each other's requests (`mcp-agents.py records`), 500 agent connections holding about 1 MiB each while the shell UI acts (`conn-flood.py`) |

The VM's second virtio-gpu head stays disconnected without a display
client that enables it, so the second monitor is sway's own headless
output (`create_output`, 2560x1080), in the login screen's sway and in
the session's: a monitor without an identity, named by its connector in
the layout.

## The run (2026-12-03)

```
PASS logged in, the shell's daemon runs
PASS the kept layout was copied for the login screen (daemon, pkexec, polkit, helper)
PASS the copy is root's, mode 644, labeled basalt_greeter_layout_t
PASS the person cannot write the copy directly
PASS pkexec refuses the helper outside an active local session
PASS the login screen applied the kept layout, the card's display has the focus
PASS no SELinux denials for basalt_greeter or basalt_shell domains
PASS VPN with its password in the keyring: up from the popover (no dialog)
PASS VPN down from the popover
PASS the password dialog opened, with the focus in its field
PASS VPN that asks for its password: up with the password typed in the shell's dialog
PASS the VPN password is in no log (journal, daemon log, activity log)
PASS VPN with a wrong password: down after the failure (reason in the screenshot)
PASS WireGuard up from the popover
PASS WireGuard down
PASS Wi-Fi: joined the lab's network with its password
PASS agents read a coarse status without names
PASS an agent cannot bring a VPN up
PASS an agent cannot read the full network state
```

A refused OpenVPN password: the plugin retries it by itself until
NetworkManager's connect timeout (60 seconds), so the reason
NetworkManager gives, and the popover shows, is that the server did not
answer in time, not that the login was refused.

Screenshots: `media/network/`.

## The security run (2026-12-04)

```
PASS another user's big endian, deeply nested and 17 MiB signals: the daemon kept its system bus connection
PASS after the probes the secret agent still asks for the VPN password
PASS VPN up with the password typed after the probes
PASS agents (MCP activity_recent, ctl activity) read the network records without names
PASS the person's log keeps the names and its chain verifies
PASS an agent streaming 64 MiB without a newline is cut off after 1123 KiB, RSS +2876 KiB
PASS agents read the displays (labels, modes) without make, model or serial
PASS no SELinux denials for the shell's domains during the run
```

Process domains seen while the VPN that asks every time came up, and
while a VPN file was imported from Settings, Network through the portal's
file chooser:

```
unconfined_u:unconfined_r:unconfined_t /usr/libexec/nm-openvpn-auth-dialog -u ... --external-ui-mode
unconfined_u:unconfined_r:unconfined_t /usr/bin/nmcli connection import type openvpn file /home/basalt/secfix-import.ovpn
unconfined_u:unconfined_r:basalt_shell_t /usr/bin/systemd-run --user ... --pipe ...  (the daemon's own child)
```

The import step drives GTK's file chooser with synthetic keys, which it
does not always take: in the recorded run the file was picked by hand
with the same keys, and the run printed FAIL for that step.

Not covered here: real Wi-Fi hardware, L2TP, 802.1X, and the person's
own VPN servers.

## The recheck run (2026-12-04)

On the branch merged with Settings as a program of its own, in a fresh
VM: `network` (all 15 checks pass), then `recheck`, then
`lab/settings/vm.sh` (30 checks pass, no AVC denials):

```
PASS systemd-run gives the program $, ${...}, $$, %, spaces and a newline as they are
  without --expand-environment=no: [a $HOME b][/run/user/1000][$][100% %h]
PASS VPN named 'basalt net $HOME vpn$$' up with the password typed in the shell's dialog
PASS the daemon's import command line imports '/home/basalt/lab vpn $HOME ${XDG_RUNTIME_DIR} $$.ovpn' as 'lab vpn $HOME ${XDG_RUNTIME_DIR} $$'
  the same import without --expand-environment=no: Error: failed to import '/home/basalt/lab vpn $HOME /run/user/1000 $.ovpn': No such file or directory
PASS the VPN dialog got the connection's name as it is
PASS the person granted the control session
PASS the agent's Super+V is refused: input refused: agents may not press the voice key (super+v)
PASS the microphone stays closed
PASS the voice key right after agent input does not open the microphone
PASS the activity log has the voice key refused right after agent input
  connections kept per agent, daemon RSS growth: {"kept": [0, 8, 8, 8, 8], "rss_kib": 69856}
PASS 500 agent connections with ~1 MiB each: the daemon kept 32 open, RSS +69856 KiB
PASS the shell UI was served during the flood (a window state, logged; IPC 0.38s)
PASS after the flood a new agent connects again
PASS agent A reads its own request through activity_recent
PASS agent A does not read the other agent's request (same label, another MCP server)
PASS agent A reads only the status of the other agent's proposal
PASS agent B reads its own request through activity_recent
PASS agent B does not read the other agent's request (same label, another MCP server)
PASS agent B reads only the status of the other agent's proposal
PASS no SELinux denials for the shell's domains during the recheck
```

The import from Settings, Network goes through GTK's file chooser,
which does not take the synthetic keys reliably (in an earlier run of
this pass the security run's import step, and the activity check that
looks for its record, failed for that reason; no name reached an agent).
The recheck then
runs the daemon's own import command line in the person's session, as
`network.go` builds it. The RSS growth includes garbage the collector
had not returned yet; the unit test (`TestAgentConnectionBounds`) reads
the heap in use: about 35 MiB for 32 held lines.
