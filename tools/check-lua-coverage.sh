#!/usr/bin/env bash
# Measures which lines of the own rules of Rspamd the fast tests run: tools/check-lua-coverage.sh <image of Rspamd> <test>...
# LuaCov makes the tests slower. So this run has fewer random messages, and always the same ones.
set -euo pipefail

version=0.17.0
commit=b1f9eae400da976b93edb7f94cf5d05f538a0655
folder=.cache/luacov/${version}
image=$1
shift

if [[ ! -d ${folder} ]]; then
  user=$(id -u)
  group=$(id -g)
  docker run --rm -u "${user}:${group}" -v "${PWD}:/src" -w /src -e HOME=/tmp "${GO_IMAGE:?}" bash -euo pipefail -c '
    work=$(mktemp -d)
    git init --quiet "${work}"
    git -C "${work}" fetch --quiet --depth 1 https://github.com/lunarmodules/luacov.git "$1"
    git -C "${work}" checkout --quiet FETCH_HEAD
    mkdir -p "$2"
    cp -r "${work}/src" "${work}/LICENSE" "$2"' - "${commit}" "${folder}"
fi

output=$(docker run --rm --network none -v "${PWD}/content-filter:/src:ro" -v "${PWD}/${folder}:/luacov:ro" \
  -e F2_RULES=/src/local.d -e LUACOV=/luacov -e F2_TESTS="$*" -e F2_SEED=1 -e F2_COUNT=100 --entrypoint rspamadm "${image}" lua /src/tests/coverage.lua 2>&1) || {
  echo "${output}"
  exit 1
}
sed -n '/^no test runs line/p' <<<"${output}"
share=${output##*coverage: }
# One decimal, as for the other languages. The limit counts for the exact share.
rounded=$(LC_ALL=C printf '%.1f' "${share%\%}")
echo "== content-filter: coverage: ${rounded}% of the lines of Lua"
echo "== lua: the coverage reaches its limit"
tools/check-coverage.sh "${share}"
