package bluez

import (
	"context"
	"errors"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// The person's actions. Each one names its adapter or device by the path
// the current state gives (the shell resolves the UI's device id against
// it), and each error comes back as a sentence for the person (Explain).

// Errors the shell tells apart.
var (
	ErrNoService = errors.New("bluetoothd is not running")
	ErrNoAdapter = errors.New("no Bluetooth adapter")
	ErrNoDevice  = errors.New("no such device")
	ErrBlocked   = errors.New("blocked by rfkill")
)

// DiscoverableSeconds is how long the computer stays visible to others
// when the person makes it visible.
const DiscoverableSeconds = 120

// SetPowered turns the adapter on or off.
func SetPowered(ctx context.Context, bus Bus, a dbus.ObjectPath, on bool) error {
	return bus.SetProperty(ctx, Dest, a, AdapterIf, "Powered", dbus.MakeVariant(on))
}

// SetDiscoverable makes the computer visible to other devices for
// DiscoverableSeconds, or hides it.
func SetDiscoverable(ctx context.Context, bus Bus, a dbus.ObjectPath, on bool) error {
	if on {
		if err := bus.SetProperty(ctx, Dest, a, AdapterIf, "DiscoverableTimeout", dbus.MakeVariant(uint32(DiscoverableSeconds))); err != nil {
			return err
		}
	}
	return bus.SetProperty(ctx, Dest, a, AdapterIf, "Discoverable", dbus.MakeVariant(on))
}

// Discovery starts or stops the search for nearby devices.
func Discovery(ctx context.Context, bus Bus, a dbus.ObjectPath, on bool) error {
	member := "StopDiscovery"
	if on {
		member = "StartDiscovery"
	}
	_, err := bus.Call(ctx, Dest, a, AdapterIf, member, "")
	// Starting twice, or stopping a search another program started, is
	// not the person's problem.
	if n := dbus.ErrorName(err); n == "org.bluez.Error.InProgress" || n == "org.bluez.Error.NotAuthorized" && !on {
		return nil
	}
	return err
}

// Pair pairs with a device (the agent asks the person what the device
// needs); it can take as long as the person takes to answer.
func Pair(ctx context.Context, bus Bus, d dbus.ObjectPath) error {
	_, err := bus.Call(ctx, Dest, d, DeviceIf, "Pair", "")
	if dbus.ErrorName(err) == "org.bluez.Error.AlreadyExists" {
		return nil
	}
	return err
}

// CancelPairing stops a pairing that is going on.
func CancelPairing(ctx context.Context, bus Bus, d dbus.ObjectPath) error {
	_, err := bus.Call(ctx, Dest, d, DeviceIf, "CancelPairing", "")
	return err
}

// Connect connects a device's profiles; Disconnect ends them.
func Connect(ctx context.Context, bus Bus, d dbus.ObjectPath) error {
	_, err := bus.Call(ctx, Dest, d, DeviceIf, "Connect", "")
	if dbus.ErrorName(err) == "org.bluez.Error.AlreadyConnected" {
		return nil
	}
	return err
}

func Disconnect(ctx context.Context, bus Bus, d dbus.ObjectPath) error {
	_, err := bus.Call(ctx, Dest, d, DeviceIf, "Disconnect", "")
	if dbus.ErrorName(err) == "org.bluez.Error.NotConnected" {
		return nil
	}
	return err
}

// SetTrusted lets a paired device connect without asking (on) or makes
// it ask each time.
func SetTrusted(ctx context.Context, bus Bus, d dbus.ObjectPath, on bool) error {
	return bus.SetProperty(ctx, Dest, d, DeviceIf, "Trusted", dbus.MakeVariant(on))
}

// Remove forgets a device: the pairing and its keys.
func Remove(ctx context.Context, bus Bus, a, d dbus.ObjectPath) error {
	_, err := bus.Call(ctx, Dest, a, AdapterIf, "RemoveDevice", "o", d)
	if dbus.ErrorName(err) == "org.bluez.Error.DoesNotExist" {
		return nil
	}
	return err
}

// Blocked reports a BlueZ error that says rfkill blocks the adapter.
func Blocked(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrBlocked) {
		return true
	}
	var de *dbus.Error
	if errors.As(err, &de) {
		return de.Name == "org.bluez.Error.Blocked" || strings.Contains(strings.ToLower(de.Message), "rfkill") ||
			strings.Contains(strings.ToLower(de.Message), "blocked")
	}
	return false
}

// Explain is an error as the person reads it.
func Explain(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrNoService):
		return i18n.G("The Bluetooth service is not running.")
	case errors.Is(err, ErrNoAdapter):
		return i18n.G("This computer has no Bluetooth adapter.")
	case errors.Is(err, ErrNoDevice):
		return i18n.G("That device is not there any more.")
	case Blocked(err):
		return i18n.G("Bluetooth is blocked by airplane mode or a switch.")
	case errors.Is(err, context.DeadlineExceeded):
		return i18n.G("The device did not answer in time. Is it on and close by?")
	}
	var de *dbus.Error
	if !errors.As(err, &de) {
		return err.Error()
	}
	msg := strings.ToLower(de.Message)
	switch de.Name {
	case "org.bluez.Error.AuthenticationFailed", "org.bluez.Error.AuthenticationRejected":
		return i18n.G("Pairing was refused. Check the code on both devices and try again.")
	case "org.bluez.Error.AuthenticationCanceled":
		return i18n.G("Pairing was cancelled.")
	case "org.bluez.Error.AuthenticationTimeout":
		return i18n.G("Pairing took too long. Try again and answer on both devices.")
	case "org.bluez.Error.ConnectionAttemptFailed", "org.bluez.Error.Failed":
		if strings.Contains(msg, "page-timeout") || strings.Contains(msg, "page timeout") || strings.Contains(msg, "host is down") ||
			strings.Contains(msg, "timeout") || strings.Contains(msg, "not available") {
			return i18n.G("The device did not answer. It may be off or out of range.")
		}
		if strings.Contains(msg, "profile-unavailable") || strings.Contains(msg, "protocol not available") {
			return i18n.G("This computer has nothing to connect to on that device (no audio or input service for it).")
		}
		return i18n.G("Bluetooth could not do that: %s", de.Message)
	case "org.bluez.Error.NotReady":
		return i18n.G("Bluetooth is off.")
	case "org.bluez.Error.InProgress":
		return i18n.G("That is already going on.")
	case "org.bluez.Error.NotSupported":
		return i18n.G("That device does not support this.")
	case "org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.NameHasNoOwner":
		return i18n.G("The Bluetooth service is not running.")
	case "org.freedesktop.DBus.Error.UnknownObject", "org.bluez.Error.DoesNotExist":
		return i18n.G("That device is not there any more.")
	case "org.freedesktop.DBus.Error.AccessDenied", "org.bluez.Error.NotAuthorized", "org.bluez.Error.NotPermitted":
		return i18n.G("The system did not allow that.")
	case "org.freedesktop.DBus.Error.NoReply":
		return i18n.G("The device did not answer in time. Is it on and close by?")
	}
	return i18n.G("Bluetooth could not do that: %s", de.Message)
}
