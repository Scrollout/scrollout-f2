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

echo "== platform: each program with a wrong time has an own image"
releases=$(awk '$1 != "#" { print $2 }' "${platform}/images.txt" | sort -u)
for release in ${releases}; do
  file=$(chart_of "${release}")
  values="${platform}/values/${release}.yaml"
  program='select(.kind == "Deployment" or .kind == "DaemonSet" or .kind == "Job") | .spec.template.spec | (.containers[], .initContainers[]) | .image'
  original=$(helm template x "${file}" --values "${values}" | yq --no-doc "${program}" | grep . | sort -u)

  own=() stages=""
  programs=$(rows "${release}")
  while read -r name value; do
    own+=(--set-string "${value}.repository=own.example/${name}" --set-string "${value}.tag=1")
    stage=$(sed -nE "s/^FROM ([^@ ]+)@sha256:[0-9a-f]{64} AS ${name}\$/\1/p" "${root}/log-filter/Dockerfile")
    stages+="${stage:-${name}: no stage with this name}"$'\n'
  done <<<"${programs}"
  sources=$(sort -u <<<"${stages%$'\n'}")
  [[ ${sources} == "${original}" ]] ||
    fail "${release}: the chart starts:"$'\n'"${original}"$'\n'"log-filter/Dockerfile starts from:"$'\n'"${stages}"

  changed=$(helm template x "${file}" --values "${values}" "${own[@]}")
  while read -r image; do
    # The settings of Envoy Gateway also name an image, for the container next to each proxy.
    if grep -qF "${image}" <<<"${changed}"; then fail "${release}: a program still has the image ${image}"; fi
  done <<<"${original}"
done

exit "${failed}"
