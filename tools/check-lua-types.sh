#!/usr/bin/env bash
# Checks the types in the Lua files with lua-language-server. The rules are in .luarc.json.
# It finds a value of another type in a variable, a parameter or a result. It does not find arithmetic with a text, e.g. "3" * 4.
set -euo pipefail

version=3.19.4
checksum=a43117ea088ff99c5b312e57c2d491d5fe4d31c9014550778d95aee1e356a558
folder=/src/.cache/luals/${version}

echo "== lua: types"

if [[ ! -x ${folder}/bin/lua-language-server ]]; then
  archive=$(mktemp)
  curl --fail --silent --show-error --location --output "${archive}" \
    "https://github.com/LuaLS/lua-language-server/releases/download/${version}/lua-language-server-${version}-linux-x64.tar.gz"
  echo "${checksum}  ${archive}" | sha256sum --check --quiet
  mkdir -p "${folder}"
  tar --extract --gzip --file "${archive}" --directory "${folder}"
fi

# The program also reads each file below its folder, so it gets a copy without .cache and node_modules.
work=$(mktemp -d)
find . \( -name node_modules -o -name .cache \) -prune -o -name '*.lua' -exec cp --parents {} "${work}" \;
if ! output=$("${folder}/bin/lua-language-server" --check="${work}" --configpath=/src/.luarc.json --checklevel=Hint \
  --logpath="${work}/log" --check_format=pretty 2>&1); then
  echo "${output}" | tr '\r' '\n'
  exit 1
fi
