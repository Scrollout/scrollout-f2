#!/usr/bin/env bash
# Runs in the Playwright container, in /src: packages, contracts, style sheets, TypeScript, JavaScript, the recorder of the CRAP score,
# and the ignored values of Lua.
set -euo pipefail

step() { echo "== node: $*"; }

step "install the packages of the lock files"
for directory in contracts admin-ui tests/acceptance tools/ignored-values; do
  (cd "${directory}" && npm ci --no-audit --no-fund --loglevel=error)
done

step "known vulnerabilities of the packages: npm audit"
for directory in contracts admin-ui tests/acceptance tools/ignored-values; do
  (cd "${directory}" && npm audit --audit-level=low)
done

step "contracts: format, build and comparison"
cp -R contracts /tmp/contracts
(cd /tmp/contracts && npx tsp format --check "*.tsp" && npm run --silent build)
for file in contracts/*.openapi.yaml; do
  diff -u "${file}" "/tmp/${file}" || {
    echo "${file} does not match its TypeSpec source. Run: make contracts" >&2
    exit 1
  }
done

step "acceptance tests: tsc"
(cd tests/acceptance && npm run --silent types)

step "admin UI: Stylelint and tsc"
if compgen -G "admin-ui/static/*.css" >/dev/null; then
  (cd admin-ui && npm run --silent styles)
else
  echo "no style sheet yet"
fi
if compgen -G "admin-ui/static/*.js" >/dev/null; then
  (cd admin-ui && npm run --silent types)
else
  echo "no script yet"
fi

step "Oxlint"
PATH="${PWD}/tests/acceptance/node_modules/.bin:${PATH}" oxlint .

step "ignored values: tsc and tests of the check"
(cd tools/ignored-values && npm run --silent types && node --test --test-reporter=dot && npx ast-grep test --skip-snapshot-tests)

# The recorder uses the packages of the acceptance tests.
step "recorder of the CRAP score: tsc"
tests/acceptance/node_modules/.bin/tsc --noEmit --project tools/crap

step "ignored values: TypeScript and JavaScript"
node tools/ignored-values/check.ts tests/acceptance admin-ui tools/ignored-values tools/crap

step "ignored values: Lua"
lua_files=$(find . \( -name node_modules -o -name .cache \) -prune -o -name '*.lua' -print)
if [[ -z ${lua_files} ]]; then
  echo "no Lua file to check" >&2
  exit 1
fi
mapfile -t lua_list <<<"${lua_files}"
tools/ignored-values/node_modules/.bin/ast-grep scan --config tools/ignored-values/sgconfig.yml "${lua_list[@]}"

step "scripts of the admin UI: tests"
(cd tests/acceptance && node --test --test-reporter=dot "scripts/*.test.ts")

step "recorder of the CRAP score: tests in Node.js and in Chromium"
(cd tools/crap && node --test --test-reporter=dot)
