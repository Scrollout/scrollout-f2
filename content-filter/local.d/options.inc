max_message = 50M;
# By default, the filter parses only the first 10 MiB of an HTML part, after its change to UTF-8. This change makes a text at most 4.5 times
# larger. So this value is above 4.5 times message_size_limit of Postfix.
max_html_len = 120M;
# Longer than each single check, and shorter than milter_content_timeout of Postfix.
# The largest messages need 6 to 12 s on a fast computer.
task_timeout = 30s;
# By default, a message passes with the score that it has at this moment, although some checks have no result.
soft_reject_on_timeout = true;
# By default, the rules get only a sample of more than 1,024 links. Rspamd keeps at most 10,240.
# multimap.conf finds a message with more links than the rules read.
max_urls = 10240;
max_lua_urls = 10240;
# By default, no other rule starts after the points reach the limit. So a later rule with points below zero could let the message pass.
check_all_filters = true;
# By default, Rspamd itself rejects GTUBE in a small text before all rules, also without the settings of the message.
# The rule F2_GTUBE finds it in each text.
gtube_patterns = "disable";
