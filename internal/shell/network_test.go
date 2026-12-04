package shell

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/netman"
)

func netSession(c *Core, role string) *session {
	return &session{s: &Server{Core: c}, role: role, pid: 4242, client: "test"}
}

func netCall(ss *session, op string, args any) (any, error) {
	raw, _ := json.Marshal(args)
	return ss.handle(context.Background(), Request{ID: 1, Op: op, Args: raw})
}

// Agents read the coarse status only; every change, the full state and
// the secret requests are the person's.
func TestNetworkAgentsDenied(t *testing.T) {
	c, _, dir := newCore(t)
	agent := netSession(c, RoleAgent)
	for _, op := range []string{"network.state", "network.connect", "network.disconnect", "network.forget", "network.autoconnect",
		"network.wifi.connect", "network.wifi.radio", "network.wifi.scan", "network.airplane", "network.import",
		"network.settings", "network.secrets.answer", "network.secrets.cancel"} {
		if _, err := netCall(agent, op, map[string]any{"uuid": "u", "ssid": "x", "password": "hunter22", "id": "s-1", "on": true}); err == nil || !strings.Contains(err.Error(), "only the shell UI") {
			t.Errorf("%s from an agent: %v", op, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if n := strings.Count(string(b), "network change refused: not the shell UI"); n != 12 {
		t.Errorf("%d refusals audited, want 12", n)
	}
	if strings.Contains(string(b), "hunter22") {
		t.Fatal("a password reached the activity log")
	}
	res, err := netCall(agent, "network.status", nil)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(res)
	for _, k := range []string{"connections", "ssid", "uuid", "name", "wired", "networks"} {
		if strings.Contains(string(js), `"`+k+`"`) {
			t.Errorf("the agents' status carries %q: %s", k, js)
		}
	}
	// No typed action or MCP tool touches the network.
	for _, a := range Actions {
		if strings.HasPrefix(a.Name, "network") || strings.HasPrefix(a.Name, "wifi") || strings.HasPrefix(a.Name, "vpn") {
			t.Errorf("action %s lets agents propose a network change", a.Name)
		}
	}
}

func TestNetworkRecentInput(t *testing.T) {
	c, _, _ := newCore(t)
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	ui := netSession(c, RoleUI)
	for _, op := range []string{"network.connect", "network.wifi.connect", "network.secrets.answer", "network.import"} {
		if _, err := netCall(ui, op, map[string]any{"uuid": "u"}); err == nil || !strings.Contains(err.Error(), "agent input") {
			t.Errorf("%s right after agent input: %v", op, err)
		}
	}
}

func TestNetworkSecretsPrompt(t *testing.T) {
	c, _, dir := newCore(t)
	ctx := context.Background()
	p := netman.Prompt{ID: "s-0001", UUID: "u-office", Connection: "Office", Kind: "vpn",
		Fields: []netman.Field{{Key: "password", Label: "Password:", Secret: true, Remember: true}, {Key: "challenge-response", Label: "Code:", Secret: true}}}

	// No shell UI: the agent is told so (it answers "no secrets").
	if _, err := c.AskSecrets(ctx, p); !errors.Is(err, netman.ErrNoUI) {
		t.Fatalf("without a UI: %v", err)
	}

	events, unsub := c.Subscribe()
	defer unsub()
	type result struct {
		a   netman.Answer
		err error
	}
	done := make(chan result, 1)
	go func() {
		a, err := c.AskSecrets(ctx, p)
		done <- result{a, err}
	}()
	var shown netman.Prompt
	for shown.ID == "" {
		select {
		case ev := <-events:
			if ev.Event == "network-secrets" {
				shown = ev.Data.(netman.Prompt)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no network-secrets event")
		}
	}
	if len(c.NetworkPrompts()) != 1 {
		t.Fatal("the waiting request is not listed for a UI that connects later")
	}
	// An agent cannot answer it.
	if _, err := netCall(netSession(c, RoleAgent), "network.secrets.answer", map[string]any{"id": p.ID, "values": map[string]string{"password": "x"}}); err == nil {
		t.Fatal("an agent answered a secret request")
	}
	// The person answers; a field that was not asked is dropped.
	ui := netSession(c, RoleUI)
	if _, err := netCall(ui, "network.secrets.answer", map[string]any{"id": p.ID, "remember": true,
		"values": map[string]string{"password": "correct horse", "challenge-response": "123456", "extra": "nope"}}); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || r.a.Values["password"] != "correct horse" || r.a.Values["challenge-response"] != "123456" || !r.a.Remember {
		t.Fatalf("answer: %+v %v", r.a, r.err)
	}
	if _, ok := r.a.Values["extra"]; ok {
		t.Fatal("a field that was not asked reached NetworkManager")
	}
	// The dialog closes everywhere.
	closed := false
	for !closed {
		select {
		case ev := <-events:
			closed = ev.Event == "network-secrets-done"
		case <-time.After(3 * time.Second):
			t.Fatal("no network-secrets-done event")
		}
	}
	// A request that is over cannot be answered again.
	if _, err := netCall(ui, "network.secrets.answer", map[string]any{"id": p.ID, "values": map[string]string{"password": "again"}}); err == nil {
		t.Fatal("an answer to a request that is over was taken")
	}

	// The person cancels.
	p.ID = "s-0002"
	go func() {
		a, err := c.AskSecrets(ctx, p)
		done <- result{a, err}
	}()
	for len(c.NetworkPrompts()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := netCall(ui, "network.secrets.cancel", map[string]any{"id": p.ID}); err != nil {
		t.Fatal(err)
	}
	if r := <-done; !errors.Is(r.err, netman.ErrCanceled) {
		t.Fatalf("cancel: %v", r.err)
	}

	// A value of two lines is refused (and ends the request).
	p.ID = "s-0003"
	go func() {
		a, err := c.AskSecrets(ctx, p)
		done <- result{a, err}
	}()
	for len(c.NetworkPrompts()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := netCall(ui, "network.secrets.answer", map[string]any{"id": p.ID, "values": map[string]string{"password": "a\nb"}}); err == nil {
		t.Fatal("a value of two lines was taken")
	}
	<-done

	// Neither the event data nor the activity log hold a value.
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	for _, secret := range []string{"correct horse", "123456"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("%q reached the activity log", secret)
		}
	}
	if !strings.Contains(string(b), "network secrets given") || !strings.Contains(string(b), "network secrets cancelled") {
		t.Fatalf("the requests are not in the activity log: %s", b)
	}
	js, _ := json.Marshal(shown)
	if strings.Contains(string(js), "value") {
		t.Fatalf("the prompt carries values: %s", js)
	}
}

func TestImportVPN(t *testing.T) {
	c, _, dir := newCore(t)
	var got []string
	old := nmcliImport
	t.Cleanup(func() { nmcliImport = old })
	nmcliImport = func(ctx context.Context, kind, path string) (string, error) {
		got = append(got, kind+" "+filepath.Base(path))
		if strings.Contains(path, "broken") {
			return "", errors.New("configuration error: invalid 1st argument to option")
		}
		return "Connection 'office' (0f1e2d3c-0000-4000-8000-000000000001) successfully added.\n", nil
	}
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(content), 0o600)
		return p
	}
	ctx := context.Background()
	res, err := c.ImportVPN(ctx, write("office.ovpn", "client\nremote 192.0.2.1 1194\n"))
	if err != nil || res["name"] != "office" || res["uuid"] != "0f1e2d3c-0000-4000-8000-000000000001" || res["type"] != "openvpn" {
		t.Fatalf("ovpn: %v %v", res, err)
	}
	if _, err := c.ImportVPN(ctx, write("wg0.conf", "[Interface]\nPrivateKey = x\n[Peer]\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ImportVPN(ctx, write("legacy.conf", "client\ndev tun\n")); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "openvpn office.ovpn,wireguard wg0.conf,openvpn legacy.conf" {
		t.Fatalf("imports: %v", got)
	}
	if _, err := c.ImportVPN(ctx, write("notes.txt", "x")); err == nil {
		t.Fatal("a .txt file was imported")
	}
	if _, err := c.ImportVPN(ctx, "relative.ovpn"); err == nil {
		t.Fatal("a relative path was imported")
	}
	if _, err := c.ImportVPN(ctx, dir); err == nil {
		t.Fatal("a directory was imported")
	}
	big := write("big.ovpn", strings.Repeat("x", maxImport+1))
	if _, err := c.ImportVPN(ctx, big); err == nil {
		t.Fatal("a file of more than 1 MiB was imported")
	}
	if _, err := c.ImportVPN(ctx, write("broken.ovpn", "x")); err == nil || !strings.Contains(err.Error(), "invalid 1st argument") {
		t.Fatalf("a refused import: %v", err)
	}
}

func TestAirplane(t *testing.T) {
	c, _, dir := newCore(t)
	n := c.netInit()
	n.rfkillDir = filepath.Join(dir, "rfkill")
	n.rfkillDev = filepath.Join(dir, "dev-rfkill")
	if avail, _ := c.airplane(); avail {
		t.Fatal("airplane mode without radios")
	}
	for i, soft := range []string{"1", "0"} {
		d := filepath.Join(n.rfkillDir, "rfkill"+string(rune('0'+i)))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "soft"), []byte(soft+"\n"), 0o644)
	}
	if avail, on := c.airplane(); !avail || on {
		t.Fatal("one radio on is not airplane mode")
	}
	os.WriteFile(filepath.Join(n.rfkillDir, "rfkill1", "soft"), []byte("1\n"), 0o644)
	if _, on := c.airplane(); !on {
		t.Fatal("every radio blocked is airplane mode")
	}
	os.WriteFile(n.rfkillDev, nil, 0o600)
	if _, err := c.SetAirplane(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(n.rfkillDev)
	if string(b) != "\x00\x00\x00\x00\x00\x03\x01\x00" {
		t.Fatalf("rfkill event % x", b)
	}
}

func TestValidSSID(t *testing.T) {
	for s, want := range map[string]bool{"Home": true, "": false, strings.Repeat("x", 33): false, "a\nb": false, "Café 5G": true} {
		if validSSID(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
	if !netman.ValidWifiPassword("wpa-psk", "12345678") || netman.ValidWifiPassword("wpa-psk", "1234567") || !netman.ValidWifiPassword("sae", "x") {
		t.Fatal("Wi-Fi password rules")
	}
	if got := unescapeURIPath("/home/p/My%20VPN/caf%C3%A9.ovpn"); got != "/home/p/My VPN/café.ovpn" {
		t.Fatalf("uri: %q", got)
	}
}

// The file chooser's Response is taken from the portal only.
func TestPortalResponseMatchPinsSender(t *testing.T) {
	m := portalResponseMatch("/org/freedesktop/portal/desktop/request/1_42/basalt1")
	if m.Sender != "org.freedesktop.portal.Desktop" || m.Member != "Response" || m.Interface != "org.freedesktop.portal.Request" {
		t.Fatalf("match %+v", m)
	}
}

// nmcli imports the person's VPN file as a unit of the user manager,
// outside the daemon's domain.
func TestImportCommandOutsideDaemon(t *testing.T) {
	old := useUserUnit
	t.Cleanup(func() { useUserUnit = old })
	useUserUnit = func() bool { return true }
	cmd := importCommand(context.Background(), "openvpn", "/home/p/Downloads/office.ovpn")
	line := strings.Join(cmd.Args, " ")
	// nmcli by its absolute path (the user manager's PATH is not the
	// daemon's), and the file name exactly as given (no $ expansion).
	if !strings.HasSuffix(cmd.Args[0], "systemd-run") || !strings.Contains(line, "--pipe") || strings.Contains(line, "--scope") ||
		!strings.Contains(line, "--expand-environment=no") ||
		!strings.Contains(line, "--setenv LC_ALL=C -- /usr/bin/nmcli connection import type openvpn file /home/p/Downloads/office.ovpn") {
		t.Fatalf("import command: %s", line)
	}
	if cmd.Cancel == nil || cmd.WaitDelay == 0 {
		t.Fatal("the import unit is not stopped when the daemon gives up on it")
	}
	useUserUnit = func() bool { return false }
	if cmd := importCommand(context.Background(), "wireguard", "/x.conf"); cmd.Args[0] != "/usr/bin/nmcli" || cmd.WaitDelay == 0 {
		t.Fatalf("fallback: %v", cmd.Args)
	}
}
