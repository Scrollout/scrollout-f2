#!/usr/bin/env bash
# Runs in the test runner: run.sh [<part>].
set -euo pipefail
cd /tests

# The reports belong to the owner of the repository, not to root.
give_back() {
  local name
  for name in test-results playwright-report node_modules; do
    if [[ -e ${name} ]]; then chown -R --reference=package.json "${name}"; fi
  done
}
trap give_back EXIT

[[ -d node_modules ]] || npm ci --no-audit --no-fund --loglevel=error

# Programs and the browser check the certificates of the admin hosts with the test CA.
export NODE_EXTRA_CA_CERTS=/tmp/test-ca.crt
kubectl --namespace f2 get secret test-ca --output 'go-template={{index .data "tls.crt" | base64decode}}' >"${NODE_EXTRA_CA_CERTS}"
rm -rf "${HOME}/.pki/nssdb"
mkdir -p "${HOME}/.pki/nssdb"
certutil -d "sql:${HOME}/.pki/nssdb" -N --empty-password
certutil -d "sql:${HOME}/.pki/nssdb" -A -t C,, -n f2-test-ca -i "${NODE_EXTRA_CA_CERTS}"

if (($# > 0)); then
  npx playwright test --project="$1" --no-deps
else
  npx playwright test
fi
