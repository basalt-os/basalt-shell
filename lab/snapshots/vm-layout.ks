# Lab VM for the Snapshots page, laid out like a daily Basalt machine:
# UEFI, /boot/efi vfat, /boot ext4 (kernels outside the snapshots), root and
# data subvolumes on btrfs, /home on a LUKS2 ext4 volume opened by a key file.
text
lang en_US.UTF-8
keyboard us
timezone America/Sao_Paulo --utc
network --bootproto=dhcp --hostname=basalt-snap2
# Only the release repository: the kernel installed is the release one, so a
# kernel update can be installed later.
url --mirrorlist=https://mirrors.fedoraproject.org/mirrorlist?repo=fedora-44&arch=x86_64
rootpw --plaintext @PASSWORD@
user --name=basalt --groups=wheel --password=@PASSWORD@ --plaintext
sshkey --username=root "@SSH_PUBLIC_KEY@"
sshkey --username=basalt "@SSH_PUBLIC_KEY@"
selinux --enforcing
firstboot --disable
zerombr
clearpart --all --initlabel --disklabel=gpt
bootloader --timeout=3
part /boot/efi --fstype=efi --size=600
part /boot --fstype=ext4 --size=1024
part /home --fstype=ext4 --size=3000 --encrypted --luks-version=luks2 --passphrase=@PASSWORD@
part btrfs.01 --fstype=btrfs --size=8000 --grow
btrfs none --label=basalt btrfs.01
btrfs / --subvol --name=root LABEL=basalt
btrfs /var/log --subvol --name=var_log LABEL=basalt
btrfs /var/cache --subvol --name=var_cache LABEL=basalt
btrfs /var/tmp --subvol --name=var_tmp LABEL=basalt
btrfs /var/lib/containers --subvol --name=var_lib_containers LABEL=basalt
btrfs /srv --subvol --name=srv LABEL=basalt
poweroff
%packages
@core
btrfs-progs
snapper
jq
openssh-server
%end
%post --log=/root/ks-post.log
set -x
dev=$(blkid -t TYPE=crypto_LUKS -o device | head -1)
uuid=$(blkid -s UUID -o value "$dev")
install -d -m 0700 /etc/cryptsetup-keys.d
dd if=/dev/urandom of=/etc/cryptsetup-keys.d/luks-$uuid.key bs=64 count=1
chmod 0400 /etc/cryptsetup-keys.d/luks-$uuid.key
printf %s "@PASSWORD@" | cryptsetup luksAddKey --key-file=- "$dev" /etc/cryptsetup-keys.d/luks-$uuid.key
sed -i "s|^luks-$uuid UUID=$uuid none.*|luks-$uuid UUID=$uuid /etc/cryptsetup-keys.d/luks-$uuid.key|" /etc/crypttab
cat /etc/crypttab /etc/fstab
systemctl enable sshd
%end
