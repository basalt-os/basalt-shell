package shell

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/audit"
	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/host"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/netman"
	"github.com/basalt-os/basalt-shell/internal/userunit"
)

// The network: the panel's network item and its popover, quick settings'
// network tile, and Settings, Network. The daemon follows NetworkManager
// over D-Bus (internal/netman) and sends the state to the shell UI as the
// "network" event; it is also NetworkManager's secret agent for the
// session, asking the person in a dialog of the shell UI for a password
// or a one time code NetworkManager does not hold.
//
// Who may do what:
//
//   - The shell UI (the person) does everything below. Each change is
//     audited, never with a password or a code.
//   - Agents read only a coarse status (network.status: online or not,
//     over what kind of link, whether a VPN is up): no names, networks,
//     addresses or settings. They cannot connect, disconnect, join
//     networks, import or forget connections, see a secret request or
//     answer one; there are no typed actions or MCP tools for them.
//
// Secrets never leave this path: NetworkManager -> agent -> "network-
// secrets" event (UI connections only; field names and labels, never a
// saved value) -> the person types -> network.secrets.answer (UI only)
// -> NetworkManager. They are not logged and not kept.

// netState is the daemon's network side.
type netState struct {
	once    sync.Once
	mon     *netman.Monitor
	keyring netman.Keyring

	mu      sync.Mutex
	prompts map[string]*netPrompt
	// newWifi: connections added when joining a new network; one that
	// fails before it ever connected is removed again, so a refused
	// password leaves nothing behind that retries by itself.
	newWifi map[string]time.Time
	// rfkillDev and rfkillDir are the radios' switch and state (tests
	// replace them).
	rfkillDev string
	rfkillDir string
}

type netPrompt struct {
	p  netman.Prompt
	ch chan netman.Answer
}

// rfkillDevPath and rfkillSysDir are the kernel's radio switches (tests
// point them at a directory of their own: a test must never turn the
// machine's Wi-Fi off).
var (
	rfkillDevPath = "/dev/rfkill"
	rfkillSysDir  = "/sys/class/rfkill"
)

func (c *Core) netInit() *netState {
	c.net.once.Do(func() {
		c.net.mon = netman.NewMonitor()
		c.net.prompts = map[string]*netPrompt{}
		c.net.newWifi = map[string]time.Time{}
		c.net.keyring = &netman.SecretService{}
		c.net.rfkillDev = rfkillDevPath
		c.net.rfkillDir = rfkillSysDir
	})
	return &c.net
}

// WatchNetwork follows NetworkManager and, in a session with a person,
// registers the secret agent. It returns when ctx ends.
func (c *Core) WatchNetwork(ctx context.Context, agent bool) {
	n := c.netInit()
	n.mon.OnChange = func(st netman.State) {
		c.forgetFailedWifi(ctx, st)
		c.Broadcast("network", c.networkView(st))
	}
	if agent {
		a := &netman.Agent{Keyring: n.keyring, Prompter: netPrompter{c}, Run: netman.RunDialog, Failed: n.mon.Fail}
		n.mon.OnBus = func(ctx context.Context, bus *dbus.Conn) {
			rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if err := a.Register(rctx, bus); err != nil {
				log.Printf("network: the secret agent could not register: %v", err)
				return
			}
			log.Printf("network: secret agent registered")
		}
	}
	n.mon.Run(ctx)
}

// NetworkView is the network event and network.state: NetworkManager's
// state, airplane mode and whether the network settings application is
// there.
type NetworkView struct {
	netman.State
	Airplane          bool   `json:"airplane"`
	AirplaneAvailable bool   `json:"airplane_available"`
	Editor            string `json:"editor"`
}

func (c *Core) networkView(st netman.State) NetworkView {
	v := NetworkView{State: st}
	if st.Wired == nil {
		v.Wired = []netman.Wired{}
	}
	if st.VPN == nil {
		v.VPN = []netman.Conn{}
	}
	if st.Conns == nil {
		v.Conns = []netman.Conn{}
	}
	v.AirplaneAvailable, v.Airplane = c.airplane()
	v.Editor, _ = c.networkEditor("")
	return v
}

// NetworkState is the shell UI's view.
func (c *Core) NetworkState() NetworkView {
	return c.networkView(c.netInit().mon.State())
}

// NetworkStatus is the coarse view agents may read.
func (c *Core) NetworkStatus() netman.Status {
	return c.netInit().mon.State().Status()
}

func (c *Core) netBus() (*dbus.Conn, netman.State, error) {
	n := c.netInit()
	bus := n.mon.Bus()
	if bus == nil {
		return nil, netman.State{}, errors.New(i18n.G("NetworkManager does not answer."))
	}
	st, err := netman.Snapshot(context.Background(), bus)
	if err != nil {
		return nil, st, errors.New(i18n.G("NetworkManager does not answer."))
	}
	return bus, st, nil
}

// connName is a connection's name and kind for the activity log.
func connName(st netman.State, uuid string) map[string]any {
	if c, ok := st.Find(uuid); ok {
		return map[string]any{"connection": c.Name, "kind": c.Kind}
	}
	return map[string]any{"connection": uuid}
}

func (c *Core) netAudit(kind audit.Kind, what string, data map[string]any, err error) {
	data["ok"] = err == nil
	_, _ = c.Audit.Append(kind, "ui", "ui", what, data)
}

// NetworkConnect brings a saved connection up.
func (c *Core) NetworkConnect(ctx context.Context, uuid string) (NetworkView, error) {
	bus, st, err := c.netBus()
	if err != nil {
		return NetworkView{}, err
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	active, err := netman.Activate(actx, bus, st, uuid)
	c.netAudit(actNetConnection, "network.connect", connName(st, uuid), err)
	if err != nil {
		if errors.Is(err, netman.ErrNotFound) {
			return NetworkView{}, errors.New(i18n.G("That connection is not there any more."))
		}
		return NetworkView{}, err
	}
	c.net.mon.Started(uuid, active)
	return c.NetworkState(), nil
}

// NetworkDisconnect takes a connection down.
func (c *Core) NetworkDisconnect(ctx context.Context, uuid string) (NetworkView, error) {
	bus, st, err := c.netBus()
	if err != nil {
		return NetworkView{}, err
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = netman.Deactivate(actx, bus, st, uuid)
	c.netAudit(actNetConnection, "network.disconnect", connName(st, uuid), err)
	if err != nil {
		return NetworkView{}, errors.New(i18n.G("Could not disconnect: %s", err.Error()))
	}
	c.net.mon.Clear(uuid)
	c.net.mon.Refresh()
	return c.NetworkState(), nil
}

// NetworkForget forgets a saved connection.
func (c *Core) NetworkForget(ctx context.Context, uuid string) (NetworkView, error) {
	bus, st, err := c.netBus()
	if err != nil {
		return NetworkView{}, err
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = netman.Delete(actx, bus, st, uuid)
	c.netAudit(actNetConnection, "network.forget", connName(st, uuid), err)
	if err != nil {
		return NetworkView{}, errors.New(i18n.G("Could not forget the connection: %s", err.Error()))
	}
	if kr := c.net.keyring; kr != nil {
		kctx, kcancel := context.WithTimeout(context.Background(), 20*time.Second)
		_ = kr.Delete(kctx, uuid)
		kcancel()
	}
	c.net.mon.Refresh()
	return c.NetworkState(), nil
}

// NetworkAutoconnect turns a connection's automatic connection on or off.
func (c *Core) NetworkAutoconnect(ctx context.Context, uuid string, on bool) (NetworkView, error) {
	bus, st, err := c.netBus()
	if err != nil {
		return NetworkView{}, err
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = netman.SetAutoconnect(actx, bus, st, uuid, on)
	data := connName(st, uuid)
	data["on"] = on
	c.netAudit(actNetConnection, "network.autoconnect", data, err)
	if err != nil {
		return NetworkView{}, errors.New(i18n.G("Could not change the connection: %s", err.Error()))
	}
	c.net.mon.Refresh()
	return c.NetworkState(), nil
}

// WifiRadio turns Wi-Fi on or off.
func (c *Core) WifiRadio(ctx context.Context, on bool) (NetworkView, error) {
	bus, _, err := c.netBus()
	if err != nil {
		return NetworkView{}, err
	}
	actx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = netman.SetWifi(actx, bus, on)
	c.netAudit(actNetWifiRadio, "wifi.radio", map[string]any{"on": on}, err)
	if err != nil && on {
		return NetworkView{}, errors.New(i18n.G("Could not turn Wi-Fi on: %s", err.Error()))
	}
	if err != nil {
		return NetworkView{}, errors.New(i18n.G("Could not turn Wi-Fi off: %s", err.Error()))
	}
	c.net.mon.Refresh()
	return c.NetworkState(), nil
}

// WifiScan asks the Wi-Fi device to look for networks again.
func (c *Core) WifiScan(ctx context.Context) error {
	bus, st, err := c.netBus()
	if err != nil {
		return err
	}
	actx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err = netman.RequestScan(actx, bus, st)
	if err == nil {
		// Results arrive over a few seconds: read again then.
		time.AfterFunc(4*time.Second, c.net.mon.Refresh)
	}
	return err
}

// WifiConnect joins a network in range.
func (c *Core) WifiConnect(ctx context.Context, ssid, password string) (NetworkView, error) {
	if !validSSID(ssid) {
		return NetworkView{}, errors.New(i18n.G("That is not a network name."))
	}
	bus, st, err := c.netBus()
	if err != nil {
		return NetworkView{}, err
	}
	actx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	uuid, active, isNew, err := netman.ConnectWifi(actx, bus, st, ssid, password)
	c.netAudit(actNetWifiJoin, "wifi.connect", map[string]any{"ssid": ssid, "new": isNew}, err)
	if err != nil {
		return NetworkView{}, err
	}
	if isNew && uuid != "" {
		c.net.mu.Lock()
		c.net.newWifi[uuid] = time.Now()
		c.net.mu.Unlock()
	}
	c.net.mon.Started(uuid, active)
	return c.NetworkState(), nil
}

// forgetFailedWifi removes a network joined for the first time whose
// activation failed (a refused password), as the old nmcli path did.
func (c *Core) forgetFailedWifi(ctx context.Context, st netman.State) {
	n := &c.net
	n.mu.Lock()
	var drop []string
	for uuid, since := range n.newWifi {
		conn, ok := st.Find(uuid)
		switch {
		case !ok:
			delete(n.newWifi, uuid)
		case conn.State == "on":
			delete(n.newWifi, uuid) // it worked: keep it
		case conn.State == "off" && conn.Error != "", conn.State == "off" && time.Since(since) > 2*time.Minute:
			delete(n.newWifi, uuid)
			drop = append(drop, uuid)
		}
	}
	n.mu.Unlock()
	if len(drop) == 0 {
		return
	}
	bus := n.mon.Bus()
	if bus == nil {
		return
	}
	go func() {
		dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, uuid := range drop {
			_ = netman.Delete(dctx, bus, st, uuid)
		}
	}()
}

// validSSID: a network name (1 to 32 bytes, no control characters).
func validSSID(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ---- Secrets: the agent's Prompter -------------------------------------

// netPrompter is the agent's Prompter: the shell UI.
type netPrompter struct{ c *Core }

func (np netPrompter) Ask(ctx context.Context, p netman.Prompt) (netman.Answer, error) {
	return np.c.AskSecrets(ctx, p)
}

// AskSecrets shows a secret request in the shell UI and waits for the
// answer.
func (c *Core) AskSecrets(ctx context.Context, p netman.Prompt) (netman.Answer, error) {
	n := c.netInit()
	if !c.hasUI() {
		return netman.Answer{}, netman.ErrNoUI
	}
	np := &netPrompt{p: p, ch: make(chan netman.Answer, 1)}
	n.mu.Lock()
	n.prompts[p.ID] = np
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.prompts, p.ID)
		n.mu.Unlock()
		c.Broadcast("network-secrets-done", map[string]any{"id": p.ID})
	}()
	keys := make([]string, 0, len(p.Fields))
	for _, f := range p.Fields {
		keys = append(keys, f.Key)
	}
	_, _ = c.Audit.Append(actNetSecrets, "ask", "network", "network secrets asked", map[string]any{"connection": p.Connection, "kind": p.Kind, "fields": keys, "retry": p.Retry})
	c.Broadcast("network-secrets", p)
	select {
	case ans, ok := <-np.ch:
		if !ok {
			_, _ = c.Audit.Append(actNetSecrets, "decline", "ui", "network secrets cancelled", map[string]any{"connection": p.Connection})
			return netman.Answer{}, netman.ErrCanceled
		}
		_, _ = c.Audit.Append(actNetSecrets, "confirm", "ui", "network secrets given", map[string]any{"connection": p.Connection, "remember": ans.Remember})
		return ans, nil
	case <-ctx.Done():
		return netman.Answer{}, netman.ErrCanceled
	}
}

// hasUI: a shell UI connection is subscribed to events.
func (c *Core) hasUI() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.subs) > 0
}

// NetworkPrompts are the secret requests waiting (a UI that connects
// while one waits shows it).
func (c *Core) NetworkPrompts() []netman.Prompt {
	n := c.netInit()
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []netman.Prompt{}
	for _, p := range n.prompts {
		out = append(out, p.p)
	}
	return out
}

// AnswerSecrets gives the person's answer to a waiting request: only the
// fields it asked, one line each, at most 1024 bytes each.
func (c *Core) AnswerSecrets(id string, values map[string]string, remember bool) error {
	n := c.netInit()
	n.mu.Lock()
	np, ok := n.prompts[id]
	if ok {
		delete(n.prompts, id)
	}
	n.mu.Unlock()
	if !ok {
		return errors.New(i18n.G("That request is over."))
	}
	clean := map[string]string{}
	for _, f := range np.p.Fields {
		v := values[f.Key]
		if len(v) > 1024 || strings.ContainsAny(v, "\x00\n\r") {
			close(np.ch)
			return errors.New(i18n.G("That value cannot be used."))
		}
		clean[f.Key] = v
	}
	np.ch <- netman.Answer{Values: clean, Remember: remember}
	return nil
}

// CancelSecrets declines a waiting request.
func (c *Core) CancelSecrets(id string) {
	n := c.netInit()
	n.mu.Lock()
	np, ok := n.prompts[id]
	if ok {
		delete(n.prompts, id)
	}
	n.mu.Unlock()
	if ok {
		close(np.ch)
	}
}

// ---- Airplane mode (rfkill) ---------------------------------------------

// airplane reports whether there are radios, and whether all of them are
// blocked by software (/sys/class/rfkill).
func (c *Core) airplane() (available, on bool) {
	n := c.netInit()
	dirs, _ := filepath.Glob(filepath.Join(n.rfkillDir, "rfkill*"))
	if len(dirs) == 0 {
		return false, false
	}
	on = true
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "soft"))
		if err != nil || strings.TrimSpace(string(b)) != "1" {
			on = false
		}
	}
	return true, on
}

// rfkillEvent is struct rfkill_event (linux/rfkill.h): idx, type, op,
// soft, hard. RFKILL_OP_CHANGE_ALL (3) with type RFKILL_TYPE_ALL (0)
// blocks or unblocks every radio. The device is given to the person of
// the active local session (systemd's uaccess).
func rfkillEvent(block bool) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b, 0)
	b[4], b[5] = 0, 3
	if block {
		b[6] = 1
	}
	return b
}

// SetAirplane turns every radio off (Wi-Fi, Bluetooth, mobile) or back on.
func (c *Core) SetAirplane(ctx context.Context, on bool) (NetworkView, error) {
	n := c.netInit()
	f, err := os.OpenFile(n.rfkillDev, os.O_WRONLY, 0)
	if err == nil {
		_, err = f.Write(rfkillEvent(on))
		f.Close()
	}
	c.netAudit(actNetAirplane, "network.airplane", map[string]any{"on": on}, err)
	// Bluetooth's radio is one of them: its view follows (bluetooth.go).
	if b := c.btInit(); b.mon != nil {
		b.mon.Refresh()
	}
	if err != nil {
		return NetworkView{}, errors.New(i18n.G("Could not change airplane mode: %s", err.Error()))
	}
	if !on {
		// NetworkManager's own switch may be off too.
		if bus := n.mon.Bus(); bus != nil {
			actx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_ = netman.SetWifi(actx, bus, true)
			cancel()
		}
	}
	n.mon.Refresh()
	return c.NetworkState(), nil
}

// ---- The network settings application ------------------------------------

var reUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// networkEditor is how the network settings open: nm-connection-editor
// when installed (on one connection with uuid), else nmtui in the
// terminal, else "" (nothing to open).
func (c *Core) networkEditor(uuid string) (kind string, argv []string) {
	edit := func(v []string) []string {
		if uuid != "" && reUUID.MatchString(uuid) {
			return append(v, "--edit="+uuid)
		}
		return v
	}
	if a, ok := apps.Find(c.Apps(), "nm-connection-editor"); ok {
		if v, err := a.Argv(); err == nil {
			return "nm-connection-editor", edit(v)
		}
	}
	// Its desktop entry can be hidden from menus (NoDisplay): the
	// program itself is enough.
	if p, err := host.LookPath("nm-connection-editor"); err == nil {
		return "nm-connection-editor", edit([]string{p})
	}
	if _, err := host.LookPath("nmtui"); err == nil {
		if t, err := host.LookPath("foot"); err == nil {
			return "nmtui", []string{t, "--title", "Network", "nmtui"}
		}
	}
	return "", nil
}

// OpenNetworkSettings opens the network settings application (on one
// connection when uuid is given), or nmtui in a terminal, and says which.
func (c *Core) OpenNetworkSettings(ctx context.Context, uuid string) (string, error) {
	kind, argv := c.networkEditor(uuid)
	if kind == "" {
		return "", errors.New(i18n.G("No network settings application is installed (nm-connection-editor, or NetworkManager-tui with foot)."))
	}
	if err := c.Launch(ctx, kind, argv); err != nil {
		return kind, errors.New(i18n.G("Could not open the network settings: %s", err.Error()))
	}
	return kind, nil
}

// ---- Importing a VPN file -------------------------------------------------

// importKind decides how NetworkManager imports a file: WireGuard for a
// .conf with an [Interface] section, OpenVPN for .ovpn and other .conf
// files.
func importKind(name string, head []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".ovpn":
		return "openvpn", nil
	case ".conf":
		if strings.Contains(string(head), "[Interface]") {
			return "wireguard", nil
		}
		return "openvpn", nil
	}
	return "", errors.New(i18n.G("Choose an OpenVPN file (.ovpn) or a WireGuard file (.conf)."))
}

// maxImport is the largest VPN file imported (configurations with their
// certificates inline are a few tens of kilobytes).
const maxImport = 1 << 20

// useUserUnit says whether helpers run as units of the user manager
// (tests replace it).
var useUserUnit = userunit.Available

// importCommand is nmcli importing the person's VPN file. nmcli loads the
// VPN plugin's parser (C code reading a file from outside), so it runs as
// a transient service of the user manager, in the person's own SELinux
// domain, not as a child of the daemon in basalt_shell_t (the domain the
// approval gate trusts as a relay). Without a user manager (containers,
// development sessions) it runs as a child, as before.
func importCommand(ctx context.Context, kind, path string) *exec.Cmd {
	// nmcli by its path: the user manager's PATH is not the daemon's.
	argv := []string{nmcliPath, "connection", "import", "type", kind, "file", path}
	unit := useUserUnit()
	cmd := userunit.Command(ctx, unit, userunit.Spec{Name: "vpn-import", Description: "VPN file import for the Basalt shell",
		SetEnv: []string{"LC_ALL=C"}, MaxSeconds: 60}, argv)
	if !unit {
		cmd.Env = append(os.Environ(), "LC_ALL=C")
	}
	return cmd
}

// nmcliPath is NetworkManager's command line tool.
const nmcliPath = "/usr/bin/nmcli"

// nmcliImport runs nmcli's import (tests replace it). The parsers of VPN
// files live in the plugins' libraries, which libnm clients load: nmcli
// is that client here. The file's content never goes on a command line.
var nmcliImport = func(ctx context.Context, kind, path string) (string, error) {
	cmd := importCommand(ctx, kind, path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(strings.TrimPrefix(msg, "Error: "))
	}
	return string(out), nil
}

var reAdded = regexp.MustCompile(`Connection '(.*)' \(([0-9a-fA-F-]{36})\) successfully added`)

// ImportVPN imports a VPN file through NetworkManager. The connection it
// creates is the person's (NetworkManager's defaults for an import), and
// its password is asked when it connects.
func (c *Core) ImportVPN(ctx context.Context, path string) (map[string]any, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New(i18n.G("Choose an OpenVPN file (.ovpn) or a WireGuard file (.conf)."))
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New(i18n.G("That file cannot be read."))
	}
	if fi.Size() > maxImport {
		return nil, errors.New(i18n.G("That file is too large for a VPN configuration."))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New(i18n.G("That file cannot be read."))
	}
	head := make([]byte, 64<<10)
	nr, _ := f.Read(head)
	f.Close()
	kind, err := importKind(path, head[:nr])
	if err != nil {
		return nil, err
	}
	ictx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := nmcliImport(ictx, kind, path)
	data := map[string]any{"file": filepath.Base(path), "type": kind}
	if err != nil {
		c.netAudit(actNetImport, "network.import", data, err)
		return nil, errors.New(i18n.G("NetworkManager could not import the file: %s", err.Error()))
	}
	m := reAdded.FindStringSubmatch(out)
	res := map[string]any{"type": kind}
	if m != nil {
		res["name"], res["uuid"] = m[1], m[2]
		data["connection"] = m[1]
	}
	c.netAudit(actNetImport, "network.import", data, nil)
	if c.net.mon != nil {
		c.net.mon.Refresh()
	}
	return res, nil
}

// PickVPNFile asks the file chooser portal for a VPN file (the person
// picks it in the desktop's own dialog) and returns its path ("" when
// the person cancelled).
func (c *Core) PickVPNFile(ctx context.Context) (string, error) {
	bus, err := dbus.SessionBus(ctx)
	if err != nil {
		return "", errors.New(i18n.G("The file chooser is not available: %s", err.Error()))
	}
	defer bus.Close()
	return pickFile(ctx, bus, i18n.G("Import a VPN configuration"), i18n.G("VPN configurations"), []string{"*.ovpn", "*.conf"})
}

// portalResponseMatch is the Response of the portal request at path,
// from the portal only.
func portalResponseMatch(path dbus.ObjectPath) dbus.Match {
	return dbus.Match{Sender: "org.freedesktop.portal.Desktop", Path: path, Interface: "org.freedesktop.portal.Request", Member: "Response"}
}

// pickFile opens org.freedesktop.portal.FileChooser.OpenFile and waits
// for its Response.
func pickFile(ctx context.Context, bus *dbus.Conn, title, filterName string, globs []string) (string, error) {
	const (
		dest  = "org.freedesktop.portal.Desktop"
		ppath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	)
	token := fmt.Sprintf("basalt%d", time.Now().UnixNano())
	// The request's object path is known before the call: subscribe
	// first, so the answer cannot be missed.
	sender := strings.ReplaceAll(strings.TrimPrefix(bus.Name(), ":"), ".", "_")
	reqPath := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sender + "/" + token)
	// The answer must come from the portal itself, not from another
	// program of the session sending a Response on that path: the match
	// names the portal, whose unique name Subscribe resolves. A call first
	// starts the portal when it is not running yet, so that its name has an
	// owner to resolve.
	_, _ = bus.Call(ctx, dest, ppath, "org.freedesktop.DBus.Peer", "Ping", "")
	ch, cancel, err := bus.Subscribe(ctx, portalResponseMatch(reqPath))
	if err != nil {
		return "", err
	}
	defer cancel()
	if bus.Owner(dest) == "" {
		return "", errors.New(i18n.G("The file chooser is not available: %s", "no portal"))
	}
	var patterns []any
	for _, g := range globs {
		patterns = append(patterns, []any{uint32(0), g})
	}
	filter := []any{filterName, patterns}
	opts := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
		"modal":        dbus.MakeVariant(true),
		"filters":      {Sig: "a(sa(us))", Value: []any{filter}},
	}
	if _, err := bus.Call(ctx, dest, ppath, "org.freedesktop.portal.FileChooser", "OpenFile", "ssa{sv}", "", title, opts); err != nil {
		return "", errors.New(i18n.G("The file chooser is not available: %s", err.Error()))
	}
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Minute)
	defer wcancel()
	select {
	case m, ok := <-ch:
		if !ok || len(m.Body) != 2 {
			return "", errors.New(i18n.G("The file chooser closed."))
		}
		if code, _ := m.Body[0].(uint32); code != 0 {
			return "", nil
		}
		res, _ := m.Body[1].(map[string]any)
		uv, _ := res["uris"].(dbus.Variant)
		uris, _ := uv.Value.([]any)
		if len(uris) == 0 {
			return "", nil
		}
		u, _ := uris[0].(string)
		if !strings.HasPrefix(u, "file://") {
			return "", errors.New(i18n.G("Choose a file on this computer."))
		}
		return unescapeURIPath(strings.TrimPrefix(u, "file://")), nil
	case <-wctx.Done():
		return "", wctx.Err()
	}
}

// unescapeURIPath decodes %XX in a file URI's path.
func unescapeURIPath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '%' && i+2 < len(p) {
			if v, err := strconv.ParseUint(p[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}
