#!/usr/bin/env bash
# Renders the Helm chart for a site with its own identity provider, and checks what this site needs.
set -euo pipefail
shopt -s inherit_errexit

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT

failed=0
fail() { echo "$1" >&2; failed=1; }

images=()
for name in config-api smtp-access admin-ui keycloak mta-in content-filter; do images+=(--set "images.${name}=x"); done

# render <output> [<more values>...]
render() {
  local output=$1
  shift
  helm template f2 "${root}/deploy/chart" --namespace f2 --values "${root}/deploy/local/values.yaml" "${images[@]}" "$@" \
    >"${output}" 2>"${work}/error"
}

# document <file> <kind> <name>: one object of the output.
document() {
  awk -v kind="kind: $2" -v name="  name: $3" 'BEGIN { RS = "---\n"; FS = "\n" } {
    found = 0
    for (i = 1; i <= NF; i++) if ($i == kind || $i == name) found++
    if (found == 2) print
  }' "$1"
}

own=(--set keycloak.enabled=false --set hosts.login= --set identityProvider.issuer=https://login.example.com/f2)
networks=(--set 'identityProvider.networks={192.0.2.0/24,2001:db8::/32}')

if render "${work}/own" "${own[@]}" "${networks[@]}"; then
  if grep -nE '^ *(- )?(host|hosts|hostnames|dnsNames|hostname): .*""' "${work}/own"; then fail "own provider: an empty host name"; fi
  for part in admin-ui config-read config-write; do
    policy=$(document "${work}/own" NetworkPolicy "${part}-out-to-identity-provider")
    for wanted in "matchLabels: { app: \"${part}\" }" "policyTypes: [Egress]" "cidr: \"192.0.2.0/24\"" "cidr: \"2001:db8::/32\"" "port: 443 }"; do
      [[ ${policy} == *"${wanted}"* ]] || fail "own provider: the policy of ${part} does not have: ${wanted}"
    done
  done
else
  fail "own provider: $(<"${work}/error")"
fi

if render "${work}/port" "${own[@]}" "${networks[@]}" --set identityProvider.port=8443; then
  [[ $(document "${work}/port" NetworkPolicy admin-ui-out-to-identity-provider) == *"port: 8443 }"* ]] || fail "own port: the policy does not have it"
else
  fail "own port: $(<"${work}/error")"
fi

if render "${work}/none" "${own[@]}"; then
  fail "own provider without its networks: the chart does not refuse it"
elif ! grep -q 'Set identityProvider.networks' "${work}/error"; then
  fail "own provider without its networks: another error: $(<"${work}/error")"
fi

# The optional Keycloak is behind the admin proxy, so no part needs a way to an outside provider.
if render "${work}/keycloak"; then
  if grep -n 'out-to-identity-provider' "${work}/keycloak"; then fail "Keycloak: a way to an outside provider"; fi
  [[ $(document "${work}/keycloak" Certificate admin-hosts) == *'"login.f2.test"'* ]] || fail "Keycloak: its name is not in the certificate"
else
  fail "Keycloak: $(<"${work}/error")"
fi

if ((failed)); then exit 1; fi
echo "== chart: with an own identity provider, and with Keycloak"
