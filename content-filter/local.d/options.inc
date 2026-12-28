max_message = 50M;
# By default, the filter parses only the first 10 MiB of an HTML part. Both values are above message_size_limit of Postfix.
max_html_len = 50M;
# Longer than each single check, and shorter than milter_content_timeout of Postfix.
task_timeout = 10s;
# By default, a message passes with the score that it has at this moment, although some checks have no result.
soft_reject_on_timeout = true;
# By default, the rules get only a sample of more than 1,024 links. Rspamd keeps at most 10,240.
# multimap.conf finds a message with more links than the rules read.
max_urls = 10240;
max_lua_urls = 10240;
