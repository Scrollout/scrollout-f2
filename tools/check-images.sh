#!/usr/bin/env bash
# Looks for known vulnerabilities in each image of the local system, also in the images of the platform charts.
# It fails if an image has a finding with the severity high or critical, and a corrected version exists.
# It only shows the ones without a corrected version.
# tools/image-findings.yaml names the findings that only a new release of another project corrects.
# With the name of an image, it reads only this one.
set -euo pipefail
shopt -s inherit_errexit

root=$(cd "$(dirname "$0")/.." && pwd)
cache="${root}/.cache/grype"
mkdir -p "${cache}/tmp"
user=$(id -u)
group=$(id -g)
grype=(docker run --rm --user "${user}:${group}" --volume "${cache}:/cache"
  --volume "${root}/tools/image-findings.yaml:/findings.yaml:ro" --volume "${root}/tools/image-findings.tmpl:/findings.tmpl:ro"
  --env GRYPE_DB_CACHE_DIR=/cache/db --env TMPDIR=/cache/tmp --env GRYPE_CHECK_FOR_APP_UPDATE=false --env GRYPE_DB_AUTO_UPDATE=false
  "${GRYPE_IMAGE:?}")

scan() {
  local source="registry:$1" name=${1##*/} findings corrected
  name=${name%%[:@]*}
  # Only this computer has the own images.
  if [[ $1 == docker.io/library/f2-* ]]; then
    source="docker-archive:/cache/tmp/${name}.tar"
    docker save "${name}:latest" --output "${cache}/tmp/${name}.tar"
  fi
  findings=$("${grype[@]}" "${source}" --config /findings.yaml --output template --template /findings.tmpl --quiet)
  findings=$(sort -u <<<"${findings}")
  corrected=$(grep '^fixed ' <<<"${findings}" || true)
  # One "printf" for each image, so the lines of two images do not mix.
  if [[ -z ${findings} ]]; then
    echo "$1: no new finding"
  elif [[ -z ${corrected} ]]; then
    printf '%s: no new finding with a corrected version. The others:\n%s\n' "$1" "${findings}"
  else
    printf '%s: new findings with a corrected version ("fixed"):\n%s\n' "$1" "${findings}"
    exit 1
  fi
}

# Some images run only during the installation: the hooks of the charts. No pod shows them later.
images_of_hooks() {
  docker run --rm --network f2_f2-admin --volume f2_kubeconfig:/kubeconfig:ro --env HOME=/tmp --env KUBECONFIG=/kubeconfig/config \
    --entrypoint bash "${INSTALLER_IMAGE:?}" -euo pipefail -c '
      releases=$(helm list --all-namespaces --output json | jq --raw-output ".[] | .namespace + \" \" + .name")
      while read -r namespace name; do
        helm get hooks "${name}" --namespace "${namespace}" |
          yq --no-doc ".spec.template.spec | (.containers[], .initContainers[]) | .image"
      done <<<"${releases}"'
}

if (($# == 1)); then
  scan "$1"
  exit
fi

echo "== images: known vulnerabilities"
# The images of kube-system belong to Kubernetes, which each site brings itself.
names=$(docker exec f2-node-1 kubectl --kubeconfig /kubeconfig/config get pods --all-namespaces --field-selector metadata.namespace!=kube-system \
  --output 'jsonpath={range .items[*]}{range .spec.containers[*]}{.image}{"\n"}{end}{range .spec.initContainers[*]}{.image}{"\n"}{end}{end}')
hooks=$(images_of_hooks)
images=$(printf '%s\n' "${names}" "${hooks}" | sort -u)
"${grype[@]}" db update --quiet
# Four at the same time. "xargs" fails if one of them fails.
xargs --max-args=1 --max-procs=4 "$0" <<<"${images}"
