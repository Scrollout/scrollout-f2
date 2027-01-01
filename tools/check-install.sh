#!/usr/bin/env bash
# Runs deploy/install.sh with false programs instead of a cluster, and checks what it prints at its end.
# So the test needs no system, and the real temporary account of a system stays.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT
mkdir "${work}/bin"

# write_program <name>: a false program with the code of the input. Each one writes its calls into FAKE_CALLS.
write_program() {
  cat >"${work}/bin/$1"
  chmod +x "${work}/bin/$1"
}

# FAKE_VALUES: `broken` if nobody can read the values of the release.
write_program helm <<'FAKE'
#!/usr/bin/env bash
echo "helm $*" >>"${FAKE_CALLS}"
case "$*" in
  "status"*) exit 1 ;;
  "--namespace f2 get values "*) if [[ ${FAKE_VALUES:-} == broken ]]; then echo "no values" >&2; exit 1; fi ;;
  *) cat >/dev/null ;;
esac
FAKE

# FAKE_ACCOUNT says what Keycloak answers.
# FAKE_PROXY: `old` for a proxy without its new settings, `stuck` for one that does not get ready.
write_program kubectl <<'FAKE'
#!/usr/bin/env bash
echo "kubectl $*" >>"${FAKE_CALLS}"

answer_of_keycloak() {
  case "${FAKE_ACCOUNT}" in
    exists) cat >>"${FAKE_CALLS}" ;;
    # The first connection to the database is closed.
    restarted) if [[ $(grep -c "exec --stdin deploy/keycloak " "${FAKE_CALLS}") == 1 ]]; then echo "[unknown_error]" >&2; exit 1; fi ;;
    absent) echo "Invalid user credentials [invalid_grant]" >&2; exit 1 ;;
    *) echo "Connection refused" >&2; exit 1 ;;
  esac
}

# The result of the comparison is the result of the program.
case "$*" in
  "--namespace f2 exec --stdin deploy/keycloak "*) answer_of_keycloak ;;
  "--namespace envoy-gateway-system wait "*) [[ ${FAKE_PROXY:-} != old ]] ;;
  "--namespace envoy-gateway-system rollout status "*) [[ ${FAKE_PROXY:-} != stuck ]] ;;
  # E.g. another way to look for the account.
  "--namespace f2 exec "*) echo "not in this test" >&2; exit 1 ;;
  *) cat >/dev/null ;;
esac
FAKE

write_program jq <<'FAKE'
#!/usr/bin/env bash
echo "jq $*" >>"${FAKE_CALLS}"
case "$*" in
  "--raw-output .keycloak.enabled") echo true ;;
  "--raw-output .hosts."*) echo "${2#.hosts.}.example" ;;
  "--raw-output .revision") echo 7 ;;
  *) cat >/dev/null ;;
esac
FAKE

# FAKE_IMAGE: the name of each image in the values file.
write_program yq <<'FAKE'
#!/usr/bin/env bash
echo "yq $*" >>"${FAKE_CALLS}"
echo "${FAKE_IMAGE-registry.example:5000/program:1}"
FAKE

for name in sha256sum sleep; do
  write_program "${name}" <<'FAKE'
#!/usr/bin/env bash
echo "${0##*/} $*" >>"${FAKE_CALLS}"
cat >/dev/null
FAKE
done

failed=0
fail() { echo "$1: $2" >&2; failed=1; }

# install <answer of Keycloak>: writes the output, and sets "result" to "complete" or "failed".
install() {
  : >"${work}/calls"
  if env PATH="${work}/bin:${PATH}" FAKE_ACCOUNT="$1" FAKE_CALLS="${work}/calls" F2_KUBECTL="docker exec node kubectl" \
    bash "${root}/deploy/install.sh" values.yaml >"${work}/output" 2>&1 </dev/null; then
    result=complete
  else
    result=failed
  fi
}

# ends <case> <result>: the last installation has this result.
ends() { [[ ${result} == "$2" ]] || fail "$1" "the installation is ${result}, and not $2"; }

# has <case> <text>..., lacks <case> <text>...
has() { local text; for text in "${@:2}"; do grep -qF -- "${text}" "${work}/output" || fail "$1" "the output does not have: ${text}"; done; }
lacks() { local text; for text in "${@:2}"; do ! grep -qF -- "${text}" "${work}/output" || fail "$1" "the output has: ${text}"; done; }

always=("https://admin.example" "https://api.example" "https://login.example/admin" "For test systems only.")
account=("WARNING: The temporary account of Keycloak exists." "docker exec node kubectl --namespace f2 get secret keycloak-temporary-account")

check_with_account() {
  echo "== install: the output with the temporary account"
  install exists
  ends "with the account" complete
  has "with the account" "${always[@]}" "${account[@]}"
  # WCAG 2.2.1: Keycloak has no other place for the limits of its first realm.
  grep -qE "kcadm.sh update realms/master .*accessCodeLifespanLogin=86400 .*accessCodeLifespanUserAction=86400" "${work}/calls" ||
    fail "with the account" "the login pages of the realm master keep their short time limits"
}

check_without_account() {
  echo "== install: the output without the temporary account"
  install absent
  ends "without the account" complete
  has "without the account" "${always[@]}"
  lacks "without the account" "temporary account" "keycloak-temporary-account"
}

# After a restart of the database, the first request of Keycloak can fail.
check_restarted_database() {
  echo "== install: Keycloak answers only at the second try"
  install restarted
  ends "second try" complete
  has "second try" "${always[@]}" "${account[@]}"
}

# A silent end would hide that the account still exists.
check_no_answer() {
  local tries
  echo "== install: no answer of Keycloak"
  install broken
  ends "no answer" failed
  has "no answer" "Connection refused"
  tries=$(grep -c "exec --stdin deploy/keycloak " "${work}/calls")
  [[ ${tries} == 3 ]] || fail "no answer" "the installation does not try 3 times"
}

# The first wait is 2 to 4 s, and the second one 4 to 8 s. With a fixed wait, all callers would come back at the same moment.
check_waits() {
  local round calls waits=() different
  echo "== install: the waits between the tries are random and grow"
  for round in 1 2 3; do
    install broken
    calls=$(sed -n 's/^sleep //p' "${work}/calls")
    [[ ${calls//$'\n'/ } =~ ^([23]\.[0-9]{3}|4\.000)\ ([4-7]\.[0-9]{3}|8\.000)$ ]] ||
      fail "waits" "round ${round} does not have two growing waits: ${calls}"
    waits+=("${BASH_REMATCH[1]:-}")
  done
  different=$(printf '%s\n' "${waits[@]}" | sort -u | wc -l)
  ((different > 1)) || fail "waits" "each wait is the same: ${waits[*]}"
}

# Without the values, nobody knows if Keycloak is there. A normal end would hide the warning.
check_no_values() {
  echo "== install: nobody can read the values of the release"
  FAKE_VALUES=broken install exists
  ends "no values" failed
  has "no values" "no values"
}

# Envoy Gateway replaces the pods only after the end of "helm upgrade". Until then, the old ones are ready.
check_proxies() {
  local calls state
  echo "== install: the proxies get their new settings"
  install absent
  ends "proxies" complete
  calls=$(sed -n '/^helm upgrade --install f2 /,$ { /--namespace envoy-gateway-system/p }' "${work}/calls")
  [[ ${calls} =~ ^[^$'\n']*\ wait\ [^$'\n']*f2-release}=7\ [^$'\n']*$'\n'[^$'\n']*\ rollout\ status\ [^$'\n']*$ ]] ||
    fail "proxies" "no wait for the new settings, then for the pods: ${calls}"
  for state in old stuck; do
    FAKE_PROXY=${state} install absent
    ends "proxy: ${state}" failed
    lacks "proxy: ${state}" "All parts are ready"
  done
}

# Without its own image, a platform program writes times in a wrong format. So a missing name must not stay silent.
check_images() {
  local name release value
  echo "== install: the platform programs get their own images"
  install absent
  ends "images" complete
  while read -r name release value; do
    if [[ -z ${name} || ${name} == "#" ]]; then continue; fi
    grep -qE "^helm upgrade --install ${release} .*--set-string ${value}.repository=registry.example:5000/program --set-string ${value}.tag=1( |$)" "${work}/calls" ||
      fail "images" "${release} does not get the image ${name}"
  done <"${root}/deploy/platform/images.txt"
  FAKE_IMAGE="" install absent
  ends "no image" failed
  has "no image" "Set images.cert-manager-controller"
  lacks "no image" "All parts are ready"
}

check_with_account
check_without_account
check_restarted_database
check_no_answer
check_waits
check_no_values
check_proxies
check_images

if ((failed)); then
  echo "The last output:" >&2
  cat "${work}/output" >&2
  exit 1
fi
