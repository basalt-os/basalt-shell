#!/bin/bash
# The network lab inside the VM (run as root): endpoints of its own, in
# network namespaces, and NetworkManager connections to them for the
# person PERSON (default basalt). Nothing here reaches outside the VM.
#
#   basalt-net-ovpn   namespace with an OpenVPN server on 10.231.0.1:1194
#                     (user name and password, checked by a script)
#   basalt-net-wg     namespace with a WireGuard peer on 10.232.0.1:51820
#   basalt-net-ap     namespace with the second mac80211_hwsim radio: a
#                     WPA2 access point "basalt-net-lab" (hostapd) and
#                     DHCP (dnsmasq)
#
# Connections (owned by PERSON, like those GNOME creates):
#   basalt-net-vpn-saved   OpenVPN, password agent-owned (in the keyring)
#   basalt-net-vpn-ask     OpenVPN, password not saved (asked every time)
#   basalt-net-vpn-wrong   OpenVPN, agent-owned, a wrong password saved
#   basalt-net-wg          WireGuard
#
# The secrets: /etc/basalt-net/vpn.pass (the right password) and
# /etc/basalt-net/wifi.pass, 0600. lab-down.sh removes all of it.
#
# The servers run as copies of their programs labeled bin_t, unconfined:
# lab fixtures, not what is tested (the client side runs as NetworkManager
# runs it, in its own domains).
set -euo pipefail
person=${PERSON:-basalt}
d=/etc/basalt-net
pki=/etc/pki/basalt-net
install -d -m 0700 "$d"
install -d -m 0755 "$pki"
[ -s "$d/vpn.pass" ] || { head -c 12 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 12 >"$d/vpn.pass"; }
[ -s "$d/wifi.pass" ] || { head -c 12 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 12 >"$d/wifi.pass"; }
chmod 0600 "$d"/*.pass
for p in openvpn hostapd dnsmasq; do
  install -m 0755 "$(command -v $p)" "/usr/local/sbin/basalt-net-$p"
  chcon -t bin_t "/usr/local/sbin/basalt-net-$p"
done

# ---- PKI for the OpenVPN server ------------------------------------------
if [ ! -s "$pki/ca.crt" ]; then
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj "/CN=basalt-net lab CA" \
    -keyout "$d/ca.key" -out "$pki/ca.crt" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj "/CN=basalt-net-server" \
    -keyout "$d/server.key" -out "$d/server.csr" 2>/dev/null
  printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyAgreement\nextendedKeyUsage=serverAuth\n' >"$d/server.ext"
  openssl x509 -req -in "$d/server.csr" -CA "$pki/ca.crt" -CAkey "$d/ca.key" -CAcreateserial -days 30 -extfile "$d/server.ext" -out "$d/server.crt" 2>/dev/null
  chmod 0644 "$pki/ca.crt"
  restorecon -R "$pki"
fi

netns() { ip netns list | grep -qw "$1" || ip netns add "$1"; }
veth() { # veth NS HOSTIF NSIF HOSTADDR NSADDR
  ip link show "$2" >/dev/null 2>&1 && return 0
  ip link add "$2" type veth peer name "$3"
  ip link set "$3" netns "$1"
  ip addr add "$4" dev "$2"; ip link set "$2" up
  ip netns exec "$1" ip addr add "$5" dev "$3"
  ip netns exec "$1" ip link set "$3" up
  ip netns exec "$1" ip link set lo up
}

# ---- OpenVPN server --------------------------------------------------------
netns basalt-net-ovpn
veth basalt-net-ovpn bnovpn0 bnovpn1 10.231.0.2/24 10.231.0.1/24
cat >"$d/check-pass.sh" <<'S'
#!/bin/sh
# OpenVPN's auth-user-pass-verify (via-file): the user name, then the password.
u=$(sed -n 1p "$1"); p=$(sed -n 2p "$1")
[ "$u" = labuser ] && [ "$p" = "$(cat /etc/basalt-net/vpn.pass)" ]
S
chmod 0700 "$d/check-pass.sh"
cat >"$d/server.conf" <<S
dev tun
proto udp
local 10.231.0.1
port 1194
ca $pki/ca.crt
cert $d/server.crt
key $d/server.key
dh none
topology subnet
server 10.8.0.0 255.255.255.0
verify-client-cert none
username-as-common-name
script-security 2
auth-user-pass-verify $d/check-pass.sh via-file
tmp-dir $d
keepalive 10 60
data-ciphers AES-256-GCM
# The kernel's data channel offload drops the data channel of a server in
# a network namespace on the same kernel as its client: userspace here.
disable-dco
verb 3
S
if [ ! -s "$d/ovpn.pid" ] || ! kill -0 "$(cat "$d/ovpn.pid")" 2>/dev/null; then
  ip netns exec basalt-net-ovpn /usr/local/sbin/basalt-net-openvpn --config "$d/server.conf" --daemon --writepid "$d/ovpn.pid" --log "$d/ovpn.log"
fi

# ---- WireGuard peer -------------------------------------------------------
netns basalt-net-wg
veth basalt-net-wg bnwg0 bnwg1 10.232.0.2/24 10.232.0.1/24
if [ ! -s "$d/wg-peer.key" ]; then
  wg genkey >"$d/wg-peer.key"; wg pubkey <"$d/wg-peer.key" >"$d/wg-peer.pub"
  wg genkey >"$d/wg-client.key"; wg pubkey <"$d/wg-client.key" >"$d/wg-client.pub"
fi
if ! ip netns exec basalt-net-wg ip link show wg0 >/dev/null 2>&1; then
  ip netns exec basalt-net-wg ip link add wg0 type wireguard
  ip netns exec basalt-net-wg wg set wg0 listen-port 51820 private-key "$d/wg-peer.key" peer "$(cat "$d/wg-client.pub")" allowed-ips 10.9.0.2/32
  ip netns exec basalt-net-wg ip addr add 10.9.0.1/24 dev wg0
  ip netns exec basalt-net-wg ip link set wg0 up
fi

# ---- Wi-Fi: two mac80211_hwsim radios, the second one an access point ------
if ! lsmod | grep -q mac80211_hwsim; then
  modprobe mac80211_hwsim radios=2
  sleep 1
fi
netns basalt-net-ap
ap_phy=""
for p in /sys/class/ieee80211/*; do
  [ -e "$p/device/driver" ] && readlink "$p/device/driver" | grep -q hwsim || continue
  ap_phy=$(basename "$p")
done
if [ -n "$ap_phy" ] && ! ip netns exec basalt-net-ap iw dev 2>/dev/null | grep -q Interface; then
  iw phy "$ap_phy" set netns name basalt-net-ap
fi
ap_if=$(ip netns exec basalt-net-ap iw dev | awk '/Interface/ {print $2; exit}')
cat >"$d/hostapd.conf" <<S
interface=$ap_if
driver=nl80211
ssid=basalt-net-lab
hw_mode=g
channel=6
wpa=2
wpa_key_mgmt=WPA-PSK
rsn_pairwise=CCMP
wpa_passphrase=$(cat "$d/wifi.pass")
S
chmod 0600 "$d/hostapd.conf"
if [ ! -s "$d/hostapd.pid" ] || ! kill -0 "$(cat "$d/hostapd.pid")" 2>/dev/null; then
  ip netns exec basalt-net-ap ip link set lo up
  ip netns exec basalt-net-ap ip addr add 10.233.0.1/24 dev "$ap_if" 2>/dev/null || :
  ip netns exec basalt-net-ap /usr/local/sbin/basalt-net-hostapd -B -P "$d/hostapd.pid" "$d/hostapd.conf" >/dev/null
  ip netns exec basalt-net-ap /usr/local/sbin/basalt-net-dnsmasq --interface="$ap_if" --bind-interfaces --dhcp-range=10.233.0.10,10.233.0.50,1h \
    --no-resolv --no-hosts --pid-file="$d/dnsmasq.pid" --dhcp-leasefile="$d/dnsmasq.leases" --port=0
fi

# ---- NetworkManager connections -------------------------------------------
vpn() { # vpn NAME PASSWORD-FLAGS
  nmcli -t -f NAME connection show | grep -qx "$1" && nmcli connection delete "$1" >/dev/null
  nmcli connection add type vpn con-name "$1" vpn-type openvpn autoconnect no connection.permissions "user:$person" \
    ipv4.never-default yes ipv6.method disabled \
    vpn.data "remote=10.231.0.1, connection-type=password, username=labuser, ca=$pki/ca.crt, password-flags=$2, dev-type=tun, proto-tcp=no" >/dev/null
}
vpn basalt-net-vpn-saved 1
vpn basalt-net-vpn-ask 2
vpn basalt-net-vpn-wrong 1
nmcli -t -f NAME connection show | grep -qx basalt-net-wg && nmcli connection delete basalt-net-wg >/dev/null
nmcli connection add type wireguard con-name basalt-net-wg ifname bnwgc0 autoconnect no connection.permissions "user:$person" \
  ipv4.method manual ipv4.addresses 10.9.0.2/24 ipv4.never-default yes ipv6.method disabled \
  wireguard.private-key "$(cat "$d/wg-client.key")" >/dev/null
# The peer: with nmcli's peer syntax, else in the key file.
f=$(nmcli -g connection.uuid connection show basalt-net-wg)
nmcli connection modify basalt-net-wg +wireguard.peers "$(cat "$d/wg-peer.pub") endpoint=10.232.0.1:51820 allowed-ips=10.9.0.1/32" 2>/dev/null || {
  path=$(nmcli -g connection.filename connection show basalt-net-wg 2>/dev/null || true)
  if [ -n "$path" ]; then
    printf '\n[wireguard-peer.%s]\nendpoint=10.232.0.1:51820\nallowed-ips=10.9.0.1/32;\n' "$(cat "$d/wg-peer.pub")" >>"$path"
    nmcli connection reload
  fi
}
echo "lab up (uuid of basalt-net-wg: $f)"
