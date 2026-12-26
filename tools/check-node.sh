#!/usr/bin/env bash
# Runs in the Playwright container, in /src: contracts, style sheets, TypeScript and JavaScript.
set -euo pipefail

step() { echo "== node: $*"; }

step "install the packages of the lock files"
for directory in contracts admin-ui tests/acceptance; do
  (cd "$directory" && npm ci --no-audit --no-fund --loglevel=error)
done

step "contracts: format, build and comparison"
cp -R contracts /tmp/contracts
(cd /tmp/contracts && npx tsp format --check "*.tsp" && npm run --silent build)
for file in contracts/*.openapi.yaml; do
  diff -u "$file" "/tmp/$file" || {
    echo "$file does not match its TypeSpec source. Run: make contracts" >&2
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
PATH="$PWD/tests/acceptance/node_modules/.bin:$PATH" oxlint .
