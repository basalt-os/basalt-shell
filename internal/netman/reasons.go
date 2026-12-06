package netman

import "github.com/basalt-os/basalt-shell/internal/i18n"

// Why an activation ended, in the person's language. NetworkManager gives
// numbers: the active connection's and the VPN's state reasons share the
// same values (NMActiveConnectionStateReason, NMVpnConnectionStateReason),
// the device's are their own (NMDeviceStateReason). "" means it is not a
// failure (the person turned it off, or nothing is known).

func activeReason(r uint32) string {
	switch r {
	case 3:
		return i18n.G("The network it goes through was disconnected.")
	case 4:
		return i18n.G("The VPN service stopped.")
	case 5:
		return i18n.G("The server sent addresses that cannot be used.")
	case 6:
		return i18n.G("The server did not answer in time.")
	case 7:
		return i18n.G("The VPN service did not start in time.")
	case 8:
		return i18n.G("The VPN service could not start. Is its plugin installed?")
	case 9:
		return i18n.G("No password was given.")
	case 10:
		return i18n.G("The login was refused: check the user name, password or code.")
	case 12:
		return i18n.G("A connection it depends on failed.")
	case 13, 14:
		return i18n.G("The network device is gone.")
	}
	return ""
}

func deviceReason(r uint32) string {
	switch r {
	case 4:
		return i18n.G("The connection's settings could not be applied.")
	case 5, 6, 16, 17, 18:
		return i18n.G("The network did not give this computer an address.")
	case 7:
		return i18n.G("No password was given.")
	case 8, 9, 10:
		return i18n.G("The password was not accepted.")
	case 11:
		return i18n.G("The network did not answer in time.")
	case 53:
		return i18n.G("That network is not in range any more.")
	}
	return ""
}
