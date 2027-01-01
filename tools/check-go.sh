#!/usr/bin/env bash
# Checks one Go module, or runs only the tests of some packages: tools/check-go.sh <module> [<package>...]
# With MUTATIONS=all, or MUTATIONS=<commit> for the lines that are new since then, it runs the mutation check.
# A module with a database gets its own PostgreSQL for the time of the check.
# With CRAP_PATHS=<absolute folder>, the tests of a changed copy write their rows into this folder, see tools/check-crap.sh.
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

# start_database: only for a module with a database. It adds the address to "args".
start_database() {
  if [[ ! -d "${root}/${module}/db/migrations" ]]; then return; fi
  export F2_ROLES="${root}/deploy/chart/files/postgresql/10-databases.sql"
  compose=(docker compose --progress quiet --project-name "${name}" --file "${root}/tools/postgres.yaml")
  trap '"${compose[@]}" down --volumes --timeout 1 >/dev/null 2>&1' EXIT
  "${compose[@]}" up --detach --wait --wait-timeout 60 --quiet-pull
  args+=(--network "${name}_default" -e "F2_TEST_POSTGRES=postgres://postgres@postgresql:5432/postgres?sslmode=disable")
}

# use_mutations <all or commit>: changes "script", "arguments" and "args" for the mutation check.
use_mutations() {
  local git_folder commit
  script=check-mutations.sh
  arguments=()
  if [[ $1 == all ]]; then return; fi
  # In a submodule, the folder of Git is outside this folder.
  git_folder=$(git -C "${root}" rev-parse --absolute-git-dir)
  commit=$(git -C "${root}" rev-parse --verify "$1^{commit}")
  args+=(-v "${git_folder}:/git:ro" -e GIT_DIR=/git -e GIT_WORK_TREE=/src -e GIT_OPTIONAL_LOCKS=0)
  arguments=("${commit}")
}

start_database

if [[ -n ${CRAP_PATHS:-} ]]; then args+=(-v "${CRAP_PATHS}:/crap" -e CRAP_PATHS=/crap); fi

script=check-go-module.sh
arguments=("$@")
if [[ -n ${MUTATIONS:-} ]]; then use_mutations "${MUTATIONS}"; fi
docker run "${args[@]}" "${GO_IMAGE:?}" bash "/src/tools/${script}" "${arguments[@]}"
