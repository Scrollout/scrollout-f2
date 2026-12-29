#!/bin/bash
# Starts Rspamd in the foreground.
set -euo pipefail
# Rspamd has a time in its first line, before it reads its settings for the log. Its format is not RFC 3339, so it goes away.
exec /usr/bin/rspamd -f > >(
  trap '' TERM
  exec sed --unbuffered --regexp-extended 's/^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9:]{8} //'
) 2>&1
