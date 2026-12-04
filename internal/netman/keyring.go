package netman

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// Keyring is where agent-owned secrets live: the person's login keyring
// (gnome-keyring, through the Secret Service on the session bus), with
// the attributes GNOME's network agents use, so secrets saved under GNOME
// are found here and the other way around:
//
//	xdg:schema       org.freedesktop.NetworkManager.Connection
//	connection-uuid  the connection's UUID
//	setting-name     vpn, 802-11-wireless-security, 802-1x, wireguard
//	setting-key      password, psk, ...
type Keyring interface {
	// Lookup returns the saved secrets of a connection's setting (key ->
	// value). interactive lets a locked keyring ask to be unlocked.
	Lookup(ctx context.Context, uuid, setting string, interactive bool) (map[string]string, error)
	// Store saves one secret (replacing the old one).
	Store(ctx context.Context, uuid, name, setting, key, value string) error
	// Delete forgets every secret of a connection.
	Delete(ctx context.Context, uuid string) error
}

const nmSchema = "org.freedesktop.NetworkManager.Connection"

const (
	secretsDest   = "org.freedesktop.secrets"
	secretsPath   = dbus.ObjectPath("/org/freedesktop/secrets")
	secretService = "org.freedesktop.Secret.Service"
	secretItem    = "org.freedesktop.Secret.Item"
	secretColl    = "org.freedesktop.Secret.Collection"
	secretPrompt  = "org.freedesktop.Secret.Prompt"
)

// SecretService is a Keyring on the session bus. It opens a "plain"
// session: the secret travels the person's own session bus unencrypted,
// which only processes of the same person can reach, and they could ask
// the keyring directly anyway (the shell's agent domains get no session
// bus at all, see docs/selinux.md).
type SecretService struct {
	mu      sync.Mutex
	conn    *dbus.Conn
	session dbus.ObjectPath
	// Dial connects to the session bus (tests replace it).
	Dial func(ctx context.Context) (*dbus.Conn, error)
}

func (k *SecretService) bus(ctx context.Context) (*dbus.Conn, dbus.ObjectPath, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.conn != nil {
		select {
		case <-k.conn.Done():
			k.conn, k.session = nil, ""
		default:
			return k.conn, k.session, nil
		}
	}
	dial := k.Dial
	if dial == nil {
		dial = dbus.SessionBus
	}
	c, err := dial(ctx)
	if err != nil {
		return nil, "", err
	}
	body, err := c.Call(ctx, secretsDest, secretsPath, secretService, "OpenSession", "sv", "plain", dbus.MakeVariant(""))
	if err != nil {
		c.Close()
		return nil, "", err
	}
	if len(body) != 2 {
		c.Close()
		return nil, "", errors.New("keyring: bad OpenSession reply")
	}
	s, _ := body[1].(dbus.ObjectPath)
	k.conn, k.session = c, s
	return c, s, nil
}

func attrs(uuid, setting, key string) map[string]string {
	a := map[string]string{"xdg:schema": nmSchema, "connection-uuid": uuid}
	if setting != "" {
		a["setting-name"] = setting
	}
	if key != "" {
		a["setting-key"] = key
	}
	return a
}

// promptMatch is the Completed signal of the Secret Service prompt p,
// from the service only: another program of the session sending a
// Completed signal on that path is not taken for the keyring's answer.
func promptMatch(p dbus.ObjectPath) dbus.Match {
	return dbus.Match{Sender: secretsDest, Path: p, Interface: secretPrompt, Member: "Completed"}
}

// prompt runs a Secret Service prompt (unlocking the keyring) and waits
// for it.
func (k *SecretService) prompt(ctx context.Context, c *dbus.Conn, p dbus.ObjectPath) error {
	if p == "" || p == "/" {
		return nil
	}
	ch, cancel, err := c.Subscribe(ctx, promptMatch(p))
	if err != nil {
		return err
	}
	defer cancel()
	if _, err := c.Call(ctx, secretsDest, p, secretPrompt, "Prompt", "s", ""); err != nil {
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return errors.New("keyring: connection closed")
		}
		if len(m.Body) > 0 && m.Body[0] == true {
			return errors.New("keyring: unlocking was dismissed")
		}
		return nil
	case <-ctx.Done():
		_, _ = c.Call(context.Background(), secretsDest, p, secretPrompt, "Dismiss", "")
		return ctx.Err()
	}
}

// Lookup reads the saved secrets of a connection's setting.
func (k *SecretService) Lookup(ctx context.Context, uuid, setting string, interactive bool) (map[string]string, error) {
	c, session, err := k.bus(ctx)
	if err != nil {
		return nil, err
	}
	body, err := c.Call(ctx, secretsDest, secretsPath, secretService, "SearchItems", "a{ss}", attrs(uuid, setting, ""))
	if err != nil || len(body) != 2 {
		return nil, err
	}
	items := paths(body[0])
	locked := paths(body[1])
	if len(locked) > 0 && interactive {
		ub, err := c.Call(ctx, secretsDest, secretsPath, secretService, "Unlock", "ao", locked)
		if err == nil && len(ub) == 2 {
			items = append(items, paths(ub[0])...)
			if p, _ := ub[1].(dbus.ObjectPath); p != "/" && p != "" {
				pctx, cancel := context.WithTimeout(ctx, 60*time.Second)
				err := k.prompt(pctx, c, p)
				cancel()
				if err == nil {
					items = append(items, locked...)
				}
			}
		}
	}
	out := map[string]string{}
	if len(items) == 0 {
		return out, nil
	}
	sb, err := c.Call(ctx, secretsDest, secretsPath, secretService, "GetSecrets", "aoo", items, session)
	if err != nil || len(sb) != 1 {
		return out, err
	}
	secrets, _ := sb[0].(map[string]any)
	for _, it := range items {
		st, _ := secrets[string(it)].([]any)
		if len(st) != 4 {
			continue
		}
		value, _ := st[2].([]byte)
		a, err := c.GetProperty(ctx, secretsDest, it, secretItem, "Attributes")
		if err != nil {
			continue
		}
		am, _ := a.(map[string]any)
		key, _ := am["setting-key"].(string)
		if key == "" || am["connection-uuid"] != uuid || (setting != "" && am["setting-name"] != setting) {
			continue
		}
		out[key] = string(value)
	}
	return out, nil
}

// Store saves one secret in the default collection (the login keyring).
func (k *SecretService) Store(ctx context.Context, uuid, name, setting, key, value string) error {
	c, session, err := k.bus(ctx)
	if err != nil {
		return err
	}
	body, err := c.Call(ctx, secretsDest, secretsPath, secretService, "ReadAlias", "s", "default")
	if err != nil || len(body) != 1 {
		return err
	}
	coll, _ := body[0].(dbus.ObjectPath)
	if coll == "" || coll == "/" {
		return errors.New("keyring: no default collection")
	}
	props := map[string]dbus.Variant{
		"org.freedesktop.Secret.Item.Label":      dbus.MakeVariant("Network secret for " + name + "/" + setting + "/" + key),
		"org.freedesktop.Secret.Item.Attributes": dbus.MakeVariant(attrs(uuid, setting, key)),
	}
	secret := []any{session, []byte{}, []byte(value), "text/plain"}
	rb, err := c.Call(ctx, secretsDest, coll, secretColl, "CreateItem", "a{sv}(oayays)b", props, secret, true)
	if err != nil {
		return err
	}
	if len(rb) == 2 {
		if p, _ := rb[1].(dbus.ObjectPath); p != "/" {
			pctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			return k.prompt(pctx, c, p)
		}
	}
	return nil
}

// Delete forgets every secret of a connection.
func (k *SecretService) Delete(ctx context.Context, uuid string) error {
	c, _, err := k.bus(ctx)
	if err != nil {
		return err
	}
	body, err := c.Call(ctx, secretsDest, secretsPath, secretService, "SearchItems", "a{ss}", attrs(uuid, "", ""))
	if err != nil || len(body) != 2 {
		return err
	}
	for _, it := range append(paths(body[0]), paths(body[1])...) {
		if _, err := c.Call(ctx, secretsDest, it, secretItem, "Delete", ""); err != nil {
			return err
		}
	}
	return nil
}
