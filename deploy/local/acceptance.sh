#!/usr/bin/env bash
# Runs all acceptance tests, or only some parts: acceptance.sh [<part> ...]. It starts the local system first, if it does not run.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "${root}"

if ! docker exec f2-node-1 kubectl --kubeconfig /kubeconfig/config --namespace f2 \
  wait --for=condition=Ready pod --field-selector=status.phase!=Succeeded --timeout=5s >/dev/null 2>&1; then
  deploy/local/start.sh
fi
docker exec f2-test-runner-1 bash /tests/run.sh "$@"
