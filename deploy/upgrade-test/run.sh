#!/usr/bin/env bash
set -euo pipefail
umask 077

usage() {
  cat >&2 <<'TEXT'
usage: run.sh

Upgrades a real database from the base version to this tree and back-checks it, in four steps:
  1. the base starts on an empty PostgreSQL 18 database and is seeded through the API
  2. this tree starts, applies its migrations, and everything seeded is still there and its secrets still open
  3. the base starts again on the new schema: ready and smoke pass, or exit code 78 when the schema floor was raised
  4. a plain pg_dump is restored into a second database and the base starts on it

The base is, in this order: DHOW_UPGRADE_BASE; the latest tag v*; HEAD^1 when HEAD is main; the merge-base with main.
Needs Docker or Podman, Go, git, curl and tar.

Settings:
  DHOW_UPGRADE_BASE                a git ref to use as the base
  DHOW_UPGRADE_PG_CONTAINER        use this running PostgreSQL 18 container instead of starting one
  DHOW_UPGRADE_PG_USER             database user of that container (dhow)
  DHOW_UPGRADE_PG_PASSWORD         its password (dhow-dev-only)
  DHOW_UPGRADE_PG_IMAGE            the image to start (docker.io/library/postgres:18)
  DHOW_UPGRADE_ENGINE              docker or podman (docker)
  DHOW_UPGRADE_PORT                the port the servers listen on (18480)
  DHOW_UPGRADE_HEAD_MIGRATION      a .sql file to add to this tree's migrations, for the negative tests
  DHOW_UPGRADE_KEEP=1              keep the work directory, the databases and the container
TEXT
  exit 2
}
[[ ${1:-} != -h && ${1:-} != --help ]] || usage

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
root=$(cd -- "$here/../.." && pwd)
engine=${DHOW_UPGRADE_ENGINE:-docker}
port=${DHOW_UPGRADE_PORT:-18480}
pg_container=${DHOW_UPGRADE_PG_CONTAINER:-}
pg_user=${DHOW_UPGRADE_PG_USER:-dhow}
pg_password=${DHOW_UPGRADE_PG_PASSWORD:-dhow-dev-only}
pg_image=${DHOW_UPGRADE_PG_IMAGE:-docker.io/library/postgres:18}
keep=${DHOW_UPGRADE_KEEP:-0}
head_migration=${DHOW_UPGRADE_HEAD_MIGRATION:-}
db_live=dhow_upgrade
db_restore=dhow_upgrade_restore
marker='hello from the fake driver'
old_fallback_version=0.0.1-upgrade-base
new_version=0.0.2-upgrade-head

base="http://127.0.0.1:$port"
public_url="http://localhost:$port"
password='an upgrade test owner passphrase'
owner_name='Upgrade Owner'
owner_email='owner@upgrade-test.test'
org_name='Upgrade Test'
org_slug='upgrade-test'
project_slug='upgrade-app'
environment_name='staging'
target_name='web'
org_secret=UPGRADE_ORG_SECRET
project_secret=UPGRADE_PROJECT_SECRET
environment_secret=UPGRADE_ENVIRONMENT_SECRET

# shellcheck source=deploy/dev/lib/stack-api.sh
. "$root/deploy/dev/lib/stack-api.sh"

work=$(mktemp -d "${TMPDIR:-/tmp}/dhow-upgrade.XXXXXX")
owns_container=0
server_pid=
runner_pid=
server_rc=
totp_secret=
totp_offset=1
recovery_codes=()
pg_port=
base_ref=
base_why=
project_id=
failures=0
seed_job_id=
runner_id=
old_bin=
new_bin=
old_version=
runner_bin=
dump_file=$work/live.sql
counts_file=$work/counts.txt

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
pass() { printf '  PASS  step %s: %s\n' "$1" "$2"; }
fail() {
  printf '  FAIL  step %s: %s\n' "$1" "$2" >&2
  failures=$((failures + 1))
}
why() { printf '    why: %s\n' "$*" >&2; }
need() {
  local step=$1 what=$2
  shift 2
  if "$@"; then
    pass "$step" "$what"
  else
    fail "$step" "$what"
    printf 'step %s is required for the rest, stopping\n' "$step" >&2
    exit 1
  fi
}
check() {
  local step=$1 what=$2
  shift 2
  if "$@"; then pass "$step" "$what"; else fail "$step" "$what"; fi
}

pg_exec() { "$engine" exec -i "$pg_container" "$@"; }
psql_db() {
  local db=$1
  shift
  pg_exec psql -U "$pg_user" -X -q -v ON_ERROR_STOP=1 -d "$db" "$@"
}
db_url() { printf 'postgres://%s:%s@127.0.0.1:%s/%s?sslmode=disable' "$pg_user" "$pg_password" "$pg_port" "$1"; }

stop_server() {
  if [[ -n $server_pid ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill -TERM "$server_pid" 2>/dev/null || true
    for _ in $(seq 60); do
      kill -0 "$server_pid" 2>/dev/null || break
      sleep 0.5
    done
    kill -KILL "$server_pid" 2>/dev/null || true
  fi
  wait "$server_pid" 2>/dev/null || true
  server_pid=
}

stop_runner() {
  if [[ -n $runner_pid ]] && kill -0 "$runner_pid" 2>/dev/null; then
    kill -TERM "$runner_pid" 2>/dev/null || true
    for _ in $(seq 20); do
      kill -0 "$runner_pid" 2>/dev/null || break
      sleep 0.5
    done
    kill -KILL "$runner_pid" 2>/dev/null || true
  fi
  wait "$runner_pid" 2>/dev/null || true
  runner_pid=
}

cleanup() {
  local status=$?
  stop_runner
  stop_server
  if ((status != 0 || failures != 0)); then
    local log
    for log in "$work"/server-*.log "$work"/runner.log; do
      [[ -f $log ]] || continue
      printf '\n--- the last 40 lines of %s ---\n' "${log##*/}" >&2
      tail -n 40 -- "$log" >&2
    done
  fi
  if [[ $keep == 1 ]]; then
    printf 'DHOW_UPGRADE_KEEP=1: %s and the databases %s and %s are left for you\n' "$work" "$db_live" "$db_restore" >&2
    exit "$status"
  fi
  if [[ -n $pg_container ]]; then
    if ((owns_container == 1)); then
      "$engine" rm -f "$pg_container" >/dev/null 2>&1 || true
    else
      psql_db postgres -c "DROP DATABASE IF EXISTS $db_live WITH (FORCE)" -c "DROP DATABASE IF EXISTS $db_restore WITH (FORCE)" >/dev/null 2>&1 || true
    fi
  fi
  rm -rf -- "$work"
  exit "$status"
}
trap cleanup EXIT

prerequisites() {
  local missing=() tool
  for tool in "$engine" go git curl tar sort seq od tr; do
    command -v "$tool" >/dev/null 2>&1 || missing+=("$tool")
  done
  if ((${#missing[@]} > 0)); then
    printf 'missing on this machine: %s\n' "${missing[*]}" >&2
    exit 2
  fi
}

main_ref() {
  local ref
  for ref in refs/remotes/origin/main refs/heads/main; do
    if git -C "$root" rev-parse --verify --quiet "$ref^{commit}" >/dev/null; then
      printf '%s' "$ref"
      return 0
    fi
  done
  return 1
}

select_base() {
  local tag head main_sha ref
  head=$(git -C "$root" rev-parse HEAD)
  if [[ -n ${DHOW_UPGRADE_BASE:-} ]]; then
    base_ref=$(git -C "$root" rev-parse --verify "${DHOW_UPGRADE_BASE}^{commit}")
    base_why="DHOW_UPGRADE_BASE=$DHOW_UPGRADE_BASE"
  elif tag=$(git -C "$root" describe --tags --abbrev=0 --match 'v[0-9]*' HEAD 2>/dev/null); then
    base_ref=$(git -C "$root" rev-parse "$tag^{commit}")
    base_why="the latest tag $tag"
  else
    ref=$(main_ref) || {
      printf 'no tag and no main branch to compare with; fetch main or set DHOW_UPGRADE_BASE\n' >&2
      exit 2
    }
    main_sha=$(git -C "$root" rev-parse "$ref")
    if [[ $head == "$main_sha" || ${GITHUB_REF:-} == refs/heads/main ]]; then
      base_ref=$(git -C "$root" rev-parse HEAD^1)
      base_why="HEAD^1, the commit before this one on main"
    else
      base_ref=$(git -C "$root" merge-base HEAD "$ref")
      base_why="the merge-base with ${ref#refs/}"
    fi
  fi
  if [[ $base_ref == "$head" ]]; then
    base_ref=$(git -C "$root" rev-parse HEAD^1)
    base_why="HEAD^1, because the base was HEAD itself"
  fi
  old_version=$old_fallback_version
  if tag=$(git -C "$root" describe --tags --abbrev=0 --exact-match --match 'v[0-9]*' "$base_ref" 2>/dev/null); then
    old_version=${tag#v}
  fi
}

build_overlay() {
  [[ -n $head_migration ]] || return 0
  local name
  name=$(basename -- "$head_migration" .sql)
  name=${name//-/_}
  cp -- "$head_migration" "$work/90001_$name.sql"
  printf '{"Replace":{"%s/apps/server/internal/Database/Migrations/90001_%s.sql":"%s/90001_%s.sql"}}\n' "$root" "$name" "$work" "$name" >"$work/overlay.json"
}

go_build() {
  local dir=$1 out=$2 version=$3 pkg=$4
  shift 4
  (cd -- "$dir" && CGO_ENABLED=0 go build -trimpath -buildvcs=false "$@" \
    -ldflags "-X github.com/Khaymah/dhow/internal/buildinfo.version=$version" -o "$out" "$pkg")
}

build_all() {
  local old_dir=$work/old-tree
  install -d -m 0700 "$old_dir" "$work/bin"
  git -C "$root" archive "$base_ref" | tar -x -C "$old_dir"
  build_overlay
  go_build "$old_dir" "$work/bin/old-server" "$old_version" ./apps/server/cmd/dhow-server || return 1
  go_build "$old_dir" "$work/bin/old-runner" "$old_version" ./apps/runner/cmd/dhow-runner -tags dhowtest || return 1
  if [[ -n $head_migration ]]; then
    go_build "$root" "$work/bin/new-server" "$new_version" ./apps/server/cmd/dhow-server -overlay "$work/overlay.json" || return 1
  else
    go_build "$root" "$work/bin/new-server" "$new_version" ./apps/server/cmd/dhow-server || return 1
  fi
  go_build "$root" "$work/bin/totp" "$new_version" ./deploy/smoke/totp || return 1
  old_bin=$work/bin/old-server
  new_bin=$work/bin/new-server
  runner_bin=$work/bin/old-runner
}

start_postgres() {
  if [[ -z $pg_container ]]; then
    pg_container=dhow-upgrade-pg-$$
    owns_container=1
    "$engine" run -d --name "$pg_container" -e "$(kv POSTGRES_USER "$pg_user")" -e "$(kv POSTGRES_PASSWORD "$pg_password")" -e POSTGRES_DB=postgres \
      -p 127.0.0.1::5432 "$pg_image" >/dev/null
  fi
  pg_port=$("$engine" port "$pg_container" 5432/tcp | head -n1)
  pg_port=${pg_port##*:}
  [[ -n $pg_port ]] || return 1
  for _ in $(seq 90); do
    if pg_exec pg_isready -q -h 127.0.0.1 -U "$pg_user" 2>/dev/null && psql_db postgres -tAc 'SELECT 1' >/dev/null 2>&1; then
      break
    fi
    sleep 1
  done
  [[ $(psql_db postgres -tAc 'SHOW server_version_num' | cut -c1-2) == 18 ]] || {
    why "the database is not PostgreSQL 18"
    return 1
  }
  psql_db postgres -c "DROP DATABASE IF EXISTS $db_live WITH (FORCE)" -c "DROP DATABASE IF EXISTS $db_restore WITH (FORCE)" \
    -c "CREATE DATABASE $db_live" -c "CREATE DATABASE $db_restore"
}

make_secrets() {
  od -An -tx1 -N32 /dev/urandom | tr -d ' \n' >"$work/secret-key"
  printf 'kek 1 %s\n' "$(head -c 32 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=\n')" >"$work/keyring"
  install -d -m 0700 "$work/blobs"
}

kv() { printf '%s=%s\n' "$1" "$2"; }

server_settings() {
  kv DHOW_DEV true
  kv DHOW_LISTEN_ADDR "127.0.0.1:$port"
  kv DHOW_PUBLIC_URL "$public_url"
  kv DHOW_DATABASE_URL "$(db_url "$1")"
  kv DHOW_SECRET_KEY_FILE "$work/secret-key"
  kv DHOW_KEYRING_FILE "$work/keyring"
  kv DHOW_BLOB_DIR "$work/blobs"
}

start_server() {
  local bin=$1 db=$2 label=$3
  server_rc=
  : >"$work/server-$label.log"
  local settings
  mapfile -t settings < <(server_settings "$db")
  env "${settings[@]}" "$bin" >"$work/server-$label.log" 2>&1 &
  server_pid=$!
}

wait_ready() {
  for _ in $(seq 120); do
    if ! kill -0 "$server_pid" 2>/dev/null; then
      server_rc=0
      wait "$server_pid" || server_rc=$?
      server_pid=
      why "the server exited with code $server_rc: $(tail -n 3 "$work"/server-*.log | tail -n 3 | cut -c1-300 | tr '\n' ' ')"
      return 1
    fi
    if curl -fsS --max-time 3 -o /dev/null -- "$base/api/v1/health/ready" 2>/dev/null; then
      return 0
    fi
    sleep 1
  done
  why "the server never answered /api/v1/health/ready"
  return 1
}

setup_owner() {
  local setup_token status
  setup_token=$(grep -ho "$public_url/setup#[A-Za-z0-9_-]*" "$work/server-old-seed.log" | tail -n1 | cut -d'#' -f2)
  [[ -n $setup_token ]] || return 1
  status=$(api "$work/setup" POST /api/v1/setup "$(printf '{"SetupToken":"%s","OwnerName":"%s","Email":"%s","Password":"%s","OrganizationName":"%s","OrganizationSlug":"%s"}' \
    "$setup_token" "$owner_name" "$owner_email" "$password" "$org_name" "$org_slug")")
  [[ $status == 200 ]] || return 1
  sign_in
}

sign_in() {
  local method=${1:-password} status mfa_cookie code=
  status=$(api "$work/login" POST /api/v1/sessions "$(printf '{"Email":"%s","Password":"%s"}' "$owner_email" "$password")")
  case $status:$method in
    200:password) ;;
    202:totp) code=$(totp_code "$totp_secret" "$totp_offset") ;;
    202:recovery_code)
      code=${recovery_codes[0]}
      recovery_codes=("${recovery_codes[@]:1}")
      ;;
    *)
      why "sign-in answered $status for $method"
      return 1
      ;;
  esac
  if [[ $status == 202 ]]; then
    mfa_cookie=$(sed -n 's/^[Ss]et-[Cc]ookie: \([^=;]*dhow_mfa=[^;]*\);.*/\1/p' "$work/login.head" | tr -d '\r' | head -n1)
    status=$(api "$work/mfa" POST /api/v1/sessions/mfa "$(printf '{"Method":"%s","Code":"%s"}' "$method" "$code")" --header "Cookie: $mfa_cookie")
    [[ $status == 200 ]] || {
      why "the second step answered $status: $(head -c 200 "$work/mfa.body")"
      return 1
    }
    cp -- "$work/mfa.head" "$work/login.head"
    cp -- "$work/mfa.body" "$work/login.body"
  fi
  session_cookie=$(sed -n 's/^[Ss]et-[Cc]ookie: \([^=;]*dhow_session=[^;]*\);.*/\1/p' "$work/login.head" | tr -d '\r' | head -n1)
  csrf_token=$(json_field "$work/login.body" CsrfToken)
  [[ -n $session_cookie && -n $csrf_token ]] || return 1
  session=(--header "Cookie: $session_cookie" --header "X-CSRF-Token: $csrf_token")
  api "$work/me" GET /api/v1/me '' "${session[@]}" >/dev/null
  org_id=$(json_field "$work/me.body" OrganizationId)
  [[ -n $org_id ]]
}

totp_code() { "$work/bin/totp" "$1" "$2"; }

enroll_totp() {
  local status
  status=$(api "$work/totp" POST /api/v1/me/totp '' "${session[@]}")
  ok2xx "$status" "$work/totp.body" || return 1
  totp_secret=$(json_field "$work/totp.body" Secret)
  [[ -n $totp_secret ]] || return 1
  status=$(api "$work/totp-confirm" POST /api/v1/me/totp/confirm "$(printf '{"Code":"%s",%s}' "$(totp_code "$totp_secret" 0)" "$(factor)")" "${session[@]}")
  ok2xx "$status" "$work/totp-confirm.body" || return 1
  mapfile -t recovery_codes < <(grep -o '[0-9A-Z]\{4\}-[0-9A-Z]\{4\}-[0-9A-Z]\{4\}-[0-9A-Z]\{4\}' "$work/totp-confirm.body")
  ((${#recovery_codes[@]} >= 4))
}

factor() { printf '"CurrentFactor":{"Method":"password","Password":"%s"}' "$password"; }

ok2xx() { [[ $1 == 2?? ]] || { why "answered $1: $(head -c 300 "$2")"; return 1; }; }

call() {
  local method=$1 path=$2 body=$3 status
  status=$(api "$work/call" "$method" "/api/v1/organizations/$org_id$path" "$body" "${session[@]}")
  ok2xx "$status" "$work/call.body"
}

secret_value() { printf 'upgrade-%s-%s' "$1" "$(od -An -tx1 -N12 /dev/urandom | tr -d ' \n')"; }

register_runner() {
  local token
  call POST /runner-registration-tokens "$(printf '{"Labels":["pool=upgrade"],%s}' "$(factor)")" || return 1
  token=$(json_field "$work/call.body" Token)
  [[ -n $token ]] || return 1
  install -d -m 0700 "$work/runner-state"
  printf '{"Steps":[{"Output":[{"Data":"%s\\n"}]}]}\n' "$marker" >"$work/recording.json"
  printf '%s\n' "$token" | runner_env "$runner_bin" register --dev --url "$base" --token-file - --name upgrade-runner >"$work/register.log" 2>&1 || {
    cat -- "$work/register.log" >&2
    return 1
  }
  runner_id=$(sed -n 's/^Registered runner \([0-9a-f-]*\) .*/\1/p' "$work/register.log")
  [[ -n $runner_id ]]
}

runner_env() {
  env -i HOME="$work/runner-state" PATH="$PATH" DHOW_RUNNER_STATE_DIR="$work/runner-state" DHOW_RUNNER_SERVER_ORIGIN="$public_url" \
    DHOW_RUNNER_DRIVER=fake DHOW_RUNNER_FAKE_RECORDING="$work/recording.json" "$@"
}

start_runner() {
  runner_env "$runner_bin" run --dev >>"$work/runner.log" 2>&1 &
  runner_pid=$!
  online
}

seed() {
  local value
  call POST /projects "$(printf '{"Name":"Upgrade app","Slug":"%s"}' "$project_slug")" || return 1
  project_id=$(json_field "$work/call.body" Id)
  [[ -n $project_id ]] || return 1
  call POST "/projects/$project_id/environments" "$(printf '{"Name":"%s",%s}' "$environment_name" "$(factor)")" || return 1
  value=$(secret_value org)
  call PUT "/secrets/$org_secret" "$(printf '{"Value":"%s"}' "$value")" || return 1
  value=$(secret_value project)
  call PUT "/projects/$project_id/secrets/$project_secret" "$(printf '{"Value":"%s"}' "$value")" || return 1
  value=$(secret_value environment)
  call PUT "/projects/$project_id/environments/$environment_name/secrets/$environment_secret" "$(printf '{"Value":"%s"}' "$value")" || return 1
  call POST "/projects/$project_id/environments/$environment_name/targets" \
    "$(printf '{"Name":"%s","Kind":"ssh","Username":"deploy","DeployPath":"/srv/upgrade-app","Hosts":[{"Host":"deploy.upgrade-test.test"}],%s}' "$target_name" "$(factor)")" || return 1
  enroll_totp
}

job_spec() {
  printf '{"Image":"docker.io/library/busybox@sha256:%064d","Steps":[{"Name":"seed","Run":"echo seeded"}]}' 0
}

run_job() {
  local name=$1
  create_job "$name" "$(job_spec)" || return 1
  wait_job "$job_id" 180 || { why "the job $job_id did not end"; return 1; }
  [[ $job_state == succeeded ]] || { why "the job $job_id ended $job_state: $(job_field "$work/job.body" FailureReason)"; return 1; }
}

job_logs_visible() {
  local status
  status=$(api "$work/logs" GET "/api/v1/organizations/$org_id/jobs/$1/logs" '' "${session[@]}")
  ok2xx "$status" "$work/logs.body" && grep -qF -- "$marker" "$work/logs.body"
}

list_has() {
  local status
  status=$(api "$work/list" GET "/api/v1/organizations/$org_id$1" '' "${session[@]}")
  ok2xx "$status" "$work/list.body" || return 1
  grep -qF -- "\"$2\"" "$work/list.body" || { why "$1 does not list $2: $(head -c 300 "$work/list.body")"; return 1; }
}

counts() {
  psql_db "$1" -tA <<'SQL'
SELECT 'Organizations=' || count(*) FROM "Organizations" WHERE NOT "IsDeleted"
UNION ALL SELECT 'Projects=' || count(*) FROM "Projects" WHERE NOT "IsDeleted"
UNION ALL SELECT 'Environments=' || count(*) FROM "Environments" WHERE NOT "IsDeleted"
UNION ALL SELECT 'Jobs=' || count(*) FROM "Jobs" WHERE NOT "IsDeleted"
UNION ALL SELECT 'Runners=' || count(*) FROM "Runners" WHERE NOT "IsDeleted"
UNION ALL SELECT 'DeployTargets=' || count(*) FROM "DeployTargets" WHERE NOT "IsDeleted"
UNION ALL SELECT 'Secrets=' || count(*) FROM "Secrets" WHERE NOT "IsDeleted"
UNION ALL SELECT 'LogChunks=' || count(*) FROM "LogChunks"
UNION ALL SELECT 'SecretVersions=' || count(*) FROM "SecretVersions"
UNION ALL SELECT 'TotpFactors=' || count(*) FROM "TotpFactors"
ORDER BY 1;
SQL
}

counts_equal() {
  local now
  now=$(counts "$1")
  [[ $now == "$(<"$counts_file")" ]] && return 0
  why "the rows changed. before: $(tr '\n' ' ' <"$counts_file") after: $(tr '\n' ' ' <<<"$now")"
  return 1
}

keys_readable() {
  local out settings
  mapfile -t settings < <(server_settings "$db_live")
  out=$(env "${settings[@]}" "$new_bin" keys status 2>&1) || {
    why "keys status failed: $out"
    return 1
  }
  if grep -q '^Data keys to re-wrap:[[:space:]]*0$' <<<"$out" && ! grep -q 'cannot be unwrapped' <<<"$out"; then
    return 0
  fi
  why "keys status: $out"
  return 1
}

seed_visible() {
  sign_in totp || return 1
  list_has /projects "$project_slug" &&
    list_has "/projects/$project_id/environments" "$environment_name" &&
    list_has /secrets "$org_secret" &&
    list_has "/projects/$project_id/secrets" "$project_secret" &&
    list_has "/projects/$project_id/environments/$environment_name/secrets" "$environment_secret" &&
    list_has "/projects/$project_id/environments/$environment_name/targets" "$target_name" &&
    list_has /runners upgrade-runner &&
    job_logs_visible "$seed_job_id"
}

old_smoke() {
  local status
  sign_in recovery_code || { why "the owner cannot sign in"; return 1; }
  curl -fsS --max-time 5 -o "$work/ready.body" -- "$base/api/v1/health/ready" && grep -q '"Status":"ok"' "$work/ready.body" || return 1
  list_has /projects "$project_slug" || return 1
  job_logs_visible "$seed_job_id" || return 1
  call POST /runner-registration-tokens "$(printf '{"Labels":["pool=smoke"],"CurrentFactor":{"Method":"recovery_code","Code":"%s"}}' "${recovery_codes[0]}")" || return 1
  recovery_codes=("${recovery_codes[@]:1}")
  status=$(api "$work/smoke-secret" PUT "/api/v1/organizations/$org_id/secrets/UPGRADE_SMOKE_SECRET" "$(printf '{"Value":"%s"}' "$(secret_value smoke)")" "${session[@]}")
  ok2xx "$status" "$work/smoke-secret.body"
}

floor_in_db() { psql_db "$db_live" -tAc 'SELECT "SchemaFloor" FROM "Instance" WHERE "Id" = 1'; }

version_lt() { [[ $1 != "$2" && $(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n1) == "$1" ]]; }

old_exits_78() {
  for _ in $(seq 60); do
    if ! kill -0 "$server_pid" 2>/dev/null; then
      server_rc=0
      wait "$server_pid" || server_rc=$?
      server_pid=
      [[ $server_rc == 78 ]] && return 0
      why "the base exited with code $server_rc, not 78"
      return 1
    fi
    sleep 1
  done
  why "the base is still running and did not stop with 78"
  return 1
}

step1() {
  say "Step 1: the base ($base_why, ${base_ref:0:12}) starts on an empty database and is seeded"
  start_server "$old_bin" "$db_live" old-seed
  need 1 "the base starts and is ready" wait_ready
  need 1 "the owner and the organization are set up" setup_owner
  need 1 "a runner registers" register_runner
  need 1 "the runner comes online" start_runner
  need 1 "a project, an environment, three secrets and a deploy target are made" seed
  need 1 "a job with a log runs on the runner" run_job seed
  seed_job_id=$job_id
  need 1 "the job log is readable" job_logs_visible "$seed_job_id"
  counts "$db_live" >"$counts_file"
  printf '    rows: %s\n' "$(tr '\n' ' ' <"$counts_file")"
  stop_server
}

step2() {
  say "Step 2: this tree starts, applies its migrations, and the seed is still there"
  start_server "$new_bin" "$db_live" new
  if ! wait_ready; then
    fail 2 "this tree starts on the base database"
    return 0
  fi
  pass 2 "this tree starts and is ready"
  check 2 "every seeded row is still counted" counts_equal "$db_live"
  check 2 "everything seeded is visible through the API, and the sealed TOTP secret opens for the second step" seed_visible
  check 2 "every key of the keyring still unwraps its data keys" keys_readable
  if online && run_job after-upgrade && job_logs_visible "$job_id"; then
    pass 2 "the runner is online again and a new job runs"
  else
    fail 2 "the runner is online again and a new job runs"
  fi
  stop_runner
  stop_server
  pg_exec pg_dump -U "$pg_user" --no-owner --no-privileges "$db_live" >"$dump_file"
  pass 2 "pg_dump wrote $(wc -c <"$dump_file") bytes"
}

step3() {
  local floor
  floor=$(floor_in_db)
  say "Step 3: the base starts again on the new schema (floor $floor, base $old_version)"
  start_server "$old_bin" "$db_live" old-again
  if version_lt "$old_version" "$floor"; then
    check 3 "the schema floor $floor is above the base, so the base stops with exit code 78 (expected)" old_exits_78
    return 0
  fi
  if ! wait_ready; then
    fail 3 "the base is ready on the new schema"
    return 0
  fi
  pass 3 "the base is ready on the new schema"
  check 3 "the base passes smoke on the new schema" old_smoke
  stop_server
}

step4() {
  say "Step 4: a plain pg_dump is restored into a second database and the base starts on it"
  psql_db "$db_restore" <"$dump_file" >/dev/null || {
    fail 4 "the dump restores"
    return 0
  }
  pass 4 "the dump restores"
  start_server "$old_bin" "$db_restore" old-restored
  local floor
  floor=$(psql_db "$db_restore" -tAc 'SELECT "SchemaFloor" FROM "Instance" WHERE "Id" = 1')
  if version_lt "$old_version" "$floor"; then
    check 4 "the floor $floor is above the base, so the base on the restored copy stops with exit code 78 (expected)" old_exits_78
    return 0
  fi
  if ! wait_ready; then
    fail 4 "the base is ready on the restored copy"
    return 0
  fi
  pass 4 "the base is ready on the restored copy"
  check 4 "the base passes smoke on the restored copy" old_smoke
  stop_server
}

prerequisites
select_base
printf 'base: %s (%s)\n' "$base_why" "$base_ref"
[[ -z $head_migration ]] || printf 'this tree plus the migration %s\n' "$head_migration"
make_secrets
say "Building the base and this tree"
build_all || { printf 'the build failed\n' >&2; exit 1; }
say "Starting PostgreSQL 18"
start_postgres || { printf 'PostgreSQL did not come up\n' >&2; exit 1; }
step1
step2
step3
step4
if ((failures == 0)); then
  printf '\nPASS: the upgrade from %s works\n' "${base_ref:0:12}"
else
  printf '\nFAIL: %d checks failed\n' "$failures" >&2
  exit 1
fi
