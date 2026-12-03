#!/bin/bash
# Lab only, as root in the VM: point the driver channels at a scenario of
# the lab repository server (make-repos.sh), the host as QEMU's user
# network shows it unless LAB_REPO is set. The lab key that signs those
# copies must be in /etc/pki/rpm-gpg/RPM-GPG-KEY-basalt-lab and listed in
# the channels' gpgkey (scenario.sh trust does both).
#   scenario.sh trust KEYFILE
#   scenario.sh unpublished-offer | unpublished | unreachable | missing | nomodule | newer | testing-full
set -euo pipefail
L=${LAB_REPO:-http://10.0.2.2:18587}
case "${1:?scenario}" in
  trust)
    install -m644 "${2:?key file}" /etc/pki/rpm-gpg/RPM-GPG-KEY-basalt-lab
    k="gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-basalt file:///etc/pki/rpm-gpg/RPM-GPG-KEY-basalt-lab"
    printf '%s\n' '# Lab only: the lab copies of the driver channels are signed by a throwaway lab key.' \
      '[basalt-nonfree]' "$k" '[basalt-nonfree-testing]' "$k" > /etc/dnf/repos.override.d/90-basalt-lab.repo
    exit 0 ;;
  unpublished-offer) nf=$L/none; nft=$L/full ;;
  unpublished) nf=$L/none; nft=$L/none ;;
  unreachable) nf=http://10.0.2.2:1/x; nft=$L/none ;;
  missing) nf=$L/missing; nft=$L/none ;;
  nomodule) nf=$L/nomodule; nft=$L/none ;;
  newer) nf=$L/newer; nft=$L/none ;;
  testing-full) nf=$L/none; nft=$L/full ;;
  *) echo "unknown scenario" >&2; exit 2 ;;
esac
echo "$nf" > /etc/dnf/vars/basalt_nonfree_url
echo "$nft" > /etc/dnf/vars/basalt_nonfree_testing_url
echo "scenario $1: basalt-nonfree $nf, basalt-nonfree-testing $nft"
