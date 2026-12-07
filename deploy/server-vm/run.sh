#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'USAGE'
usage: deploy/server-vm/run.sh DISTRO PATH_TO_DHOW_SERVER

Boots a cloud image of DISTRO (debian-13 or ubuntu-26.04) under QEMU/KVM through deploy/test-vm/run.sh and
installs the server in it with `dhow-server install --answers`. Neither distribution is on the installer's
supported list, so it runs in the manual mode: the guest installs PostgreSQL 18 from PGDG first, and the
installer does everything else (the service user, the secrets, the hardened unit, the update units and the daily
backup). The guest then checks that dhow is ready, that `dhow-server doctor` is green, that the update helper
writes its host checks, that a backup shows its age in doctor, and that a switched-off timer is noticed.

Environment: the variables of deploy/test-vm/run.sh (VM_CACHE, VM_ACCEL, VM_MEMORY, VM_CPUS), and
  VM_TIMEOUT  seconds to wait for the result (default: 3600)
USAGE
  exit 2
}

[[ $# -eq 2 && -x "$2" ]] || usage
distro=$1
server_bin=$2
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd -- "$here/../.." && pwd)
work=$(mktemp -d)

cleanup() {
  local status=$?
  rm -rf -- "$work"
  exit "$status"
}
trap cleanup EXIT

mkdir -p "$work/seed"
install -m 0755 "$server_bin" "$work/seed/dhow-server"
install -m 0755 "$here/guest.sh" "$work/seed/guest.sh"
install -m 0644 "$here/answers.yaml" "$work/seed/answers.yaml"
cp -- "$here/user-data.yaml" "$work/seed/user-data"

VM_SEED_DIR=$work/seed VM_TIMEOUT=${VM_TIMEOUT:-3600} "$repo/deploy/test-vm/run.sh" "$distro"
