#!/usr/bin/env bash
# Calculates the CRAP score of each module of the code. "make check-crap" writes the list of the files and the scripts in the YAML files
# into .cache/crap first. The tests run in a changed copy that records each decision, so the other checks can run at the same time.
set -euo pipefail
shopt -s inherit_errexit

root=$(cd "$(dirname "$0")/.." && pwd)
cd "${root}"
out=.cache/crap
user=$(id -u)
group=$(id -g)
as_user=(--rm -u "${user}:${group}")

step() { echo "== crap: $*"; }

# in_go <folder> <command>. The paths of the repository are the same as outside the container.
in_go() {
  docker run -i "${as_user[@]}" -v "${root}:${root}" -v "${root}/.cache/go:/cache" -w "$1" \
    -e HOME=/cache -e GOPATH=/cache/gopath -e GOCACHE=/cache/build -e GOFLAGS=-modcacherw "${GO_IMAGE:?}" "${@:2}"
}

# crapscore <folder> <arguments>
crapscore() { in_go "$1" "${root}/.cache/go/bin/crapscore" "${@:2}"; }

# in_node <measurement> <folder in its copy> <options of Node.js> <command>. Each program that the command starts gets the options too.
in_node() {
  docker run "${as_user[@]}" -v "${root}/$1:/crap" -v "${root}/.cache/npm:/cache" -w "/crap/tree/$2" -e "NODE_OPTIONS=$3" \
    -e HOME=/tmp -e npm_config_cache=/cache -e npm_config_update_notifier=false -e CRAP_PATHS=/crap/paths "${NODE_IMAGE:?}" "${@:4}"
}

# in_lua <measurement> <program in its copy>
in_lua() {
  docker run "${as_user[@]}" --network none -v "${root}/$1:/crap" -e CRAP_PATHS=/crap/paths -e "LUA_PATH=/crap/recorder/?.lua;;" \
    -e F2_RULES=/crap/tree/content-filter/local.d -e F2_SEED=1 --entrypoint rspamadm "${RSPAMD_IMAGE:?}" lua "/crap/tree/$2"
}

record=--import=/crap/recorder/recorder.js
run_typescript() { in_node "$1" . "${record}" node main.ts; }
run_javascript() { in_node "$1" . "${record}" node main.js; }
run_lua() { in_lua "$1" main.lua; }

# start <measurement> <name> <command>
# All commands run at the same time. The file with the name exists only after the command has passed.
start() {
  {
    "${@:3}"
    touch "$1/passed/$2"
  } >"${out}/logs/$2.txt" 2>&1 &
}

# measure_example <language>: the report must be the expected one, which people calculated by hand.
measure_example() {
  local folder="${out}/examples/$1" files recorders="$1_recorders[@]"
  cp -R "${checks}/crapscore/testdata/$1" "${folder}"
  # The files of a Go module are read-only. An example that crapscore refuses has no score.
  chmod -R u+w "${folder}"
  rm -r "${folder}/refused"
  files=$(cd "${folder}" && find . -type f -printf '%P\n')
  crapscore "${root}/${folder}" instrument --config crap.yaml --out out "${!recorders}" <<<"${files}"
  "run_$1" "${folder}/out"
  touch "${folder}/out/passed/examples"
  # Some examples are above the limit on purpose.
  crapscore "${root}/${folder}" report --config crap.yaml --in out --report-only
  diff "${folder}/expected.tsv" "${folder}/out/report.tsv"
}

# A fault in a recorder would give wrong scores for the code too, so the check ends here.
check_examples() {
  local language failed=0
  for language in typescript javascript lua; do start "${out}/examples" "${language}" measure_example "${language}"; done
  wait
  for language in typescript javascript lua; do
    if [[ ! -e ${out}/examples/passed/${language} ]]; then
      echo "The examples for ${language} do not have the expected scores:"
      sed 's/^== /-- /' "${out}/logs/${language}.txt"
      failed=1
    fi
  done
  return "${failed}"
}

# Without the empty TEST and MUTATIONS, settings of the caller would leave out tests.
go_tests() { CRAP_PATHS="${root}/${out}/paths" TEST='' MUTATIONS='' "${out}/tree/tools/check-go.sh" "$1" ./...; }

# node_tests <folder> <options of Node.js> <tests>. The copy has packages of its own, because check-node replaces the other ones.
node_tests() {
  in_node "${out}" "$1" '' npm ci --no-audit --no-fund --loglevel=error
  in_node "${out}" "$1" "$2" node --test --test-reporter=dot "$3"
}

step "recorders with the examples whose score is known"
checks=$(in_go "${root}/tools" go list -m -f '{{.Dir}}' github.com/Scrollout/scrollout-f2-shared/checks)
checks="${root}/.cache/go/${checks#/cache/}"
typescript_recorders=(--recorder "typescript=${root}/tools/crap/recorder.js" --recorder "typescript=${root}/tools/crap/chromium.js")
javascript_recorders=(--recorder "javascript=${root}/tools/crap/recorder.js" --recorder "javascript=${root}/tools/crap/chromium.js")
lua_recorders=(--recorder "lua=${root}/tools/crap/recorder.lua")
mkdir -p "${out}/logs" "${out}/examples/passed"
check_examples

step "copy of the code that records each decision"
crapscore "${root}" instrument --config crap.yaml --out "${out}" --scripts "${out}/scripts" \
  --recorder "go=${checks}/crapscore/recorder/recorder.go" "${typescript_recorders[@]}" "${javascript_recorders[@]}" "${lua_recorders[@]}" \
  <"${out}/files.txt"
# The copy uses the Go packages and the compiled code of the original.
mkdir "${out}/tree/.cache"
ln -s "${root}/.cache/go" "${out}/tree/.cache/go"

modules=(config-api smtp-access admin-ui log-filter)
for module in "${modules[@]}"; do start "${out}" "go-${module}" go_tests "${module}"; done
start "${out}" node-scripts node_tests tests/acceptance "${record} --import=/crap/recorder/chromium.js" "scripts/*.test.ts"
start "${out}" node-ignored-values node_tests tools/ignored-values "${record}" "*.test.ts"
for name in faulty random; do start "${out}" "lua-${name}" in_lua "${out}" "content-filter/tests/${name}.lua"; done
wait

# "== " starts a step of this check, so the text of another script must not have it.
for name in "${modules[@]/#/go-}" node-scripts node-ignored-values lua-faulty lua-random; do
  step "tests of the group ${name}"
  sed 's/^== /-- /' "${out}/logs/${name}.txt"
done

# The report names each group that failed. It writes the first line of this step.
crapscore "${root}" report --config crap.yaml --in "${out}" --report-only
