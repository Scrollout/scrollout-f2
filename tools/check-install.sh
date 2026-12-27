#!/usr/bin/env bash
# Runs deploy/install.sh with false programs instead of a cluster, and checks what it prints at its end.
# So the test needs no system, and the real temporary account of a system stays.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT
mkdir "${work}/bin"

# One program with several names. FAKE_ACCOUNT says what Keycloak answers.
cat >"${work}/bin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "${0##*/} $*" >>"${FAKE_CALLS}"
case "${0##*/} $*" in
  "helm status"*) exit 1 ;;
  "jq --raw-output .keycloak.enabled") echo true ;;
  "jq --raw-output .hosts."*) echo "${2#.hosts.}.example" ;;
  "kubectl --namespace f2 exec deploy/keycloak "*)
    case "${FAKE_ACCOUNT}" in
      exists) echo '{ "realm" : "master" }' ;;
      absent) echo "Invalid user credentials [invalid_grant]" >&2; exit 1 ;;
      *) echo "Connection refused" >&2; exit 1 ;;
    esac ;;
  # E.g. another way to look for the account.
  "kubectl --namespace f2 exec "*) echo "not in this test" >&2; exit 1 ;;
  *) cat >/dev/null ;;
esac
FAKE
chmod +x "${work}/bin/helm"
for name in kubectl jq sha256sum; do ln -s helm "${work}/bin/${name}"; done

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

echo "== install: the output with the temporary account"
install exists || fail "with the account" "the installation failed"
has "with the account" "${always[@]}" "${account[@]}"

echo "== install: the output without the temporary account"
install absent || fail "without the account" "the installation failed"
has "without the account" "${always[@]}"
lacks "without the account" "temporary account" "keycloak-temporary-account"

# A silent end would hide that the account still exists.
echo "== install: no answer of Keycloak"
if install broken; then fail "no answer" "the installation did not fail"; fi
has "no answer" "Connection refused"

if ((failed)); then
  echo "The last output:" >&2
  cat "${work}/output" >&2
  exit 1
fi
