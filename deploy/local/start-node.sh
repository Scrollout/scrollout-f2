#!/bin/sh
# Starts the K3s node. The packet filter is active before the first port opens.
set -eu
export PATH="${PATH}:/bin/aux"

mount --make-rshared /
mkdir -p /var/lib/f2/settings-copy /var/lib/f2/mail-queue
sh /etc/f2/firewall.sh

exec k3s server
