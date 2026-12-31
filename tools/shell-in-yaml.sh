#!/usr/bin/env bash
# Copies each shell script inside a YAML file into its own file, so that ShellCheck can read it: tools/shell-in-yaml.sh <new folder>
# It finds each text with the name "run", as in a workflow, and each list of the form [<shell>, <options>, -c, <script>], also with "-euc".
# It reads the Helm chart after "helm template", because a template is not YAML.
# In each new file, a comment has the line of the script in its YAML file. The check of the CRAP score needs it.
set -euo pipefail
shopt -s inherit_errexit

target=$1
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT

# Each script on one line: shell, options with "_" between them, line in the YAML file, and the script in Base64. A step of a workflow
# runs with "bash -e", and with "bash -eo pipefail" if it names this shell. A text after "|" or ">" starts on the next line.
# shellcheck disable=SC2016 # yq reads these names, not the shell.
scripts='
  {"literal": 1, "folded": 1} as $below
  | (.. | select(tag == "!!map") | select(.run | tag == "!!str") | .shell as $shell
    | ($shell // "bash") + " " + ({"bash": "-eo_pipefail"} | .[$shell // ""] // "-e")
      + " " + ((.run | line) + ($below[.run | style] // 0) | tostring) + " " + (.run | @base64)),
  (.. | select(tag == "!!seq" and length > 2) | select(.[0] | tostring | test("^(.*/)?(ba|da|a|k)?sh$")) | . as $list
    | [to_entries | .[] | select(.key > 0 and (.value | tostring | test("^-[a-z]*c$"))) | .key] | select(length > 0) | .[0] as $last
    | ($list | .[$last + 1]) as $script
    | ($list | .[0] | sub("^.*/", "")) + " " + ($list | .[1:$last + 1] | join("_"))
      + " " + (($script | line) + ($below[$script | style] // 0) | tostring) + " " + ($script | @base64))'

# write_script <shell> <options> <line> <script in Base64>
write_script() {
  # ShellCheck reads the options of the shell from "set". They are here without "-c".
  local options=${2//_/ }
  options=${options%c}
  options=${options% -}
  echo "#!/bin/$1"
  if [[ ${options} != - ]]; then echo "set ${options}"; fi
  echo "# line: $3"
  base64 -d <<<"$4"
}

# extract <YAML file> <its path in the repository> [<line of each script, if the YAML file is not the one of the repository>]
extract() {
  local lines shell options line script number=0
  lines=$(yq --yaml-fix-merge-anchor-to-spec --no-doc --unwrapScalar "${scripts}" "$1")
  while read -r shell options line script; do
    if [[ -z ${script} ]]; then continue; fi
    number=$((number + 1))
    mkdir -p "${target}/$2"
    write_script "${shell}" "${options}" "${3:-${line}}" "${script}" >"${target}/$2/${number}.sh"
  done <<<"${lines}"
}

rm -rf "${target}"
images=()
for name in config-api smtp-access admin-ui keycloak mta-in content-filter; do images+=(--set "images.${name}=x"); done
helm template f2 deploy/chart --values deploy/local/values.yaml "${images[@]}" --output-dir "${work}" >/dev/null

files=$(find . \( -name node_modules -o -name .cache -o -path ./deploy/chart/templates \) -prune -o \( -name '*.yaml' -o -name '*.yml' \) -print)
while read -r file; do extract "${file}" "${file#./}"; done <<<"${files}"
files=$(find "${work}" -name '*.yaml')
while read -r file; do extract "${file}" "deploy/chart/templates/${file##*/}" 1; done <<<"${files}"

if [[ ! -d ${target} ]]; then
  echo "no script in a YAML file to check" >&2
  exit 1
fi
