#!/usr/bin/env bash
# Compares the images of the platform charts with deploy/platform/images.txt and log-filter/Dockerfile.
# After an update of a chart, an old program would otherwise stay in the own image, or a new program would have no log filter.
set -euo pipefail
shopt -s inherit_errexit

root=$(cd "$(dirname "$0")/.." && pwd)
platform="${root}/deploy/platform"
charts="${root}/.cache/charts"
mkdir -p "${charts}"

failed=0
fail() { echo "$1" >&2; failed=1; }

# chart_of <release>: downloads the chart if it is not there, compares its checksum, and prints its path.
chart_of() {
  local row chart version checksum file
  row=$(grep -E "^$1 " "${platform}/charts.txt")
  read -r _ _ chart version checksum <<<"${row}"
  file="${charts}/$(basename "${chart}")-${version}.tgz"
  if [[ ! -f "${file}" ]]; then helm pull "${chart}" --version "${version}" --destination "${charts}" >/dev/null 2>&1; fi
  echo "${checksum}  ${file}" | sha256sum -c >/dev/null
  echo "${file}"
}

# rows <release>: name of the image, and value of the chart.
rows() { awk -v release="$1" '$1 != "#" && $2 == release { print $1, $3 }' "${platform}/images.txt"; }

# images_in <chart> <values file>: each image that a program of the chart starts from.
images_in() {
  local program='select(.kind == "Deployment" or .kind == "DaemonSet" or .kind == "Job") | .spec.template.spec | (.containers[], .initContainers[]) | .image'
  helm template x "$1" --values "$2" | yq --no-doc "${program}" | grep . | sort -u
}

# source_of <name of an own image>: the image that its stage in log-filter/Dockerfile starts from.
source_of() {
  local stage
  stage=$(sed -nE "s/^FROM ([^@ ]+)@sha256:[0-9a-f]{64} AS $1\$/\1/p" "${root}/log-filter/Dockerfile")
  echo "${stage:-$1: no stage with this name}"
}

# check_sources <release> <own images and values> <images of the chart>: the own images start from the same ones.
check_sources() {
  local name source stages="" sources
  while read -r name _; do
    source=$(source_of "${name}")
    stages+="${source}"$'\n'
  done <<<"$2"
  sources=$(sort -u <<<"${stages%$'\n'}")
  [[ ${sources} == "$3" ]] ||
    fail "$1: the chart starts:"$'\n'"$3"$'\n'"log-filter/Dockerfile starts from:"$'\n'"${stages}"
}

# with_own_images <chart> <values file> <own images and values>: the output of the chart with these images.
with_own_images() {
  local name value own=()
  while read -r name value; do
    own+=(--set-string "${value}.repository=own.example/${name}" --set-string "${value}.tag=1")
  done <<<"$3"
  helm template x "$1" --values "$2" "${own[@]}"
}

# check_replacement <release> <output with the own images> <images of the chart>: the output has none of these images.
check_replacement() {
  local image
  while read -r image; do
    # The settings of Envoy Gateway also name an image, for the container next to each proxy.
    if grep -qF "${image}" <<<"$2"; then fail "$1: a program still has the image ${image}"; fi
  done <<<"$3"
}

check_release() {
  local file programs original changed values="${platform}/values/$1.yaml"
  file=$(chart_of "$1")
  original=$(images_in "${file}" "${values}")
  programs=$(rows "$1")
  check_sources "$1" "${programs}" "${original}"
  changed=$(with_own_images "${file}" "${values}" "${programs}")
  check_replacement "$1" "${changed}" "${original}"
}

echo "== platform: each program with a wrong time has an own image"
releases=$(awk '$1 != "#" { print $2 }' "${platform}/images.txt" | sort -u)
for release in ${releases}; do check_release "${release}"; done

exit "${failed}"
