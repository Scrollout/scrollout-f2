#!/bin/bash
# Starts Postfix in the foreground. The configuration comes from the image. The name, the port and the addresses of the other services come from the environment.
set -euo pipefail

# An absent or empty value ends the start.
set_names_and_addresses() {
  postconf -e "myhostname=${F2_MAIL_NAME:?}" "f2_policy=${F2_POLICY:?}" "f2_socketmap=${F2_SOCKETMAP:?}" "f2_content_filter=${F2_CONTENT_FILTER:?}"
}

set_port() {
  sed --in-place "s/^smtp \\+inet /${F2_SMTP_PORT:?} inet /" /etc/postfix/master.cf
}

cp -a /usr/share/f2-postfix/. /etc/postfix/
# A new volume belongs to root.
chown postfix:postfix /var/lib/postfix
chmod 755 /var/lib/postfix /var/spool/postfix
set_names_and_addresses
set_port
# Kubernetes writes the time before each line, in the format of RFC 3339. The time of Postfix has another format, so it goes away.
# Some lines of the statistics also end with such a time, e.g. of `anvil` and `scache`. It is at most 10 minutes before the line.
# The end of the pod stops Postfix first, and sed then ends with the last line.
# The filter runs next to the program, and "exec" makes the program the first process of the container.
# "3" is the output of the container. Only the filter keeps it.
exec 3>&1
coproc FILTER {
  trap '' TERM
  exec sed --unbuffered --regexp-extended 's/^[A-Z][a-z]{2} [ 0-9][0-9] [0-9:]{8} //; /^[^ ]+ postfix\/[^ ]+: statistics: /s/( at)? [A-Z][a-z]{2} [ 0-9][0-9] [0-9:]{8}$//' >&3 3>&-
}
exec postfix start-fg >&"${FILTER[1]}" 3>&-
