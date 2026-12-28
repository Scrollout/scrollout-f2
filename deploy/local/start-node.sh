#!/bin/sh
# Starts the K3s node. The packet filter is active before the first port opens.
set -eu
export PATH="${PATH}:/bin/aux"

mount --make-rshared /
mkdir -p /var/lib/f2/settings-copy /var/lib/f2/mail-queue /var/lib/f2/database
sh /etc/f2/firewall.sh

# K3s writes lines such as "I1228 12:51:13.666198    1 a.go:1] text", and has no setting for the time. This removes it.
# K3s must be the first process of the container, so its output goes through a pipe with a name.
mkfifo /run/k3s-log
awk '/^[IWEF][0-9][0-9][0-9][0-9] [0-9][0-9]:[0-9][0-9]:[0-9][0-9]\.[0-9]+ / { sub(/ [0-9:.]+ +/, " "); sub(/[0-9]+/, "") } { print; fflush() }' </run/k3s-log &
exec k3s server >/run/k3s-log 2>&1
