#!/bin/sh
# Drops all incoming traffic of the node that is not on this list.
# PREROUTING sees each packet before Kubernetes changes its address. INPUT does not see the ports of pods.
set -eu

filter() {
  command=$1
  "${command}" -t mangle -N F2-FILTER 2>/dev/null || "${command}" -t mangle -F F2-FILTER
  "${command}" -t mangle -A F2-FILTER -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
}

attach() {
  command=$1
  "${command}" -t mangle -A F2-FILTER -j DROP
  for interface in mail0 admin0; do
    "${command}" -t mangle -C PREROUTING -i "${interface}" -j F2-FILTER 2>/dev/null ||
      "${command}" -t mangle -A PREROUTING -i "${interface}" -j F2-FILTER
  done
}

allow() {
  interface=$1 address=$2 port=$3
  iptables -t mangle -A F2-FILTER -i "${interface}" -d "${address}" -p tcp --dport "${port}" -j RETURN
}

filter iptables
allow mail0 172.30.25.10 25
allow admin0 172.30.43.10 443
# The Kubernetes API, for the installation and the test runner.
allow admin0 172.30.43.10 6443
attach iptables

# No service uses IPv6 here. Neighbor Discovery and the errors of RFC 4890 stay open.
filter ip6tables
ip6tables -t mangle -A F2-FILTER -p icmpv6 -j RETURN
attach ip6tables
