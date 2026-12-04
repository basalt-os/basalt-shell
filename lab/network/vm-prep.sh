#!/bin/bash
# Prepare the lab VM (run as root in it, once): the Basalt session's
# packages from Fedora, NetworkManager's VPN plugins (with the OpenVPN
# plugin's authentication dialog, which the secret agent runs), gnome-keyring with
# its PAM module (the login keyring opens with the password), greetd with
# the Basalt login screen, and what the network tests need (hostapd,
# dnsmasq, mac80211_hwsim, an OpenVPN server, WireGuard). The shell itself
# comes from the source tree (dev-install.sh).
set -euo pipefail
dnf -y -q install \
  sway swaybg swayidle swaylock quickshell greetd tuigreet \
  xdg-desktop-portal xdg-desktop-portal-gtk xdg-desktop-portal-wlr polkit \
  gnome-keyring gnome-keyring-pam libsecret grim wtype jq foot \
  qt6-qtwayland mesa-dri-drivers adwaita-icon-theme adwaita-cursor-theme google-noto-sans-fonts \
  upower pipewire wireplumber xkeyboard-config qt6ct qt5ct \
  NetworkManager-wifi wpa_supplicant NetworkManager-openvpn NetworkManager-openvpn-gnome openvpn wireguard-tools nm-connection-editor NetworkManager-tui \
  hostapd dnsmasq iw iproute openssl \
  selinux-policy-devel make bzip2 python3 kernel kernel-modules-internal
# greetd starts the Basalt login screen (as basalt-desktop does).
install -d /etc/basalt
cat >/etc/basalt/greetd.toml <<'T'
[terminal]
vt = 1

[default_session]
command = "/usr/libexec/basalt-greeter/greeter-session"
user = "greetd"
T
install -d /etc/systemd/system/greetd.service.d
printf '[Service]\nExecStart=\nExecStart=/usr/bin/greetd --config /etc/basalt/greetd.toml\n' >/etc/systemd/system/greetd.service.d/50-basalt.conf
# The login keyring opens with the password typed on the login screen.
if ! grep -q pam_gnome_keyring /etc/pam.d/greetd; then
  sed -i '/^auth.*substack.*system-auth/a auth       optional     pam_gnome_keyring.so' /etc/pam.d/greetd
  sed -i '/^session.*include.*postlogin/a session    optional     pam_gnome_keyring.so auto_start' /etc/pam.d/greetd
fi
systemctl set-default graphical.target
systemctl enable greetd
# The lab's Wi-Fi radios (mac80211_hwsim) come with lab-up.sh.
echo "prepared; reboot into the new kernel before the tests"
