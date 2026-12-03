#!/bin/bash
# Install the shell from a build of the source tree into the lab VM, at the
# packages' paths (development only; run as root in the VM):
#   dev-install.sh SRC_DIR BUILD_DIR
# BUILD_DIR holds the programs `make build` writes.
set -euo pipefail
src=${1:?source tree}
build=${2:?build directory}
make -s -C "$src" install BUILD="$build" PREFIX=/usr SYSCONFDIR=/etc LIBEXECDIR=/usr/libexec POLKITDIR=/usr/share/polkit-1 >/dev/null
systemd-tmpfiles --create /usr/lib/tmpfiles.d/basalt-greeter.conf
restorecon -R /usr/bin/basalt-shelld /usr/bin/basalt-shell /usr/libexec/basalt-shell /usr/libexec/basalt-greeter /usr/share/basalt-shell /usr/share/basalt-greeter /var/lib/basalt-greeter /run/basalt-greeter /var/cache/basalt-greeter 2>/dev/null || :
echo "installed from $src"
