#!/usr/bin/env bash
# Runs in the Playwright container, in /src: packages, contracts, style sheets, TypeScript, JavaScript, and the ignored values of Lua.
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

step "contracts: Spectral"
(cd contracts && npx spectral lint --fail-severity=hint ./*.openapi.yaml)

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

step "ignored values: tsc and tests of the rules for Lua"
(cd tools/ignored-values && npm run --silent types && npx ast-grep test --skip-snapshot-tests)

step "ignored values: TypeScript and JavaScript"
node tools/ignored-values/check.ts tests/acceptance admin-ui tools/ignored-values

step "ignored values: Lua"
lua_files=$(find . \( -name node_modules -o -name .cache \) -prune -o -name '*.lua' -print)
if [[ -z ${lua_files} ]]; then
  echo "no Lua file to check" >&2
  exit 1
fi
mapfile -t lua_list <<<"${lua_files}"
tools/ignored-values/node_modules/.bin/ast-grep scan --config tools/ignored-values/sgconfig.yml "${lua_list[@]}"

step "fast tests of TypeScript and JavaScript"
# Only the scripts of the admin UI and the check for ignored values count. The other files are code of the acceptance tests.
node --test --experimental-test-coverage --test-coverage-include-all \
  --test-coverage-include="admin-ui/static/*.js" --test-coverage-include="tools/ignored-values/check.ts" \
  --test-reporter=spec --test-reporter-destination=stdout --test-reporter=lcov --test-reporter-destination=/tmp/coverage.lcov \
  "tests/acceptance/scripts/*.test.ts" tools/ignored-values/check.test.ts
share=$(awk -F: '$1 == "LF" { all += $2 } $1 == "LH" { run += $2 } END { if (!all) exit 1; printf "%.1f", 100 * run / all }' /tmp/coverage.lcov)
echo "== browser scripts and checker: coverage: ${share}% of the lines of TypeScript and JavaScript"
step "the coverage reaches its limit"
tools/check-coverage.sh "${share}%"
