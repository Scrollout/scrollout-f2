#!/bin/bash
# Starts Rspamd in the foreground.
set -euo pipefail
# Rspamd has a time in its first line, before it reads its settings for the log. Its format is not RFC 3339, so it goes away.
# The filter runs next to the program, and "exec" makes the program the first process of the container.
# "3" is the output of the container. Only the filter keeps it.
exec 3>&1
coproc FILTER {
  trap '' TERM
  exec sed --unbuffered --regexp-extended 's/^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9:]{8} //' >&3 3>&-
}
exec /usr/bin/rspamd -f >&"${FILTER[1]}" 2>&1 3>&-
