#!/usr/bin/env bash
# Builds and starts the complete local test system. It asks no question. A second start keeps all data.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "${root}"
compose=(docker compose --file deploy/local/compose.yaml)
# Without this address, only a browser on this machine reaches the pages.
if [[ -n ${LAN_ADDRESS:-} ]]; then compose+=(--file deploy/local/compose.lan.yaml); fi
cache="${root}/.cache/start"
mkdir -p "${cache}" .cache/charts

F2_NODE_FILES=$(cat deploy/local/{k3s-config.yaml,firewall.sh,start-node.sh} | sha256sum | cut -c1-12)
export F2_NODE_FILES

say() { echo "==> $*"; }

# Name in the values file, and directory of the Dockerfile.
images=(config-api smtp-access admin-ui keycloak mta-in content-filter)
# Platform programs with a log filter. Each one is a target of log-filter/Dockerfile.
names=$(awk '$1 != "#" { print $1 }' deploy/platform/images.txt)
mapfile -t programs <<<"${names}"

# build_image <name> <directory> [<more options>]
# Without provenance, the same content always has the same ID. So an unchanged part does not restart.
build_image() {
  docker build --quiet --provenance=false --iidfile "${cache}/$1.id" --tag "f2-$1" "${@:3}" "$2" >/dev/null
}

build_images() {
  local name pids=() pid
  for name in "${images[@]}"; do
    build_image "${name}" "${name}" &
    pids+=($!)
  done
  for name in "${programs[@]}"; do
    build_image "${name}" log-filter --target "${name}" &
    pids+=($!)
  done
  "${compose[@]}" build --quiet test-runner &
  pids+=($!)
  for pid in "${pids[@]}"; do wait "${pid}"; done
}

node_kubectl=("${compose[@]}" exec -T node kubectl --kubeconfig /kubeconfig/config)

start_node() {
  "${compose[@]}" up --detach --remove-orphans --quiet-pull 2>"${cache}/compose.log" || {
    cat "${cache}/compose.log" >&2
    return 1
  }
  local try
  for try in {1..120}; do
    if "${node_kubectl[@]}" wait --for=condition=Ready node/f2 --timeout=1s >/dev/null 2>&1; then return; fi
    sleep 1
  done
  echo "The Kubernetes node did not start after ${try} tries. See: docker compose -f deploy/local/compose.yaml logs node" >&2
  return 1
}

# Gives each image the first 12 characters of its ID as its tag, loads it into the node, and writes the values file.
load_images() {
  local name id tag found
  echo "images:" >"${cache}/images.yaml"
  for name in "${images[@]}" "${programs[@]}"; do
    id=$(<"${cache}/${name}.id")
    tag="docker.io/library/f2-${name}:${id:7:12}"
    found=$("${compose[@]}" exec -T node ctr images ls --quiet "name==${tag}")
    if [[ -z ${found} ]]; then
      docker tag "f2-${name}" "${tag}"
      docker save "${tag}" | "${compose[@]}" exec -T node ctr images import - >/dev/null
      docker rmi "${tag}" >/dev/null
    fi
    echo "  ${name}: ${tag}" >>"${cache}/images.yaml"
  done
}

install_release() {
  local user group
  user=$(id -u)
  group=$(id -g)
  docker run --rm --user "${user}:${group}" --network f2_f2-admin \
    --volume f2_kubeconfig:/kubeconfig:ro --volume "${root}:/src" --workdir /src \
    --env HOME=/tmp --env F2_KUBECTL="docker exec f2-node-1 kubectl --kubeconfig /kubeconfig/config" \
    --env KUBECONFIG=/kubeconfig/config --env F2_CHART_CACHE=/src/.cache/charts \
    "${INSTALLER_IMAGE:?}" deploy/install.sh deploy/local/values.yaml .cache/start/images.yaml
}

say "Building the images"
build_images
say "Starting the Kubernetes node and the test servers"
start_node
load_images
# The cluster DNS answers for the names of the test servers.
"${node_kubectl[@]}" apply --filename - <deploy/local/dns.yaml >/dev/null
install_release

"${node_kubectl[@]}" --namespace f2 get secret test-ca --output 'go-template={{index .data "tls.crt" | base64decode}}' >"${cache}/test-ca.crt"
echo
if [[ -n ${LAN_ADDRESS:-} ]]; then
  echo "Line for the hosts file of each computer with a browser:"
else
  echo "For a browser on another computer: make start LAN_ADDRESS=<address of this machine>"
  echo "Line for /etc/hosts, for a browser on this machine:"
fi
echo "  ${LAN_ADDRESS:-172.30.43.10} admin.f2.test api.f2.test login.f2.test"
echo "Certificate of the test CA, for the browser: ${cache}/test-ca.crt"
