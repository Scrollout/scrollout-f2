#!/usr/bin/env bash
# Checks one Go module, or runs only the tests of some packages: tools/check-go.sh <module> [<package>...]
# A module with a database gets its own PostgreSQL for the time of the check.
set -euo pipefail

module=$1
shift
root=$(cd "$(dirname "$0")/.." && pwd)
name="f2-check-$module-$$"
args=(--rm -u "$(id -u):$(id -g)" -v "$root:/src" -v "$root/.cache/go:/cache" -w "/src/$module"
  -e HOME=/cache -e GOPATH=/cache/gopath -e GOCACHE=/cache/build -e GOLANGCI_LINT_CACHE=/cache/lint
  -e GOFLAGS=-modcacherw -e "TEST=${TEST:-}")

cleanup() {
  docker rm -fv "$name" >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null 2>&1 || true
}

if [[ -d "$root/$module/db/migrations" ]]; then
  trap cleanup EXIT
  docker network create "$name" >/dev/null
  # Only this network reaches the server, and it has no data. So it needs no password.
  docker run -d --name "$name" --network "$name" --tmpfs /var/lib/postgresql \
    -v "$root/deploy/chart/files/postgresql/10-databases.sql:/docker-entrypoint-initdb.d/10-databases.sql:ro" \
    -e POSTGRES_HOST_AUTH_METHOD=trust "${POSTGRES_IMAGE:?}" >/dev/null
  # The test server of the image listens on TCP only after its setup.
  timeout 60 bash -c "until docker exec $name pg_isready -q -h 127.0.0.1; do sleep 0.2; done"
  args+=(--network "$name" -e "F2_TEST_POSTGRES=postgres://postgres@$name:5432/postgres?sslmode=disable")
fi

docker run "${args[@]}" "${GO_IMAGE:?}" bash /src/tools/check-go-module.sh "$@"
