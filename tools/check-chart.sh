#!/usr/bin/env bash
# Renders the Helm chart for a site with its own identity provider, and checks what this site needs.
set -euo pipefail
shopt -s inherit_errexit

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT

echo "== chart: with an own identity provider, and with Keycloak"
failed=0
chart="${root}/deploy/chart"
fail() { echo "$1" >&2; failed=1; }

images=()
for name in config-api smtp-access admin-ui keycloak mta-in content-filter; do images+=(--set "images.${name}=x"); done

# render <output> [<more values>...]: sets "rendered" to "yes", or to "no" if the chart refuses the values.
render() {
  local output=$1
  shift
  if helm template f2 "${chart}" --namespace f2 --values "${root}/deploy/local/values.yaml" "${images[@]}" "$@" \
    >"${output}" 2>"${work}/error"; then
    rendered=yes
  else
    rendered=no
  fi
}

# count <pattern> [<file>]: the number of lines with the pattern. "grep" ends with 1 for no line, and with 2 for a fault.
count() { grep -c -- "$1" "${@:2}" || [[ $? == 1 ]]; }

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
  render "${output}" "$@"
  if [[ ${rendered} == yes ]]; then
    fail "${fault}"
  elif ! grep -q "${text}" "${work}/error"; then
    fail "${other}: another error: $(<"${work}/error")"
  fi
}

own=(--set keycloak.enabled=false --set hosts.login= --set identityProvider.issuer=https://login.example.com/f2)
networks=(--set 'identityProvider.networks={192.0.2.0/24,2001:db8::/32}')

check_own_provider() {
  local part policy
  render "${work}/own" "${own[@]}" "${networks[@]}"
  if [[ ${rendered} == no ]]; then
    fail "own provider: $(<"${work}/error")"
    return
  fi
  if grep -nE '^ *(- )?(host|hosts|hostnames|dnsNames|hostname): .*""' "${work}/own"; then fail "own provider: an empty host name"; fi
  for part in admin-ui config-read config-write; do
    policy=$(document "${work}/own" NetworkPolicy "${part}-out-to-identity-provider")
    has "${policy}" "own provider: the policy of ${part} does not have" \
      "matchLabels: { app: \"${part}\" }" "policyTypes: [Egress]" "cidr: \"192.0.2.0/24\"" "cidr: \"2001:db8::/32\"" "port: 443 }"
  done
}

check_own_port() {
  local policy
  render "${work}/port" "${own[@]}" "${networks[@]}" --set identityProvider.port=8443
  if [[ ${rendered} == no ]]; then
    fail "own port: $(<"${work}/error")"
    return
  fi
  policy=$(document "${work}/port" NetworkPolicy admin-ui-out-to-identity-provider)
  [[ ${policy} == *"port: 8443 }"* ]] || fail "own port: the policy does not have it"
}

write_ca() { printf 'identityProvider:\n  certificateAuthority: |\n%s\n' "    ${2//$'\n'/$'\n    '}" >"$1"; }

# check_trust_of <part>: the part has the certificate of the company, and a new one restarts it.
check_trust_of() {
  local text other folder
  text=$(document "${work}/ca" Deployment "$1")
  other=$(document "${work}/other-ca" Deployment "$1")
  folder=$(sed -n '/^          name: trusted-certificates$/,/^        -/p' <<<"${text}")
  has "${folder}" "own CA: the folder of $1 does not have" \
    "secret: { name: test-ca, items: [{ key: tls.crt, path: test-ca.crt }] }" "configMap: { name: identity-provider-ca }"
  # Kubernetes replaces the pods only if their template changes. The programs read the folder only at their start.
  [[ ${text} != "${other}" ]] || fail "own CA: a new certificate does not restart $1"
}

# render_with_ca <certificate> <another certificate>: the outputs "ca" and "other-ca". It ends at the first one that the chart refuses.
render_with_ca() {
  local name
  write_ca "${work}/ca.yaml" "$1"
  write_ca "${work}/other-ca.yaml" "$2"
  for name in ca other-ca; do
    render "${work}/${name}" "${own[@]}" "${networks[@]}" --values "${work}/${name}.yaml"
    if [[ ${rendered} == no ]]; then
      fail "own CA: $(<"${work}/error")"
      return
    fi
  done
}

# The worker does not call the provider, so the certificate changes nothing there. It compares with the output of check_own_provider.
check_worker_without_ca() {
  local worker own_worker
  worker=$(document "${work}/ca" Deployment config-worker)
  own_worker=$(document "${work}/own" Deployment config-worker)
  if [[ -z ${worker} ]]; then fail "own CA: no Deployment config-worker"; fi
  [[ ${worker} == "${own_worker}" ]] || fail "own CA: it changes config-worker"
}

# A provider whose certificate comes from the CA of the company.
check_own_ca() {
  local part map company_ca='-----BEGIN CERTIFICATE-----
MIIBcompanyCA+/=
-----END CERTIFICATE-----'
  render_with_ca "${company_ca}" "${company_ca/company/another}"
  if [[ ${rendered} == no ]]; then return; fi
  map=$(document "${work}/ca" ConfigMap identity-provider-ca | sed 's/^ *//')
  [[ ${map} == *"${company_ca}"* ]] || fail "own CA: no ConfigMap has the certificate"
  for part in admin-ui config-read config-write; do check_trust_of "${part}"; done
  check_worker_without_ca
}

# No part needs a volume provider: each volume is a folder on a server that the values name.
check_volumes() {
  local volume claims own_claims
  render "${work}/volumes" --set postgresql.server=database-server
  if [[ ${rendered} == no ]]; then
    fail "volumes: $(<"${work}/error")"
    return
  fi
  volume=$(document "${work}/volumes" PersistentVolume f2-database-0)
  has "${volume}" "volumes: the volume of the database does not have" \
    "path: /var/lib/f2/database" "name: database-postgresql-0" 'values: ["database-server"]' "persistentVolumeReclaimPolicy: Retain"
  claims=$(count '^  volumeClaimTemplates:$' "${work}/volumes")
  own_claims=$(count '^        storageClassName: f2-local$' "${work}/volumes")
  if [[ ${claims} == 0 ]]; then fail "volumes: no claim"; fi
  [[ ${own_claims} == "${claims}" ]] || fail "volumes: a claim needs a volume provider"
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
# Without a cluster, helm always gives the number 1. So a copy of the chart sets another one at the start of each template.
check_release_id() {
  local proxy text found
  cp -R "${chart}" "${work}/release-chart"
  sed --in-place '1i {{- with set .Release "Revision" 7 }}{{ end }}' "${work}/release-chart/templates/"*.yaml
  chart="${work}/release-chart"
  render "${work}/release"
  chart="${root}/deploy/chart"
  if [[ ${rendered} == no ]]; then
    fail "release ID: $(<"${work}/error")"
    return
  fi
  for proxy in admin mail; do
    text=$(document "${work}/release" EnvoyProxy "${proxy}")
    found=$(count 'f2-release' <<<"${text}")
    if [[ ${found} != 1 ]] || ! grep -qE '^ {12}metadata: \{ annotations: \{ f2-release: "7" \} \}$' <<<"${text}"; then
      fail "proxy ${proxy}: its DaemonSet does not have the release ID, or its pods have it"
    fi
  done
}

# A proxy connects only to its own parts, to Envoy Gateway for its configuration, and to the cluster DNS for the address of Envoy Gateway.
# targets <file> <policy>: each target of the outgoing rules with its ports, e.g. "mta-in:25".
# Kubernetes allows each address for a rule without a target. A target that is not one part of F2 or of the cluster is "other".
targets() {
  document "$1" NetworkPolicy "$2" | yq '.spec.egress[]
    | ((.to // []) | map(.podSelector.matchLabels.app // .podSelector.matchLabels.k8s-app // .podSelector.matchLabels.control-plane // "other") | join("+"))
      + ((.ports // []) | map(":" + ([.port, .endPort] | map(select(.)) | join("-"))) | join(""))' |
    sed 's/^\(:.*\)\?$/each-address\1/' | sort | tr '\n' ' '
}
check_proxy_targets() {
  local policy wanted text found
  while read -r policy wanted; do
    text=$(document "$1" NetworkPolicy "${policy}")
    if [[ ${text} != *"policyTypes: [Ingress, Egress]"* ]]; then fail "${policy}: its outgoing traffic has no limit"; fi
    found=$(targets "$1" "${policy}")
    if [[ ${found% } != "${wanted}" ]]; then fail "${policy}: it can connect to: ${found:-nothing on a list}"; fi
  done <<'POLICIES'
mail-proxy envoy-gateway:18000 kube-dns:53:53 mta-in:25
admin-proxy admin-ui:8443 config-read:8443 config-write:8443 envoy-gateway:18000 keycloak:8443 kube-dns:53:53
POLICIES
}

# Kubernetes adds a new pod to the targets of a proxy a moment after its start. A part that is ready earlier gets no connection.
check_wait_behind_proxy() {
  local part probes wait
  for part in admin-ui config-read config-write keycloak mta-in; do
    probes=$(document "$1" Deployment "${part}")
    probes+=$(document "$1" StatefulSet "${part}")
    # On one line: the wait of another probe does not count.
    wait=$'readinessProbe: \\{[^\n]* initialDelaySeconds: 3[ ,]'
    # Keycloak needs many seconds for its start, so its other probes wait for the first one.
    if [[ ${part} == keycloak ]]; then wait='startupProbe:'; fi
    [[ ${probes} =~ ${wait} ]] || fail "${part}: it is ready before its proxy can reach it"
  done
}

# BCP 195: TLS from the first byte comes before a plain start with an upgrade. Both forms: environment of an own service, address of Keycloak.
check_database_tls() {
  local wanted found
  wanted=$(count 'name: PGSSLMODE\|sslmode=' "$1")
  found=$(count 'name: PGSSLNEGOTIATION, value: direct }\|[?&]sslNegotiation=direct' "$1")
  [[ ${wanted} -ge 6 && ${found} == "${wanted}" ]] || fail "database: ${found} of ${wanted} clients start with TLS"
}

# The admin proxy speaks HTTPS with each part behind it, and checks its certificate. Each target of a route needs a policy with its own name.
check_https_behind_proxy() {
  local part parts policy workload
  parts=$(sed -n 's/^      backendRefs: \[{ name: \([a-z-]*\), port: 8443 }\]$/\1/p' "$1" | sort -u)
  if grep -E '^      backendRefs: ' "$1" | grep -v 'port: 8443 }\]$'; then fail "a route to a part has no HTTPS"; fi
  [[ ${parts//$'\n'/ } == "admin-ui config-read config-write keycloak" ]] || fail "HTTPS: the routes go to: ${parts}"
  for part in ${parts}; do
    policy=$(document "$1" BackendTLSPolicy "${part}")
    has "${policy}" "HTTPS: the policy of ${part} does not have" \
      "targetRefs: [{ group: \"\", kind: Service, name: ${part} }]" "hostname: ${part}.f2.svc" "caCertificateRefs: [{ group: \"\", kind: Secret, name: service-ca }]"
    workload=$(document "$1" Deployment "${part}")
    has "${workload}" "HTTPS: the certificate of ${part} does not have" \
      "csi.cert-manager.io/issuer-name: service-ca" "csi.cert-manager.io/dns-names: ${part}.f2.svc" "csi.cert-manager.io/key-size: \"384\"" \
      "csi.cert-manager.io/key-usages: digital signature,server auth"
  done
  policy=$(document "$1" EnvoyProxy admin)
  has "${policy}" "HTTPS: the admin proxy does not have" 'backendTLS: { minVersion: "1.2", maxVersion: "1.3", ecdhCurves: [X25519MLKEM768, P-384] }'
  if grep -nE 'KC_HTTP_ENABLED|- \{ containerPort: 8080 \}' "$1"; then fail "HTTPS: Keycloak has a port without TLS"; fi
}

# The optional Keycloak is behind the admin proxy, so no part needs a way to an outside provider.
check_keycloak() {
  local certificate
  render "${work}/keycloak"
  if [[ ${rendered} == no ]]; then
    fail "Keycloak: $(<"${work}/error")"
    return
  fi
  if grep -n 'out-to-identity-provider' "${work}/keycloak"; then fail "Keycloak: a way to an outside provider"; fi
  certificate=$(document "${work}/keycloak" Certificate admin-hosts)
  [[ ${certificate} == *'"login.f2.test"'* ]] || fail "Keycloak: its name is not in the certificate"
  check_log_format "${work}/keycloak"
  check_proxy_targets "${work}/keycloak"
  check_wait_behind_proxy "${work}/keycloak"
  check_database_tls "${work}/keycloak"
  check_https_behind_proxy "${work}/keycloak"
}

# All words of a page come from a file of texts (FR-015). So other texts in this file give another page, and no word of the first one stays.
check_error_page_texts() {
  local file=files/error-pages/en.json page text texts
  render "${work}/texts"
  page=$(document "${work}/texts" BackendTrafficPolicy admin-ui)
  has "${page}" "error page: the page does not have" '<html lang=\"en\">' "<h1>This page is not available</h1><p>Try again in a moment.</p>" \
    "<title>The request is not correct (Scrollout F2)</title>"
  if [[ ! -f ${chart}/${file} ]]; then
    fail "error page: its texts are not in ${file}"
    return
  fi
  cp -R "${chart}" "${work}/chart"
  # Each value of the file, but not its keys.
  sed --in-place --regexp-extended 's/(: *")[^"]*"/\1changed-text"/' "${work}/chart/${file}"
  chart="${work}/chart"
  render "${work}/other-texts"
  chart="${root}/deploy/chart"
  page=$(document "${work}/other-texts" BackendTrafficPolicy admin-ui)
  has "${page}" "error page: another text does not change" '<html lang=\"changed-text\">' "<title>changed-text (changed-text)</title>" \
    "<h1>changed-text</h1><p>changed-text</p>"
  texts=$(sed --regexp-extended --quiet 's/.*: *"([^"]{3,})".*/\1/p' "${chart}/${file}")
  while read -r text; do
    [[ ${page} != *">${text}"* ]] || fail "error page: a text is in the template too: ${text}"
  done <<<"${texts}"
}

check_own_provider
check_own_port
check_error_page_texts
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
check_release_id

exit "${failed}"
