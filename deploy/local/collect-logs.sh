#!/usr/bin/env bash
# Collects the logs and the state of the local system in a folder: collect-logs.sh <folder>
# It also works if the system started only in part. A log that is absent does not stop the others.
set -euo pipefail

folder=${1:?}
mkdir -p "${folder}/containers"
node_kubectl=(docker exec f2-node-1 kubectl --kubeconfig /kubeconfig/config)

# The log of Kubernetes itself is in "f2-node-1.log".
collect_containers() {
  local names name
  names=$(docker ps --all --filter label=com.docker.compose.project=f2 --format '{{.Names}}')
  for name in ${names}; do
    docker logs "${name}" >"${folder}/containers/${name}.log" 2>&1 || true
  done
}

# The logs of all pods, and what the tests kept of removed pods. A folder that does not exist is no fault.
collect_pods() {
  docker exec f2-node-1 sh -c 'cd /var/log && for name in pods f2-kept; do if [ -d "${name}" ]; then echo "${name}"; fi; done | xargs tar -c' |
    tar -x -C "${folder}" || echo "Some logs of pods are absent." >&2
}

show_state() {
  echo "== Processors, memory and disk"
  nproc
  free --mebi
  df --human-readable /
  echo "== Disk space of Docker"
  docker system df
  echo "== Containers"
  docker ps --all
  echo "== Pods"
  "${node_kubectl[@]}" get pods --all-namespaces --output wide || true
  echo "== Events of Kubernetes"
  "${node_kubectl[@]}" get events --all-namespaces --sort-by=.lastTimestamp || true
}

collect_containers
collect_pods
show_state >"${folder}/state.txt" 2>&1
