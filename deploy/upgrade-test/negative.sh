#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ ${1:-} == -h || ${1:-} == --help ]]; then
  printf 'usage: %s\nRuns run.sh three more times with a bad migration from testdata/ added to this tree, and checks that each one\n' "$0" >&2
  printf 'is caught at the right step. Takes the same DHOW_UPGRADE_* settings as run.sh.\n' >&2
  exit 2
fi

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
engine=${DHOW_UPGRADE_ENGINE:-docker}
work=$(mktemp -d "${TMPDIR:-/tmp}/dhow-upgrade-negative.XXXXXX")
container=${DHOW_UPGRADE_PG_CONTAINER:-}
owns=0
failures=0

cleanup() {
  local status=$?
  if ((owns == 1)); then
    "$engine" rm -f "$container" >/dev/null 2>&1 || true
  fi
  rm -rf -- "$work"
  exit "$status"
}
trap cleanup EXIT

if [[ -z $container ]]; then
  container=dhow-upgrade-negative-pg-$$
  owns=1
  "$engine" run -d --name "$container" -e POSTGRES_USER="${DHOW_UPGRADE_PG_USER:-dhow}" -e POSTGRES_PASSWORD="${DHOW_UPGRADE_PG_PASSWORD:-dhow-dev-only}" \
    -e POSTGRES_DB=postgres -p 127.0.0.1::5432 "${DHOW_UPGRADE_PG_IMAGE:-docker.io/library/postgres:18}" >/dev/null
  for _ in $(seq 90); do
    "$engine" exec "$container" pg_isready -q -h 127.0.0.1 -U "${DHOW_UPGRADE_PG_USER:-dhow}" 2>/dev/null && break
    sleep 1
  done
fi
export DHOW_UPGRADE_PG_CONTAINER=$container

expect() {
  local name=$1 migration=$2 want_status=$3 want_text=$4 status=0
  printf '\n==> %s\n' "$name"
  DHOW_UPGRADE_HEAD_MIGRATION="$here/testdata/$migration" bash "$here/run.sh" >"$work/$migration.out" 2>&1 || status=$?
  if { [[ $want_status == pass ]] && ((status == 0)); } || { [[ $want_status == fail ]] && ((status != 0)); }; then
    if grep -qF -- "$want_text" "$work/$migration.out"; then
      printf '  PASS  %s\n' "$name"
      return 0
    fi
  fi
  printf '  FAIL  %s (exit %s, wanted %s and the text "%s")\n' "$name" "$status" "$want_status" "$want_text" >&2
  grep -a 'PASS\|FAIL\|why:' "$work/$migration.out" | tail -n 20 >&2 || true
  failures=$((failures + 1))
}

expect "a migration that drops a used column fails step 3" drop-used-column.sql fail 'FAIL  step 3'
expect "a migration that hides the seeded rows fails step 2" hide-seed.sql fail 'FAIL  step 2'
expect "a contract migration that raises the floor makes the base stop with 78, which is expected" raise-floor.sql pass 'exit code 78 (expected)'

if ((failures > 0)); then
  printf '\nFAIL: %d negative checks did not behave as expected\n' "$failures" >&2
  exit 1
fi
printf '\nPASS: every bad migration was caught at the right step\n'
