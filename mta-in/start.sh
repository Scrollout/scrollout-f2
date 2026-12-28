#!/bin/bash
# Starts Postfix in the foreground. The configuration comes from the image, and only the name comes from the site.
set -euo pipefail
cp -a /usr/share/f2-postfix/. /etc/postfix/
# A new volume belongs to root.
chown postfix:postfix /var/lib/postfix
chmod 755 /var/lib/postfix /var/spool/postfix
postconf -e "myhostname=${F2_MAIL_NAME:?}"
# Kubernetes writes the time before each line, in the format of RFC 3339. The time of Postfix has another format, so it goes away.
# Some lines of the statistics also end with such a time, e.g. of `anvil` and `scache`. It is at most 10 minutes before the line.
# The end of the pod stops Postfix first, and sed then ends with the last line.
exec postfix start-fg > >(
  trap '' TERM
  exec sed --unbuffered --regexp-extended 's/^[A-Z][a-z]{2} [ 0-9][0-9] [0-9:]{8} //; /^[^ ]+ postfix\/[^ ]+: statistics: /s/( at)? [A-Z][a-z]{2} [ 0-9][0-9] [0-9:]{8}$//'
)
