#!/usr/bin/env bash
# Sends normal and hostile mail through the mail path without Kubernetes: run.sh [<n>]
# With <n>, it takes only each nth message of the public collections.
# With TEST=<regular expression> in the environment, it sends only the messages with a matching name.
set -euo pipefail

folder=$(cd "$(dirname "$0")" && pwd)
root=$(cd "${folder}/../../.." && pwd)
cache="${root}/.cache/filter-check"
# It has no program for .bz2 in the image of Node.js.
busybox=busybox:1.37-musl@sha256:ab3c17bffe320906cb217e1ef8d840a2c188a4a133b53216f6f10acb6360981d
mkdir -p "${cache}/files" "${cache}/certificates" "${cache}/output"
# The summary of an earlier run is not the result of this one.
rm -f "${cache}/output/summary.md"

export NODE_IMAGE F2_STEP=${1:-1} F2_TEST=${TEST:-} F2_CERTIFICATES="${cache}/certificates" F2_COLLECTIONS="${cache}/collections"
user=$(id -u)
group=$(id -g)
export F2_USER="${user}:${group}" F2_OUTPUT="${cache}/output"
F2_FILTER_MEMORY=$(sed -n 's/.*limits: { memory: \([0-9]*\)\([GM]\)i }.*/\1\2/p' "${root}/deploy/chart/templates/content-filter.yaml")
export F2_FILTER_MEMORY
compose=(docker compose --file "${folder}/compose.yaml")

# Downloads each file that is absent or has a wrong checksum, and unpacks all of them.
get_collections() {
  docker run --rm --user "${F2_USER}" --volume "${cache}:/cache" --volume "${folder}/collections.txt:/collections.txt:ro" \
    --workdir /cache/files "${busybox}" sh -euc '
      rm -rf /cache/collections
      mkdir -p /cache/collections
      grep "^[0-9a-f]" /collections.txt | while read -r sum address; do
        name=$(echo "${address}" | sed "s|.*/\([^/]*/[^/]*\)$|\1|; s|/|_|g")
        # This wget does not check the certificate of the server, but the checksum is fixed.
        echo "${sum}  ${name}" | sha256sum -c -s 2>/dev/null || wget -q -O "${name}" "${address}" 2>/dev/null
        echo "${sum}  ${name}" | sha256sum -c -s || { echo "Wrong checksum: ${address}" >&2; exit 1; }
        case "${name}" in
          *.tar.bz2) bunzip2 -c "${name}" | tar -x -C /cache/collections ;;
          *) cp "${name}" /cache/collections/ ;;
        esac
      done'
}

make_certificate() {
  if [[ ! -s ${cache}/certificates/tls.crt ]]; then
    docker run --rm --user "${F2_USER}" --volume "${cache}/certificates:/work" --workdir /work "${NODE_IMAGE:?}" \
      openssl req -x509 -newkey rsa:2048 -nodes -keyout tls.key -out tls.crt -days 3650 -subj /CN=mail.f2.test 2>/dev/null
    chmod 644 "${cache}/certificates/tls.key"
  fi
}

build_images() {
  local name pids=() pid
  for name in smtp-access content-filter mta-in; do
    docker build --quiet --provenance=false --tag "f2-${name}" "${root}/${name}" >/dev/null &
    pids+=($!)
  done
  for pid in "${pids[@]}"; do wait "${pid}"; done
}

remove() {
  "${compose[@]}" logs --no-color --no-log-prefix content-filter >"${cache}/content-filter.log" 2>&1 || true
  "${compose[@]}" down --volumes --timeout 1 >/dev/null 2>&1
}

echo "== filter check: collections, certificate and images"
get_collections
make_certificate
build_images
trap remove EXIT
"${compose[@]}" down --volumes --timeout 1 >/dev/null 2>&1
echo "== filter check: messages"
"${compose[@]}" up --detach --quiet-pull smtp-access content-filter mta-in 2>/dev/null
"${compose[@]}" run --rm --quiet-pull --use-aliases check
