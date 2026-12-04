package netman

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// The secret agent. NetworkManager asks a registered agent of the person
// who activates a connection for the secrets it does not hold itself:
// "agent-owned" secrets (kept in the person's keyring; GNOME's choice
// for VPN passwords) and "not saved" ones (asked every time, such as a
// one time code). Without an agent such a connection fails at once with
// "no secrets", which is what happened in the Basalt session before this
// agent: nothing answered.
//
// What it does with a request:
//
//  1. Only NetworkManager may ask: the bus's policy lets only root send
//     to the SecretAgent interface, and the agent also checks that the
//     sender is the current owner of NetworkManager's name.
//  2. It reads the saved values from the keyring (Keyring).
//  3. For a VPN it runs the plugin's own authentication dialog in
//     external UI mode, which says which values are needed and their
//     labels (openvpn's static or dynamic challenge, L2TP's IPsec key).
//  4. What is still missing is asked of the person in the shell
//     (Prompter): a dialog of the shell UI, the only place the values are
//     typed. Values travel from the UI to the daemon to NetworkManager;
//     they are never logged, never written to the activity log, never in
//     an event an agent connection receives, and never kept by the
//     daemon after the answer. A value the person asks to remember is
//     saved in the keyring when the secret is agent-owned.
//
// Requests from NetworkManager's system-only mode, or without permission
// to interact, never open a dialog.

// Agent errors NetworkManager understands.
var (
	errUserCanceled = &dbus.Error{Name: "org.freedesktop.NetworkManager.SecretAgent.UserCanceled", Message: "the person cancelled"}
	errNoSecrets    = &dbus.Error{Name: "org.freedesktop.NetworkManager.SecretAgent.NoSecrets", Message: "no secrets"}
	errNotAllowed   = &dbus.Error{Name: "org.freedesktop.NetworkManager.SecretAgent.PermissionDenied", Message: "only NetworkManager may ask"}
	errBadArgs      = &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Message: "unexpected arguments"}
)

// ErrCanceled is what a Prompter returns when the person cancels;
// ErrNoUI when there is no shell UI to ask (NetworkManager may then ask
// another agent of the person).
var (
	ErrCanceled = errors.New("cancelled")
	ErrNoUI     = errors.New("no shell UI to ask")
)

// Field is one value the person is asked for.
type Field struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`
	// Value prefills a field that is not secret (a user name). Secret
	// values are never sent to the UI.
	Value string `json:"value,omitempty"`
	// Remember: the value may be kept in the keyring (agent-owned).
	Remember bool `json:"remember"`
}

// Prompt is a request for the person.
type Prompt struct {
	ID          string  `json:"id"`
	UUID        string  `json:"uuid"`
	Connection  string  `json:"connection"`
	Kind        string  `json:"kind"` // vpn, wifi, wireguard, 802.1x
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Fields      []Field `json:"fields"`
	// Retry: the values given before were refused.
	Retry bool `json:"retry"`
}

// Answer is the person's answer.
type Answer struct {
	Values   map[string]string
	Remember bool
}

// Prompter asks the person (the shell UI).
type Prompter interface {
	Ask(ctx context.Context, p Prompt) (Answer, error)
}

// Agent is NetworkManager's secret agent for this session.
type Agent struct {
	Keyring  Keyring
	Prompter Prompter
	Run      DialogRunner
	// Plugin finds a VPN plugin's description (FindPlugin), and Trust
	// checks its dialog before secrets are handed to it (trustedProgram).
	Plugin func(service string) (Plugin, bool)
	Trust  func(program string) error
	// Failed tells the network state why an activation will fail (the
	// person cancelled the password).
	Failed func(uuid, why string)
	// Timeout bounds the wait for the person (NetworkManager stops
	// waiting for an agent after two minutes).
	Timeout time.Duration

	mu      sync.Mutex
	pending map[string]context.CancelFunc // connection path + setting -> cancel
	owner   func() string                 // NetworkManager's unique name
}

// Register exports the agent on a system bus connection and registers
// it with NetworkManager.
func (a *Agent) Register(ctx context.Context, bus *dbus.Conn) error {
	a.owner = func() string { return bus.Owner(NMDest) }
	if bus.Owner(NMDest) == "" {
		if b, err := bus.Call(ctx, dbus.BusName, dbus.BusPath, dbus.BusName, "GetNameOwner", "s", NMDest); err == nil && len(b) == 1 {
			o, _ := b[0].(string)
			bus.SetOwner(NMDest, o)
		}
	}
	bus.Export(AgentPath, SecretAgentIf, a.Handle)
	// Capability 1: VPN hints (the plugin's dialog is told what the VPN
	// service asked for, e.g. a dynamic challenge).
	_, err := bus.Call(ctx, NMDest, AgentMgrPath, AgentMgrIf, "RegisterWithCapabilities", "su", "org.basalt.shell.network", uint32(1))
	return err
}

// Handle answers NetworkManager's calls.
func (a *Agent) Handle(m *dbus.Message) (string, []any, error) {
	if a.owner == nil || m.Sender == "" || m.Sender != a.owner() {
		return "", nil, errNotAllowed
	}
	switch m.Member {
	case "GetSecrets":
		if m.Signature != "a{sa{sv}}osasu" || len(m.Body) != 5 {
			return "", nil, errNoSecrets
		}
		conn := asSettings(m.Body[0])
		cpath, _ := m.Body[1].(dbus.ObjectPath)
		setting, _ := m.Body[2].(string)
		var hints []string
		if hs, ok := m.Body[3].([]any); ok {
			for _, h := range hs {
				if s, ok := h.(string); ok {
					hints = append(hints, s)
				}
			}
		}
		flags, _ := m.Body[4].(uint32)
		ctx, cancel := context.WithCancel(context.Background())
		key := string(cpath) + "\x00" + setting
		a.mu.Lock()
		if a.pending == nil {
			a.pending = map[string]context.CancelFunc{}
		}
		if old, ok := a.pending[key]; ok {
			old()
		}
		a.pending[key] = cancel
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			delete(a.pending, key)
			a.mu.Unlock()
			cancel()
		}()
		secrets, err := a.GetSecrets(ctx, conn, setting, hints, flags)
		if err != nil {
			return "", nil, err
		}
		return "a{sa{sv}}", []any{secrets}, nil
	case "CancelGetSecrets":
		if m.Signature != "os" || len(m.Body) != 2 {
			return "", nil, errBadArgs
		}
		cpath, _ := m.Body[0].(dbus.ObjectPath)
		setting, _ := m.Body[1].(string)
		a.mu.Lock()
		if c, ok := a.pending[string(cpath)+"\x00"+setting]; ok {
			c()
		}
		a.mu.Unlock()
		return "", nil, nil
	case "SaveSecrets":
		if m.Signature != "a{sa{sv}}o" || len(m.Body) != 2 {
			return "", nil, errBadArgs
		}
		a.save(asSettings(m.Body[0]))
		return "", nil, nil
	case "DeleteSecrets":
		if m.Signature != "a{sa{sv}}o" || len(m.Body) != 2 {
			return "", nil, errBadArgs
		}
		if a.Keyring != nil {
			uuid := asSettings(m.Body[0]).UUID()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if uuid != "" {
				if err := a.Keyring.Delete(ctx, uuid); err != nil {
					log.Printf("network agent: forgetting the saved secrets of a connection: %v", err)
				}
			}
		}
		return "", nil, nil
	}
	return "", nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: m.Member}
}

func flagsOf(v string) uint32 {
	n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(n)
}

// secretFlags of a key in a setting: vpn keeps them in vpn.data
// ("password-flags" = "1"), the other settings as properties.
func secretFlags(conn Settings, setting, key string) uint32 {
	if setting == "vpn" {
		return flagsOf(conn.Map("vpn", "data")[key+"-flags"])
	}
	v, _ := conn[setting][key+"-flags"].(uint32)
	return v
}

// newID is a prompt's identifier.
func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "s-" + hex.EncodeToString(b)
}

// GetSecrets finds or asks for the secrets of one setting.
func (a *Agent) GetSecrets(ctx context.Context, conn Settings, setting string, hints []string, flags uint32) (map[string]map[string]dbus.Variant, error) {
	if flags&GetOnlySystem != 0 {
		return nil, errNoSecrets
	}
	interactive := flags&GetAllowInteraction != 0
	retry := flags&GetRequestNew != 0
	uuid := conn.UUID()
	saved := map[string]string{}
	if a.Keyring != nil && uuid != "" {
		kctx, cancel := context.WithTimeout(ctx, 70*time.Second)
		s, err := a.Keyring.Lookup(kctx, uuid, setting, interactive)
		cancel()
		if err != nil {
			log.Printf("network agent: keyring: %v", err)
		}
		for k, v := range s {
			saved[k] = v
		}
	}
	if setting == "vpn" {
		return a.vpnSecrets(ctx, conn, hints, saved, interactive, retry)
	}
	keys := wantedKeys(conn, setting)
	if len(keys) == 0 {
		return nil, errNoSecrets
	}
	have := map[string]string{}
	var ask []Field
	for _, k := range keys {
		v := saved[k]
		if v == "" {
			v, _ = conn[setting][k].(string)
		}
		if v != "" && !retry {
			have[k] = v
			continue
		}
		f := secretFlags(conn, setting, k)
		ask = append(ask, Field{Key: k, Label: secretLabel(setting, k), Secret: true, Remember: f&SecretAgentOwned != 0 && f&SecretNotSaved == 0})
	}
	if len(ask) > 0 {
		if !interactive {
			if len(have) == 0 {
				return nil, errNoSecrets
			}
		} else {
			ans, err := a.ask(ctx, conn, kindOfSetting(conn, setting), "", "", ask, retry)
			if err != nil {
				return nil, err
			}
			for _, f := range ask {
				if v := ans.Values[f.Key]; v != "" {
					have[f.Key] = v
					if ans.Remember && f.Remember {
						a.store(conn, setting, f.Key, v)
					}
				}
			}
		}
	}
	out := map[string]dbus.Variant{}
	for k, v := range have {
		out[k] = dbus.MakeVariant(v)
	}
	return map[string]map[string]dbus.Variant{setting: out}, nil
}

// wantedKeys are the secrets a non-VPN setting needs.
func wantedKeys(conn Settings, setting string) []string {
	switch setting {
	case "802-11-wireless-security":
		switch conn.Str(setting, "key-mgmt") {
		case "wpa-psk", "sae":
			return []string{"psk"}
		case "none":
			idx, _ := conn[setting]["wep-tx-keyidx"].(uint32)
			return []string{"wep-key" + strconv.Itoa(int(idx%4))}
		case "ieee8021x":
			if conn.Str(setting, "auth-alg") == "leap" {
				return []string{"leap-password"}
			}
		}
	case "802-1x":
		for _, e := range anyStrings(conn[setting]["eap"]) {
			if e == "tls" {
				return []string{"private-key-password"}
			}
		}
		return []string{"password"}
	case "wireguard":
		return []string{"private-key"}
	}
	return nil
}

func anyStrings(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, e := range l {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func kindOfSetting(conn Settings, setting string) string {
	switch setting {
	case "vpn":
		return "vpn"
	case "wireguard":
		return "wireguard"
	case "802-1x":
		return "802.1x"
	}
	if conn.Kind() == "wifi" {
		return "wifi"
	}
	return conn.Kind()
}

func secretLabel(setting, key string) string {
	switch {
	case key == "psk" || strings.HasPrefix(key, "wep-key") || key == "leap-password":
		return i18n.G("Wi-Fi password")
	case key == "private-key-password":
		return i18n.G("Password of the private key")
	case key == "private-key":
		return i18n.G("Private key")
	case key == "password":
		return i18n.G("Password")
	}
	return key
}

// vpnSecrets asks the plugin's dialog what a VPN needs, then the person
// for what is missing.
func (a *Agent) vpnSecrets(ctx context.Context, conn Settings, hints []string, saved map[string]string, interactive, retry bool) (map[string]map[string]dbus.Variant, error) {
	data := conn.Map("vpn", "data")
	known := conn.Map("vpn", "secrets")
	for k, v := range saved {
		if known[k] == "" {
			known[k] = v
		}
	}
	service := conn.Str("vpn", "service-type")
	var ui DialogUI
	used := false
	find := a.Plugin
	if find == nil {
		find = FindPlugin
	}
	if p, ok := find(service); ok && p.AuthDialog != "" && p.ExternalUI && a.Run != nil {
		trust := a.Trust
		if trust == nil {
			trust = trustedProgram
		}
		if err := trust(p.AuthDialog); err != nil {
			log.Printf("network agent: the VPN plugin's dialog %s is not used: %v", p.AuthDialog, err)
		} else {
			argv := []string{p.AuthDialog, "-u", conn.UUID(), "-n", conn.ID(), "-s", service, "--external-ui-mode"}
			if interactive {
				argv = append(argv, "-i")
			}
			if retry {
				argv = append(argv, "-r")
			}
			if p.SupportHints {
				for _, h := range hints {
					if len(h) < 4096 && !strings.ContainsAny(h, "\x00") {
						argv = append(argv, "-t", h)
					}
				}
			}
			out, err := a.Run(ctx, argv, dialogInput(data, known))
			if err == nil {
				ui, err = parseDialogUI(out)
			}
			if err != nil {
				log.Printf("network agent: the VPN plugin's dialog: %v", err)
			} else {
				used = true
			}
		}
	}
	if !used {
		ui = genericVPNUI(data)
	}
	have := map[string]string{}
	var ask []Field
	for _, f := range ui.Fields {
		v := f.Value
		if v == "" {
			v = known[f.Key]
		}
		if f.ShouldAsk && (v == "" || retry) {
			fl := flagsOf(data[f.Key+"-flags"])
			field := Field{Key: f.Key, Label: f.Label, Secret: f.Secret, Remember: f.Secret && fl&SecretAgentOwned != 0 && fl&SecretNotSaved == 0}
			if field.Label == "" {
				field.Label = secretLabel("vpn", f.Key)
			}
			if !f.Secret {
				field.Value = v
			}
			ask = append(ask, field)
			continue
		}
		if v != "" {
			have[f.Key] = v
		}
	}
	if len(ask) > 0 {
		if !interactive {
			return nil, errNoSecrets
		}
		ans, err := a.ask(ctx, conn, "vpn", ui.Title, ui.Description, ask, retry)
		if err != nil {
			return nil, err
		}
		for _, f := range ask {
			v := ans.Values[f.Key]
			if v == "" {
				continue
			}
			have[f.Key] = v
			if ans.Remember && f.Remember {
				a.store(conn, "vpn", f.Key, v)
			}
		}
	}
	if len(have) == 0 {
		return nil, errNoSecrets
	}
	return map[string]map[string]dbus.Variant{"vpn": {"secrets": dbus.MakeVariant(have)}}, nil
}

// genericVPNUI is used when a plugin has no dialog the agent can run: the
// secrets whose flags say the agent keeps them or asks each time.
func genericVPNUI(data map[string]string) DialogUI {
	var ui DialogUI
	for _, k := range sortedNames(data) {
		if !strings.HasSuffix(k, "-flags") {
			continue
		}
		key := strings.TrimSuffix(k, "-flags")
		f := flagsOf(data[k])
		if f&SecretNotRequired != 0 || f&(SecretAgentOwned|SecretNotSaved) == 0 || !validSecretKey(key) {
			continue
		}
		ui.Fields = append(ui.Fields, DialogField{Key: key, Label: secretLabel("vpn", key), Secret: true, ShouldAsk: true})
	}
	return ui
}

func (a *Agent) ask(ctx context.Context, conn Settings, kind, title, desc string, fields []Field, retry bool) (Answer, error) {
	if a.Prompter == nil {
		return Answer{}, errNoSecrets
	}
	t := a.Timeout
	if t <= 0 {
		t = 115 * time.Second
	}
	actx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	p := Prompt{ID: newID(), UUID: conn.UUID(), Connection: conn.ID(), Kind: kind, Title: title, Description: desc, Fields: fields, Retry: retry}
	ans, err := a.Prompter.Ask(actx, p)
	if errors.Is(err, ErrNoUI) {
		return Answer{}, errNoSecrets
	}
	if err != nil {
		if a.Failed != nil && errors.Is(err, ErrCanceled) && ctx.Err() == nil {
			a.Failed(conn.UUID(), i18n.G("No password was given."))
		}
		return Answer{}, errUserCanceled
	}
	return ans, nil
}

func (a *Agent) store(conn Settings, setting, key, value string) {
	if a.Keyring == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	if err := a.Keyring.Store(ctx, conn.UUID(), conn.ID(), setting, key, value); err != nil {
		log.Printf("network agent: keyring: saving a secret: %v", err)
	}
}

// save keeps the agent-owned secrets NetworkManager sends (a connection
// saved with secrets this agent keeps).
func (a *Agent) save(conn Settings) {
	if a.Keyring == nil || conn.UUID() == "" {
		return
	}
	for k, v := range conn.Map("vpn", "secrets") {
		f := flagsOf(conn.Map("vpn", "data")[k+"-flags"])
		if f&SecretAgentOwned != 0 && f&SecretNotSaved == 0 && v != "" && validSecretKey(k) {
			a.store(conn, "vpn", k, v)
		}
	}
	for setting, props := range conn {
		if setting == "vpn" {
			continue
		}
		for k, v := range props {
			s, ok := v.(string)
			if !ok || s == "" || strings.HasSuffix(k, "-flags") {
				continue
			}
			f, ok := props[k+"-flags"].(uint32)
			if ok && f&SecretAgentOwned != 0 && f&SecretNotSaved == 0 {
				a.store(conn, setting, k, s)
			}
		}
	}
}
