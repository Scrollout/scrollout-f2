#!/usr/bin/env bash
# Installs or updates Scrollout F2 on a Kubernetes cluster: install.sh <values file>...
# Needs: helm, kubectl, jq, yq, and KUBECONFIG for the cluster. It asks no question.
# A second run keeps all data, accounts and secrets.
set -euo pipefail
shopt -s inherit_errexit

here=$(cd "$(dirname "$0")" && pwd)
charts=${F2_CHART_CACHE:-$(mktemp -d)}
namespace=f2

files=("$@")
values=()
for file in "${files[@]}"; do values+=(--values "${file}"); done

say() { echo "==> $*"; }

# A stopped installation leaves a lock, and each later one would fail. Helm goes back to the release before it.
end_interrupted() {
  local release=$1 target=$2 state
  state=$(helm status "${release}" --namespace "${target}" --output json 2>/dev/null | jq --raw-output .info.status) || return 0
  case "${state}" in
    pending-install) helm uninstall "${release}" --namespace "${target}" --wait >/dev/null ;;
    pending-*) helm rollback "${release}" --namespace "${target}" >/dev/null ;;
    *) return 0 ;;
  esac
  say "The last installation of ${release} did not end. It starts again."
}

# Some platform programs write times in a wrong format. Their own images are in the values files of F2, next to those of F2.
# own_images <release>: prints the options of Helm for them, one on each line.
own_images() {
  local wanted=$1 name release value image
  while read -r name release value; do
    if [[ ${name} == "#" || ${release} != "${wanted}" ]]; then continue; fi
    # The last file with a value wins, as in Helm.
    image=$(yq eval-all ". as \$file ireduce ({}; . * \$file) | .images.\"${name}\" // \"\"" "${files[@]}")
    if [[ -z ${image} ]]; then
      echo "Set images.${name} in the values file. See deploy/platform/images.txt." >&2
      return 1
    fi
    # A tag of digits only stays a text.
    printf '%s\n' --set-string "${value}.repository=${image%:*}" --set-string "${value}.tag=${image##*:}"
  done <"${here}/platform/images.txt"
}

# Downloads one platform chart, compares its checksum, and installs it.
install_chart() {
  local wanted=$1 row release target chart version checksum file text images=()
  row=$(grep -E "^${wanted} " "${here}/platform/charts.txt")
  read -r release target chart version checksum <<<"${row}"
  file="${charts}/$(basename "${chart}")-${version}.tgz"
  if [[ ! -f "${file}" ]]; then
    if [[ "${chart}" == oci://* ]]; then
      helm pull "${chart}" --version "${version}" --destination "${charts}" >/dev/null 2>&1
    else
      helm pull "$(basename "${chart}")" --repo "$(dirname "${chart}")" --version "${version}" --destination "${charts}" >/dev/null
    fi
  fi
  echo "${checksum}  ${file}" | sha256sum -c >/dev/null 2>&1 || {
    echo "The chart ${chart} ${version} has a wrong checksum." >&2
    return 1
  }
  text=$(own_images "${release}")
  if [[ -n ${text} ]]; then mapfile -t images <<<"${text}"; fi
  end_interrupted "${release}" "${target}"
  helm upgrade --install "${release}" "${file}" --namespace "${target}" --create-namespace \
    --values "${here}/platform/values/${release}.yaml" "${images[@]}" --wait --timeout 10m >/dev/null
  say "${release} ${version} is ready"
}

install_mesh() {
  install_chart istio-base
  install_chart istiod
  install_chart istio-cni
  install_chart ztunnel
}

install_certificates() {
  install_chart cert-manager
  install_chart cert-manager-csi-driver &
  local driver=$!
  install_chart approver-policy
  wait "${driver}"
}

# The three groups do not depend on each other.
install_platform() {
  local pids=() pid
  install_mesh & pids+=($!)
  install_certificates & pids+=($!)
  install_chart envoy-gateway & pids+=($!)
  for pid in "${pids[@]}"; do wait "${pid}"; done
}

# Creates a Secret with a random value of 256 bits, only if it does not exist: <name> <key> [<more literals>]
create_secret() {
  local name=$1 key=$2 random
  shift 2
  if kubectl --namespace "${namespace}" get secret "${name}" >/dev/null 2>&1; then return; fi
  random=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
  # "printf" is a part of the shell, and the value goes through a pipe. So no process list shows it.
  printf '%s' "${random}" |
    kubectl --namespace "${namespace}" create secret generic "${name}" "$@" --from-file="${key}"=/dev/stdin >/dev/null
}

create_missing_secrets() {
  create_secret keycloak-temporary-account password --from-literal=username=temporary-admin
  create_secret admin-ui-client secret
  create_secret admin-ui-session-key key
}

# Envoy Gateway changes the proxies only after the end of "helm upgrade". Until then, the old ones are ready, and their gateways too.
# So this waits until both proxies have the number of the new release, and then until each pod is replaced.
# An old pod has 6 minutes to end its connections.
wait_for_proxies() {
  local revision proxies=(--selector "gateway.envoyproxy.io/owning-gateway-namespace=${namespace}")
  revision=$(helm get metadata f2 --namespace "${namespace}" --output json | jq --raw-output .revision)
  kubectl --namespace envoy-gateway-system wait daemonset "${proxies[@]}" \
    --for=jsonpath='{.metadata.annotations.f2-release}'="${revision}" --timeout=2m >/dev/null
  kubectl --namespace envoy-gateway-system rollout status daemonset "${proxies[@]}" --timeout=10m >/dev/null
}

kubectl create namespace "${namespace}" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
# The mesh encrypts the calls between all parts of F2.
kubectl label namespace "${namespace}" istio.io/dataplane-mode=ambient --overwrite >/dev/null

say "Installing the platform"
install_platform
create_missing_secrets

say "Installing Scrollout F2"
end_interrupted f2 "${namespace}"
helm upgrade --install f2 "${here}/chart" --namespace "${namespace}" "${values[@]}" --wait --wait-for-jobs --timeout 10m >/dev/null
kubectl --namespace "${namespace}" wait --for=condition=Programmed gateway --all --timeout=2m >/dev/null
wait_for_proxies
say "All parts are ready"

value() { helm --namespace "${namespace}" get values f2 --all --output json | jq --raw-output "$1"; }

# Keycloak has the account until a person deletes it. Its own tool tries to log in with it, through the API of Keycloak.
# The password stays in the container, and no list of processes shows it: the tool reads it from its environment.
# While the account exists, it also sets the time limits of the login pages of the realm "master" to 24 hours, as in the realm "f2".
# Keycloak gives no warning before their end (WCAG 2.2.1). It would create no temporary account if it imported a file for this realm.
# After a restart of the database, the first request of Keycloak can fail, because it uses a closed connection. So there are 3 tries,
# with random waits of 2 to 4 s, and then of 4 to 8 s.
# It sets "account" to "exists" or "absent".
prepare_first_login() {
  local answer try wait
  for try in 1 2 3; do
    ask_for_first_login
    if [[ -n ${account} ]]; then return; fi
    if ((try == 3)); then break; fi
    # In milliseconds.
    wait=$((try * 2000 + RANDOM % (try * 2000 + 1)))
    sleep "$(printf '%d.%03d' $((wait / 1000)) $((wait % 1000)))"
  done
  echo "Keycloak does not take the first settings with its temporary account: ${answer}" >&2
  return 1
}

# One try. It also sets "answer". Without a clear answer, "account" stays empty.
ask_for_first_login() {
  account=""
  # The variables have their values only in the container, so the shell there gets the commands as its input.
  if answer=$(kubectl --namespace "${namespace}" exec --stdin deploy/keycloak -- \
    env "SERVER=https://keycloak.${namespace}.svc:8443" sh 2>&1 <<'COMMANDS'
    set -eu
    # The tool of Keycloak reads a CA only from a file of Java. The file has no secret, so neither has its password.
    folder=$(mktemp -d)
    trap 'rm -rf "$folder"' EXIT
    export KC_CLI_TRUSTSTORE_PASSWORD=not-secret
    keytool -importcert -noprompt -alias service-ca -file /server-certificate/ca.crt \
      -keystore "$folder/ca.p12" -storepass "$KC_CLI_TRUSTSTORE_PASSWORD" 2>&1
    export KC_CLI_PASSWORD="$KC_BOOTSTRAP_ADMIN_PASSWORD" KC_OPTS="-Xmx64m -XX:+UseSerialGC"
    set -- --no-config --server "$SERVER" --truststore "$folder/ca.p12" --realm master --user "$KC_BOOTSTRAP_ADMIN_USERNAME"
    /opt/keycloak/bin/kcadm.sh update realms/master --set accessCodeLifespanLogin=86400 --set accessCodeLifespanUserAction=86400 "$@"
COMMANDS
  ); then
    account=exists
  elif [[ ${answer} == *invalid_grant* ]]; then
    account=absent
  fi
}

# Prints the address of Keycloak. While its temporary account exists, it also prints how to get it.
show_keycloak() {
  echo "Keycloak:      https://${login}/admin"
  prepare_first_login
  if [[ ${account} == exists ]]; then
    echo
    echo "WARNING: The temporary account of Keycloak exists. Create a named account, then delete the temporary one."
    echo "It logs in only at the address of Keycloak. The admin UI refuses it."
    echo "Show its name and password:"
    printf '  %s --namespace %s get secret keycloak-temporary-account --output %s\n' "${F2_KUBECTL:-kubectl}" "${namespace}" \
      "go-template='Username: {{base64decode .data.username}}{{\"\\n\"}}Password: {{base64decode .data.password}}{{\"\\n\"}}'"
  fi
}

# Each value has its own line, so a failure stops the installation. A text or a condition would hide it.
admin=$(value .hosts.admin)
api=$(value .hosts.api)
login=$(value .hosts.login)
has_keycloak=$(value .keycloak.enabled)

echo
echo "Admin UI:      https://${admin}"
echo "Settings API:  https://${api}"
if [[ ${has_keycloak} == true ]]; then show_keycloak; fi
echo
echo "WARNING: For test systems only. This version has no malware scan and no sender authentication."
