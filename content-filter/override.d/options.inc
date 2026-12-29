# Only the pods of F2 are local. This server gets mail only from outside, also from private networks.
# A value in this folder replaces the default of Rspamd. A list in local.d would only be merged with it.
local_addrs = ["{= env.POD_NETWORK =}"];
