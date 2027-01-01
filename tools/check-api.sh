#!/usr/bin/env bash
# Compares each OpenAPI file with its older version and fails for a change that breaks a client: tools/check-api.sh [<commit>]
# Without a commit, it compares with the main branch on GitHub.
# A version 0.y.z can change in any way (SemVer 2.0.0, item 4), and so can a new major version. The change is then only in the log.
set -euo pipefail

cd "$(dirname "$0")/.."
name=${1:-origin/main}
commit=$(git rev-parse --verify --quiet "${name}^{commit}") || {
  echo "This repository does not have the commit ${name}. Run: git fetch origin" >&2
  exit 1
}
user=$(id -u)
group=$(id -g)
old=.cache/api
rm -rf "${old}"
mkdir -p "${old}/contracts"

# Prints the major version of a contract.
major='s/^  version: \([0-9][0-9]*\)\..*/\1/p'

echo "== api: oasdiff finds no change that breaks a client"
list=$(git ls-tree --name-only "${commit}" contracts/)
files=$(grep '\.openapi\.yaml$' <<<"${list}") || { echo "${name} has no OpenAPI file" >&2; exit 1; }
failed=0
for file in ${files}; do
  git show "${commit}:${file}" >"${old}/${file}"
  before=$(sed -n "${major}" "${old}/${file}")
  after=${before}
  result=0
  echo "${file}:"
  if [[ -f ${file} ]]; then
    after=$(sed -n "${major}" "${file}")
    docker run --rm -u "${user}:${group}" -v "${PWD}:/src:ro" -w /src --network none "${GO_IMAGE:?}" \
      .cache/go/bin/oasdiff breaking --allow-external-refs=false --fail-on WARN "${old}/${file}" "${file}" || result=$?
  else
    echo "The file is removed."
    result=1
  fi
  if [[ -z ${before} || -z ${after} ]]; then
    echo "The file has no version." >&2
    failed=1
  elif ((result > 1)); then
    echo "oasdiff cannot compare the files." >&2
    failed=1
  elif ((result == 1 && before == 0)); then
    echo "Permitted: the old version is 0.y.z."
  elif ((result == 1 && after > before)); then
    echo "Permitted: the new file has a higher major version."
  elif ((result == 1)); then
    echo "This change breaks clients of version ${before}. Keep the old form, or raise the major version." >&2
    failed=1
  fi
done
exit "${failed}"
