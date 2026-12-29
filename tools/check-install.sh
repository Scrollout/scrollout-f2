#!/usr/bin/env bash
# Runs deploy/install.sh with false programs instead of a cluster, and checks what it prints at its end.
# So the test needs no system, and the real temporary account of a system stays.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT
mkdir "${work}/bin"

# One program with several names. FAKE_ACCOUNT says what Keycloak answers.
# FAKE_IMAGE: the name of each image in the values file.
# FAKE_VALUES: `broken` if nobody can read the values of the release.
# FAKE_PROXY: `old` for a proxy without its new settings, `stuck` for one that does not get ready.
cat >"${work}/bin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "${0##*/} $*" >>"${FAKE_CALLS}"
case "${0##*/} $*" in
  "helm status"*) exit 1 ;;
  "helm --namespace f2 get values "*) if [[ ${FAKE_VALUES:-} == broken ]]; then echo "no values" >&2; exit 1; fi ;;
  "jq --raw-output .keycloak.enabled") echo true ;;
  "jq --raw-output .hosts."*) echo "${2#.hosts.}.example" ;;
  "kubectl --namespace f2 exec deploy/keycloak "*)
    case "${FAKE_ACCOUNT}" in
      exists) echo '{ "realm" : "master" }' ;;
      absent) echo "Invalid user credentials [invalid_grant]" >&2; exit 1 ;;
      *) echo "Connection refused" >&2; exit 1 ;;
    esac ;;
  "jq --raw-output .revision") echo 7 ;;
  # The name of each image in the values file.
  "yq "*) echo "${FAKE_IMAGE-registry.example:5000/program:1}" ;;
  "kubectl --namespace envoy-gateway-system wait "*) if [[ ${FAKE_PROXY:-} == old ]]; then exit 1; fi ;;
  "kubectl --namespace envoy-gateway-system rollout status "*) if [[ ${FAKE_PROXY:-} == stuck ]]; then exit 1; fi ;;
  # E.g. another way to look for the account.
  "kubectl --namespace f2 exec "*) echo "not in this test" >&2; exit 1 ;;
  *) cat >/dev/null ;;
esac
FAKE
chmod +x "${work}/bin/helm"
for name in kubectl jq yq sha256sum; do ln -s helm "${work}/bin/${name}"; done

failed=0
fail() { echo "$1: $2" >&2; failed=1; }

# install <answer of Keycloak>: writes the output, and returns the exit code of the installation.
install() {
  : >"${work}/calls"
  env PATH="${work}/bin:${PATH}" FAKE_ACCOUNT="$1" FAKE_CALLS="${work}/calls" F2_KUBECTL="docker exec node kubectl" \
    bash "${root}/deploy/install.sh" values.yaml >"${work}/output" 2>&1 </dev/null
}

# has <case> <text>..., lacks <case> <text>...
has() { local text; for text in "${@:2}"; do grep -qF -- "${text}" "${work}/output" || fail "$1" "the output does not have: ${text}"; done; }
lacks() { local text; for text in "${@:2}"; do ! grep -qF -- "${text}" "${work}/output" || fail "$1" "the output has: ${text}"; done; }

always=("https://admin.example" "https://api.example" "https://login.example/admin" "For test systems only.")
account=("WARNING: The temporary account of Keycloak exists." "docker exec node kubectl --namespace f2 get secret keycloak-temporary-account")

check_with_account() {
  echo "== install: the output with the temporary account"
  install exists || fail "with the account" "the installation failed"
  has "with the account" "${always[@]}" "${account[@]}"
}

check_without_account() {
  echo "== install: the output without the temporary account"
  install absent || fail "without the account" "the installation failed"
  has "without the account" "${always[@]}"
  lacks "without the account" "temporary account" "keycloak-temporary-account"
}

# A silent end would hide that the account still exists.
check_no_answer() {
  echo "== install: no answer of Keycloak"
  if install broken; then fail "no answer" "the installation did not fail"; fi
  has "no answer" "Connection refused"
}

# Without the values, nobody knows if Keycloak is there. A normal end would hide the warning.
check_no_values() {
  echo "== install: nobody can read the values of the release"
  if FAKE_VALUES=broken install exists; then fail "no values" "the installation did not fail"; fi
  has "no values" "no values"
}

# Envoy Gateway replaces the pods only after the end of "helm upgrade". Until then, the old ones are ready.
check_proxies() {
  local calls state
  echo "== install: the proxies get their new settings"
  install absent || fail "proxies" "the installation failed"
  calls=$(sed -n '/^helm upgrade --install f2 /,$p' "${work}/calls" | grep -F -- "--namespace envoy-gateway-system" || true)
  [[ ${calls} =~ ^[^$'\n']*\ wait\ [^$'\n']*f2-release}=7\ [^$'\n']*$'\n'[^$'\n']*\ rollout\ status\ [^$'\n']*$ ]] ||
    fail "proxies" "no wait for the new settings, then for the pods: ${calls}"
  for state in old stuck; do
    if FAKE_PROXY=${state} install absent; then fail "proxy: ${state}" "the installation did not fail"; fi
    lacks "proxy: ${state}" "All parts are ready"
  done
}

# Without its own image, a platform program writes times in a wrong format. So a missing name must not stay silent.
check_images() {
  local name release value
  echo "== install: the platform programs get their own images"
  install absent || fail "images" "the installation failed"
  while read -r name release value; do
    if [[ -z ${name} || ${name} == "#" ]]; then continue; fi
    grep -qE "^helm upgrade --install ${release} .*--set-string ${value}.repository=registry.example:5000/program --set-string ${value}.tag=1( |$)" "${work}/calls" ||
      fail "images" "${release} does not get the image ${name}"
  done <"${root}/deploy/platform/images.txt"
  if FAKE_IMAGE="" install absent; then fail "no image" "the installation did not fail"; fi
  has "no image" "Set images.cert-manager-controller"
  lacks "no image" "All parts are ready"
}

check_with_account
check_without_account
check_no_answer
check_no_values
check_proxies
check_images

if ((failed)); then
  echo "The last output:" >&2
  cat "${work}/output" >&2
  exit 1
fi
