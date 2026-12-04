#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'USAGE'
usage: deploy/updater-e2e/run.sh DISTRO

Runs the update button end to end in a cloud image of DISTRO (debian-13 or ubuntu-26.04) with real systemd.
It builds six dhow-server binaries (1.0.0 to 1.0.5) that trust a root generated for this run, serves a feed
signed by that root over HTTPS to the guest at 10.0.2.2:8443, and boots the guest through deploy/test-vm/run.sh.

The guest follows docs/install/binary-systemd.md with the units of deploy/systemd, then checks: the button
upgrade, a release that fails its health check and rolls back with an audit reason, SIGKILL of the helper and
a reboot at the prepared step and at the swap step, a SIGKILL without a reboot, the dhow service being unable
to write /usr/local/bin and /etc/systemd, and DHOW_UPDATE_CHECK=off making no request to the feed.

Environment: the variables of deploy/test-vm/run.sh (VM_CACHE, VM_ACCEL, VM_MEMORY, VM_CPUS), and
  VM_TIMEOUT  seconds to wait for the result (default: 7200)
USAGE
  exit 2
}

[[ $# -eq 1 ]] || usage
distro=$1
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd -- "$here/../.." && pwd)
versions=(1.0.0 1.0.1 1.0.2 1.0.3 1.0.4 1.0.5)
buildinfo=github.com/Khaymah/dhow/internal/buildinfo
work=$(mktemp -d)
feed_pid=

cleanup() {
  local status=$?
  if [[ -n $feed_pid ]]; then kill "$feed_pid" 2>/dev/null || true; fi
  rm -rf -- "$work"
  exit "$status"
}
trap cleanup EXIT

cd "$repo"
mkdir -p "$work/bin" "$work/seed/units" "$work/feed" "$work/root"
go build -o "$work/bin/feedgen" ./deploy/updater-e2e/feedgen
CGO_ENABLED=0 go build -trimpath -o "$work/seed/driver" ./deploy/updater-e2e/driver

"$work/bin/feedgen" init -state "$work/state" -root-out "$work/root/1.root.json" -tls-out "$work/tls" -host 10.0.2.2
printf '{"Replace":{"%s":"%s"}}\n' "$repo/internal/updatefeed/root/1.root.json" "$work/root/1.root.json" >"$work/overlay.json"
for v in "${versions[@]}"; do
  printf 'Building dhow-server %s\n' "$v"
  CGO_ENABLED=0 go build -overlay "$work/overlay.json" -trimpath -ldflags "-s -w -X $buildinfo.version=$v" \
    -o "$work/bins/dhow-server-$v" ./apps/server/cmd/dhow-server
done
"$work/bin/feedgen" publish -state "$work/state" -out "$work/feed" "1.0.0=$work/bins/dhow-server-1.0.0"

install -m 0755 "$work/bins/dhow-server-1.0.0" "$work/seed/dhow-server-1.0.0"
install -m 0644 "$work/tls/ca.pem" "$work/seed/ca.pem"
install -m 0755 "$here/guest.sh" "$work/seed/guest.sh"
cp -- "$here/user-data.yaml" "$work/seed/user-data"
for unit in dhow.service dhow-update.service dhow-update.path dhow-update.timer dhow-update-recover.service; do
  install -m 0644 "$repo/deploy/systemd/$unit" "$work/seed/units/$unit"
done

"$work/bin/feedgen" serve -state "$work/state" -dir "$work/feed" -bins "$work/bins" \
  -cert "$work/tls/server.pem" -key "$work/tls/server.key" -addr 127.0.0.1:8443 &
feed_pid=$!
sleep 1
kill -0 "$feed_pid" 2>/dev/null || { printf 'updater-e2e: the feed server did not start\n' >&2; exit 1; }

VM_SEED_DIR=$work/seed VM_ALLOW_REBOOT=1 VM_TIMEOUT=${VM_TIMEOUT:-7200} "$repo/deploy/test-vm/run.sh" "$distro"
