#!/bin/bash
# Inside the container of make-repos.sh (lab/drivers).
set -euo pipefail
owner=$1
dnf -q -y install createrepo_c gnupg2 dnf5-plugins >/dev/null
mkdir -p /w/pool
curl -fsSL https://obpkg.org/keys/openbasalt-release-key.asc -o /tmp/release.asc
dnf -q -y download --repofrompath=nft,https://obpkg.org/basalt-nonfree-testing/44/x86_64/ --repo=nft \
  --setopt=nft.gpgcheck=1 --setopt=nft.repo_gpgcheck=1 --setopt=nft.gpgkey=file:///tmp/release.asc --destdir /w/pool '*'
# The kmod-nvidia-open that follows the previous kernel too (dnf download
# takes only the newest): the no-module and kernel-newer variants need it.
curl -fsSL -o /w/pool/kmod-nvidia-open-595.104.02-7.3.4.200.1.fc44.x86_64.rpm \
  https://obpkg.org/basalt-nonfree-testing/44/x86_64/kmod-nvidia-open-595.104.02-7.3.4.200.1.fc44.x86_64.rpm
rpm --import /tmp/release.asc
if rpm -K /w/pool/*.rpm | grep -v "digests signatures OK"; then echo "a package failed its signature check" >&2; exit 1; fi
export GNUPGHOME=/w/gpg
mkdir -p -m700 "$GNUPGHOME"
if [ ! -s /w/RPM-GPG-KEY-basalt-lab ]; then
  gpg -q --batch --passphrase '' --quick-gen-key "Basalt drivers UI lab key (throwaway) <lab@invalid>" rsa3072 sign 30d
  gpg -q --armor --export > /w/RPM-GPG-KEY-basalt-lab
fi
mk() { # mk NAME EXCLUDE_REGEX
  local d=/w/$1/44/x86_64 f b
  rm -rf "/w/$1"
  mkdir -p "$d"
  for f in /w/pool/*.rpm; do
    b=$(basename "$f")
    if [ -n "$2" ] && echo "$b" | grep -Eq "$2"; then continue; fi
    ln "$f" "$d/$b"
  done
  createrepo_c -q "$d"
  gpg -q --batch --yes --detach-sign --armor "$d/repodata/repomd.xml"
  echo "$1: $(ls "$d"/*.rpm | wc -l) packages"
}
mk full ""
mk missing '^(nvidia-driver|basalt-nvidia)'
mk nomodule '^kmod-nvidia-open-(7\.3\.6-200|595\.104\.02-7\.3\.6\.)'
mk newer '^kmod-nvidia-open-595\.104\.02-7\.3\.6\.'
chown -R "$owner" /w
