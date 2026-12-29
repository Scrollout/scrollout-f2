#!/usr/bin/env bash
# Checks one Go module, or runs only the tests of some packages: tools/check-go.sh <module> [<package>...]
# With MUTATIONS=all, or MUTATIONS=<commit> for the lines that are new since then, it runs the mutation check.
# A module with a database gets its own PostgreSQL for the time of the check.
set -euo pipefail

module=$1
shift
root=$(cd "$(dirname "$0")/.." && pwd)
name="f2-check-${module}-$$"
user=$(id -u)
group=$(id -g)
args=(--rm -u "${user}:${group}" -v "${root}:/src" -v "${root}/.cache/go:/cache" -w "/src/${module}"
  -e HOME=/cache -e GOPATH=/cache/gopath -e GOCACHE=/cache/build -e GOLANGCI_LINT_CACHE=/cache/lint
  -e GOFLAGS=-modcacherw -e "TEST=${TEST:-}")

# The server or the network is absent if its start failed.
cleanup() {
  docker rm -fv "${name}" >/dev/null 2>&1 || true
  docker network rm "${name}" >/dev/null 2>&1 || true
}

if [[ -d "${root}/${module}/db/migrations" ]]; then
  trap cleanup EXIT
  docker network create "${name}" >/dev/null
  # Only this network reaches the server, and it has no data. So it needs no password.
  # The mutation check runs the tests several times at the same moment.
  docker run -d --name "${name}" --network "${name}" --tmpfs /var/lib/postgresql \
    -v "${root}/deploy/chart/files/postgresql/10-databases.sql:/docker-entrypoint-initdb.d/10-databases.sql:ro" \
    -e POSTGRES_HOST_AUTH_METHOD=trust "${POSTGRES_IMAGE:?}" -c max_connections=1000 >/dev/null
  # The test server of the image listens on TCP only after its setup.
  timeout 60 bash -c "until docker exec ${name} pg_isready -q -h 127.0.0.1; do sleep 0.2; done"
  args+=(--network "${name}" -e "F2_TEST_POSTGRES=postgres://postgres@${name}:5432/postgres?sslmode=disable")
fi

script=check-go-module.sh
if [[ -n ${MUTATIONS:-} ]]; then
  script=check-mutations.sh
  if [[ ${MUTATIONS} == all ]]; then
    set --
  else
    # In a submodule, the folder of Git is outside this folder.
    git_folder=$(git -C "${root}" rev-parse --absolute-git-dir)
    commit=$(git -C "${root}" rev-parse --verify "${MUTATIONS}^{commit}")
    args+=(-v "${git_folder}:/git:ro" -e GIT_DIR=/git -e GIT_WORK_TREE=/src -e GIT_OPTIONAL_LOCKS=0)
    set -- "${commit}"
  fi
fi
docker run "${args[@]}" "${GO_IMAGE:?}" bash "/src/tools/${script}" "$@"
