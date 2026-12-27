max_message = 50M;
# By default, the filter parses only the first 10 MiB of an HTML part. Both values are above message_size_limit of Postfix.
max_html_len = 50M;
# No sender is local: this server gets mail only from outside.
local_addrs = [];
# Longer than each single check, and shorter than milter_content_timeout of Postfix.
task_timeout = 10s;
# By default, a message passes with the score that it has at this moment, although some checks have no result.
soft_reject_on_timeout = true;
