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
  awk -v kind="kind: $2" -v name="  name: $3" 'BEGIN { RS = "\n---\n"; FS = "\n" } {
    found = 0
    for (i = 1; i <= NF; i++) if ($i == kind || $i == name) found++
    if (found == 2) print
  }' "$1"
}

# has <object> <fault> <text>...: the object has each text.
has() {
  local object=$1 fault=$2 wanted
  shift 2
  for wanted in "$@"; do
    [[ ${object} == *"${wanted}"* ]] || fail "${fault}: ${wanted}"
  done
}

# refuses <output> <fault> <other fault> <text> [<more values>...]: the chart refuses these values, and its error has the text.
refuses() {
  local output=$1 fault=$2 other=$3 text=$4
  shift 4
  if render "${output}" "$@"; then
    fail "${fault}"
  elif ! grep -q "${text}" "${work}/error"; then
    fail "${other}: another error: $(<"${work}/error")"
  fi
}

own=(--set keycloak.enabled=false --set hosts.login= --set identityProvider.issuer=https://login.example.com/f2)
networks=(--set 'identityProvider.networks={192.0.2.0/24,2001:db8::/32}')

check_own_provider() {
  local part
  if ! render "${work}/own" "${own[@]}" "${networks[@]}"; then
    fail "own provider: $(<"${work}/error")"
    return
  fi
  if grep -nE '^ *(- )?(host|hosts|hostnames|dnsNames|hostname): .*""' "${work}/own"; then fail "own provider: an empty host name"; fi
  for part in admin-ui config-read config-write; do
    has "$(document "${work}/own" NetworkPolicy "${part}-out-to-identity-provider")" "own provider: the policy of ${part} does not have" \
      "matchLabels: { app: \"${part}\" }" "policyTypes: [Egress]" "cidr: \"192.0.2.0/24\"" "cidr: \"2001:db8::/32\"" "port: 443 }"
  done
}

check_own_port() {
  if ! render "${work}/port" "${own[@]}" "${networks[@]}" --set identityProvider.port=8443; then
    fail "own port: $(<"${work}/error")"
    return
  fi
  [[ $(document "${work}/port" NetworkPolicy admin-ui-out-to-identity-provider) == *"port: 8443 }"* ]] || fail "own port: the policy does not have it"
}

write_ca() { printf 'identityProvider:\n  certificateAuthority: |\n%s\n' "    ${2//$'\n'/$'\n    '}" >"$1"; }

# check_trust_of <part>: the part has the certificate of the company, and a new one restarts it.
check_trust_of() {
  local text
  text=$(document "${work}/ca" Deployment "$1")
  has "$(sed -n '/^          name: trusted-certificates$/,/^        -/p' <<<"${text}")" "own CA: the folder of $1 does not have" \
    "secret: { name: test-ca, items: [{ key: tls.crt, path: test-ca.crt }] }" "configMap: { name: identity-provider-ca }"
  # Kubernetes replaces the pods only if their template changes. The programs read the folder only at their start.
  [[ ${text} != "$(document "${work}/other-ca" Deployment "$1")" ]] || fail "own CA: a new certificate does not restart $1"
}

# A provider whose certificate comes from the CA of the company. It compares with the output of check_own_provider.
check_own_ca() {
  local part company_ca='-----BEGIN CERTIFICATE-----
MIIBcompanyCA+/=
-----END CERTIFICATE-----'
  write_ca "${work}/ca.yaml" "${company_ca}"
  write_ca "${work}/other-ca.yaml" "${company_ca/company/another}"
  if ! render "${work}/ca" "${own[@]}" "${networks[@]}" --values "${work}/ca.yaml" ||
    ! render "${work}/other-ca" "${own[@]}" "${networks[@]}" --values "${work}/other-ca.yaml"; then
    fail "own CA: $(<"${work}/error")"
    return
  fi
  [[ $(document "${work}/ca" ConfigMap identity-provider-ca | sed 's/^ *//') == *"${company_ca}"* ]] || fail "own CA: no ConfigMap has the certificate"
  for part in admin-ui config-read config-write; do check_trust_of "${part}"; done
  [[ $(document "${work}/ca" Deployment config-worker) == "$(document "${work}/own" Deployment config-worker)" ]] || fail "own CA: it changes config-worker"
}

# No part needs a volume provider: each volume is a folder on a server that the values name.
check_volumes() {
  local claims
  if ! render "${work}/volumes" --set postgresql.server=database-server; then
    fail "volumes: $(<"${work}/error")"
    return
  fi
  has "$(document "${work}/volumes" PersistentVolume f2-database-0)" "volumes: the volume of the database does not have" \
    "path: /var/lib/f2/database" "name: database-postgresql-0" 'values: ["database-server"]' "persistentVolumeReclaimPolicy: Retain"
  claims=$(grep -c '^  volumeClaimTemplates:$' "${work}/volumes")
  [[ $(grep -c '^        storageClassName: f2-local$' "${work}/volumes") == "${claims}" ]] || fail "volumes: a claim needs a volume provider"
}

# Envoy cannot write the time of its own messages in the format of RFC 3339. Kubernetes writes the correct time before each line.
# These parts of a log format have no time: thread, level, name of the logger, place in the code, and text.
check_log_format() {
  local proxies proxy format
  proxies=$(sed -n '/^kind: EnvoyProxy$/,/^spec:$/s/^  name: //p' "$1")
  if [[ -z ${proxies} ]]; then fail "no proxy"; fi
  for proxy in ${proxies}; do
    format=$(document "$1" EnvoyProxy "${proxy}" | sed -n 's/^  extraArgs: \["--log-format", "\(.*\)"\]$/\1/p')
    if [[ ${format} != *%v* ]]; then
      fail "proxy ${proxy}: no log format"
    elif [[ ${format} =~ %[^tlng#v] ]]; then
      fail "proxy ${proxy}: the log format can have a time: ${format}"
    fi
  done
}

# The installation waits for this number, see install.sh. Only the DaemonSet has it: in its pods, each new release would restart them.
check_release_id() {
  local proxy text
  for proxy in admin mail; do
    text=$(document "$1" EnvoyProxy "${proxy}")
    if [[ $(grep -c 'f2-release' <<<"${text}") != 1 ]] || ! grep -qE '^ {12}metadata: \{ annotations: \{ f2-release: "1" \} \}$' <<<"${text}"; then
      fail "proxy ${proxy}: its DaemonSet does not have the release ID, or its pods have it"
    fi
  done
}

# A proxy connects only to its own parts, to Envoy Gateway for its configuration, and to the cluster DNS for the address of Envoy Gateway.
# targets <file> <policy>: each target of the outgoing rules with its ports, e.g. "mta-in:25".
targets() {
  document "$1" NetworkPolicy "$2" | awk '
    /^  egress:$/ { on = 1; next }
    on && /^    - to:/ { if (target) print target; target = "" }
    on && /ipBlock/ { target = target "ipBlock" }
    on && match($0, /(app|k8s-app|control-plane): "?[a-z-]+/) { name = substr($0, RSTART, RLENGTH); sub(/.*[ "]/, "", name); target = target name }
    on { rest = $0; while (match(rest, /port: [0-9]+/)) { target = target ":" substr(rest, RSTART + 6, RLENGTH - 6); rest = substr(rest, RSTART + RLENGTH) } }
    END { if (target) print target }' | sort | tr '\n' ' '
}
check_proxy_targets() {
  local policy wanted found
  while read -r policy wanted; do
    if [[ $(document "$1" NetworkPolicy "${policy}") != *"policyTypes: [Ingress, Egress]"* ]]; then fail "${policy}: its outgoing traffic has no limit"; fi
    found=$(targets "$1" "${policy}")
    if [[ ${found% } != "${wanted}" ]]; then fail "${policy}: it can connect to: ${found:-nothing on a list}"; fi
  done <<'POLICIES'
mail-proxy envoy-gateway:18000 kube-dns:53:53 mta-in:25
admin-proxy admin-ui:8080 config-read:8080 config-write:8080 envoy-gateway:18000 keycloak:8080 kube-dns:53:53
POLICIES
}

# Kubernetes adds a new pod to the targets of a proxy a moment after its start. A part that is ready earlier gets no connection.
check_wait_behind_proxy() {
  local part probes
  for part in admin-ui config-read config-write keycloak mta-in; do
    probes=$(document "$1" Deployment "${part}" && document "$1" StatefulSet "${part}")
    # Keycloak needs many seconds for its start, so its other probes wait for the first one.
    [[ ${probes} == *"initialDelaySeconds: 3"* || ${probes} == *"startupProbe:"* ]] || fail "${part}: it is ready before its proxy can reach it"
  done
}

# The optional Keycloak is behind the admin proxy, so no part needs a way to an outside provider.
check_keycloak() {
  if ! render "${work}/keycloak"; then
    fail "Keycloak: $(<"${work}/error")"
    return
  fi
  if grep -n 'out-to-identity-provider' "${work}/keycloak"; then fail "Keycloak: a way to an outside provider"; fi
  [[ $(document "${work}/keycloak" Certificate admin-hosts) == *'"login.f2.test"'* ]] || fail "Keycloak: its name is not in the certificate"
  check_log_format "${work}/keycloak"
  check_release_id "${work}/keycloak"
  check_proxy_targets "${work}/keycloak"
  check_wait_behind_proxy "${work}/keycloak"
}

check_own_provider
check_own_port
refuses "${work}/none" "own provider without its networks: the chart does not refuse it" "own provider without its networks" \
  'Set identityProvider.networks' "${own[@]}"
check_own_ca
if grep -n 'identity-provider-ca' "${work}/own"; then fail "public CA: the chart has a ConfigMap for another one"; fi
refuses "${work}/no-ca" "own CA: the chart does not refuse a value that is no certificate" "own CA, no certificate" \
  'Set identityProvider.certificateAuthority' "${own[@]}" "${networks[@]}" --set identityProvider.certificateAuthority=/etc/ssl/ca.crt
check_volumes
refuses "${work}/no-server" "no server for the database: the chart does not refuse it" "no server for the database" \
  'Set postgresql.server' --set postgresql.server=
check_keycloak

if ((failed)); then exit 1; fi
echo "== chart: with an own identity provider, and with Keycloak"
