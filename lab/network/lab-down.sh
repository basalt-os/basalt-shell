#!/bin/bash
# Remove what lab-up.sh made (run as root in the VM).
set -u
d=/etc/basalt-net
for n in basalt-net-vpn-saved basalt-net-vpn-ask basalt-net-vpn-wrong basalt-net-wg basalt-net-lab; do
  nmcli connection delete "$n" >/dev/null 2>&1
done
for f in ovpn hostapd dnsmasq; do
  [ -s "$d/$f.pid" ] && kill "$(cat "$d/$f.pid")" 2>/dev/null
done
for n in basalt-net-ovpn basalt-net-wg basalt-net-ap; do ip netns del "$n" 2>/dev/null; done
ip link del bnovpn0 2>/dev/null; ip link del bnwg0 2>/dev/null
rmmod mac80211_hwsim 2>/dev/null
rm -rf "$d" /etc/pki/basalt-net /usr/local/sbin/basalt-net-*
echo "lab down"
