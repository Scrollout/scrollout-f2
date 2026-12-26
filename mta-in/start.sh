#!/bin/sh
# Starts Postfix in the foreground. The configuration comes from the image, and only the name comes from the site.
set -eu
cp -a /usr/share/f2-postfix/. /etc/postfix/
# A new volume belongs to root.
chown postfix:postfix /var/lib/postfix
chmod 755 /var/lib/postfix /var/spool/postfix
postconf -e "myhostname=${F2_MAIL_NAME:?}"
exec postfix start-fg
