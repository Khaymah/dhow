#!/usr/bin/env bash
# shellcheck disable=SC2034,SC2154

host_bin=
backups=
backup_file=
offsite=
gone_at=
restored_at=
ready_at=
audit_before=0
runner_service=runner
state_volumes=(runner-state runner-dev)
sandbox=1
container_uid=65532
pg_dump_tool='docker compose exec -T -e PGPASSWORD db pg_dump'
pg_restore_tool='docker compose exec -T -e PGPASSWORD db pg_restore'
seeded_secrets=(DEMO_organization_SECRET DEMO_project_SECRET DEMO_environment_SECRET)

now_us() { printf '%s' "${EPOCHREALTIME/./}"; }

seconds_between() {
  local ms=$((($2 - $1) / 1000))
  printf '%d.%03d' $((ms / 1000)) $((ms % 1000))
}

registration_body() { printf '{"Labels":["pool=dev"],"CurrentFactor":{"Method":"password","Password":"%s"}}' "$password"; }

register() {
  local service=$1 status
  status=$(api "$work/rrt" POST "/api/v1/organizations/$org_id/runner-registration-tokens" "$(registration_body)" "${session[@]}")
  if [[ $status != 201 ]]; then
    why "creating a registration token answered $status $(json_field "$work/rrt.body" Code)"
    return 1
  fi
  registration_token=$(json_field "$work/rrt.body" Token)
  printf '%s\n' "$registration_token" | docker compose exec -T "$service" dhow-dev-register >"$work/register.log" 2>&1 || {
    cat -- "$work/register.log" >&2
    return 1
  }
  cat -- "$work/register.log"
  runner_id=$(sed -n 's/^Registered runner \([0-9a-f-]*\) .*/\1/p' "$work/register.log")
  [[ -n $runner_id ]] && ! grep -qF -- "$registration_token" "$work/register.log"
}

runner_online() {
  logged "$runner_service" 'waiting for a registration token' 900 || {
    why "the runner never asked for a registration token"
    return 1
  }
  register "$runner_service" || return 1
  online || { why "the runner $runner_id is not online"; return 1; }
  ready "$runner_service" || { why "the runner $runner_id never logged that it is ready"; return 1; }
}

new_runner() {
  docker compose up --detach --no-deps "$runner_service" >/dev/null 2>&1 || { why "the runner did not start"; return 1; }
  runner_online
}

host_binary() {
  docker compose cp server:/tmp/dhow-server "$work/bin/dhow-server" || return 1
  chmod 0755 "$work/bin/dhow-server"
  host_bin=$work/bin/dhow-server
  "$host_bin" version >/dev/null
}

offsite_key() {
  install -d -m 0700 "$work/offsite"
  offsite=$work/offsite/backup-key
  od -An -tx1 -N32 /dev/urandom | tr -d ' \n' >"$offsite"
  chmod 600 "$offsite"
  needle "backup key" "$(cat -- "$offsite")"
  needle "database password" "dhow-dev-only"
}

db_address() {
  docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$(docker compose ps --quiet db)"
}

write_db_url() {
  local ip
  ip=$(db_address)
  [[ -n $ip ]] || { why "the database container has no address"; return 1; }
  printf 'postgres://dhow:dhow-dev-only@%s:5432/dhow?sslmode=disable' "$ip" >"$work/db-url" # allow-secret
}

host_backup() {
  DHOW_DEV=true DHOW_DATABASE_URL_FILE="$work/db-url" DHOW_KEYRING_FILE="${keyring_file:-$work/server/keyring}" "$host_bin" backup "$@"
}

exit_code_of() {
  local out=$1 code=0
  shift
  "$@" >"$out" 2>&1 || code=$?
  printf '%s' "$code"
}

backup_created() {
  write_db_url || return 1
  install -d -m 0700 "$work/backups" "$work/stage"
  backups=$work/backups
  host_backup create --out "$backups" --config "$work/server" --key-file "$offsite" --pg-dump "$pg_dump_tool" >"$work/backup-create.out" 2>&1 || {
    cat -- "$work/backup-create.out" >&2
    return 1
  }
  cat -- "$work/backup-create.out"
  backup_file=$(find "$backups" -maxdepth 1 -name 'dhow-backup-*.dhowbak' | head -1)
  [[ -s $backup_file ]] || { why "no backup file in $backups"; return 1; }
  printf '    %s bytes: %s\n' "$(stat -c %s "$backup_file")" "$backup_file"
}

backup_verified() {
  host_backup verify "$backup_file" --key-file "$offsite" >"$work/backup-verify.out" 2>&1 || {
    cat -- "$work/backup-verify.out" >&2
    return 1
  }
  cat -- "$work/backup-verify.out"
}

flip_one_byte() {
  local file=$1 offset byte format
  offset=$(($(stat -c %s "$file") / 2))
  byte=$(od -An -tu1 -j "$offset" -N1 "$file" | tr -d ' ')
  printf -v format '\\%03o' $((byte ^ 255))
  # shellcheck disable=SC2059
  printf "$format" | dd of="$file" bs=1 seek="$offset" conv=notrunc status=none
}

tampered_backup_refused() {
  local copy=$work/tamper/tampered.dhowbak code
  install -d -m 0700 "$work/tamper"
  cp -- "$backup_file" "$copy"
  if [[ ${DHOW_M9_BREAK:-} != tamper ]]; then flip_one_byte "$copy"; fi
  code=$(exit_code_of "$work/tamper-verify.out" host_backup verify "$copy" --key-file "$offsite")
  if ((code < 80 || code > 89)); then
    why "verify of a file with one changed byte exited $code and not 80 to 89: $(tr '\n' '|' <"$work/tamper-verify.out")"
    return 1
  fi
  printf '    verify exited %s: %s\n' "$code" "$(head -n 1 "$work/tamper-verify.out")"
  code=$(exit_code_of "$work/tamper-restore.out" host_backup restore "$copy" --key-file "$offsite" --config-target "$work/tamper/out" --work-dir "$work/stage")
  if ((code < 80 || code > 89)); then
    why "restore of the same file exited $code and not 80 to 89: $(tr '\n' '|' <"$work/tamper-restore.out")"
    return 1
  fi
  [[ ! -e $work/tamper/out ]]
}

foreign_keyring() {
  local dir=$1
  install -d -m 0700 "$dir"
  printf 'kek 1 %s\n' "$(head -c 32 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=\n')" >"$dir/keyring"
  chmod 600 "$dir/keyring"
}

backup_refuses_foreign_keyring() {
  local code refused=$work/refused
  foreign_keyring "$work/foreign"
  if [[ ${DHOW_M9_BREAK:-} == keyring ]]; then cp -- "$work/server/keyring" "$work/foreign/keyring"; fi
  keyring_file=$work/foreign/keyring
  code=$(exit_code_of "$work/foreign-create.out" host_backup create --out "$refused" --config "$work/foreign" --key-file "$offsite" --pg-dump "$pg_dump_tool")
  keyring_file=
  if [[ $code != 79 ]] || ! grep -q 'KEYRING_MISMATCH' "$work/foreign-create.out"; then
    why "create with a keyring that is not the keyring of the database exited $code: $(tr '\n' '|' <"$work/foreign-create.out")"
    return 1
  fi
  printf '    create exited 79: %s\n' "$(grep -m1 KEYRING_MISMATCH "$work/foreign-create.out")"
  [[ -z $(find "$refused" -name '*.dhowbak' 2>/dev/null) ]]
}

server_refuses_foreign_keyring() {
  local code keyring=$work/foreign/keyring
  local boot_env=(DHOW_DEV=true DHOW_LISTEN_ADDR=127.0.0.1:18080 DHOW_PUBLIC_URL=http://localhost:1 DHOW_DATABASE_URL_FILE="$work/db-url")
  boot_env+=(DHOW_SECRET_KEY_FILE="$work/server/secret-key" DHOW_KEYRING_FILE="$keyring" DHOW_BLOB_DIR="$work/foreign/blobs") # allow-secret
  foreign_keyring "$work/foreign"
  if [[ ${DHOW_M9_BREAK:-} == keyring ]]; then cp -- "$work/server/keyring" "$keyring"; fi
  code=$(exit_code_of "$work/foreign-boot.out" env "${boot_env[@]}" timeout 120 "$host_bin")
  if [[ $code != 79 ]] || ! grep -q 'KEYRING_MISMATCH' "$work/foreign-boot.out"; then
    why "a server with a keyring that is not the keyring of the database exited $code: $(tail -n 5 "$work/foreign-boot.out" | tr '\n' '|')"
    return 1
  fi
  printf '    the server exited 79 before it served anything: %s\n' "$(grep -m1 -o 'KEYRING_MISMATCH[^"]*' "$work/foreign-boot.out")"
}

audit_verified() {
  local min=$1 checked
  api "$work/audit" GET "/api/v1/organizations/$org_id/audit-events/verify" '' "${session[@]}" >/dev/null || return 1
  grep -qF '"Valid":true' "$work/audit.body" || { why "the audit chain: $(head -c 400 "$work/audit.body")"; return 1; }
  checked=$(json_number "$work/audit.body" Checked)
  ((checked >= min)) || { why "the chain has $checked events and not $min or more"; return 1; }
  audit_before=$checked
  printf '    %s audit events, the chain is valid\n' "$checked"
}

seeded_data_found() {
  local scope name path
  api "$work/env" GET "$(env_path)" '' "${session[@]}" >/dev/null || return 1
  grep -qF '"Name":"production"' "$work/env.body" || { why "no production environment: $(head -c 300 "$work/env.body")"; return 1; }
  for scope in "${seeded_secrets[0]}:/api/v1/organizations/$org_id" "${seeded_secrets[1]}:$(project_path)" "${seeded_secrets[2]}:$(env_path)"; do
    name=${scope%%:*}
    path=${scope#*:}/secrets
    api "$work/list" GET "$path" '' "${session[@]}" >/dev/null || return 1
    grep -qF "\"$name\"" "$work/list.body" || { why "$path has no $name"; return 1; }
  done
  api "$work/chan-list" GET "$(project_path)/notification-channels" '' "${session[@]}" >/dev/null || return 1
  [[ $(grep -o '"HasSecret"' "$work/chan-list.body" | wc -l) == 5 ]] || { why "the project has not its 5 channels"; return 1; }
  target_ready web
}

sign_in() {
  local status
  status=$(api "$work/login-again" POST /api/v1/sessions "$(printf '{"Email":"%s","Password":"%s"}' "$owner_email" "$password")")
  [[ $status == 200 ]] || { why "sign-in answered $status $(json_field "$work/login-again.body" Code)"; return 1; }
  session_cookie=$(sed -n 's/^[Ss]et-[Cc]ookie: \([^=;]*dhow_session=[^;]*\);.*/\1/p' "$work/login-again.head" | tr -d '\r' | head -1)
  csrf_token=$(json_field "$work/login-again.body" CsrfToken)
  [[ -n $session_cookie && -n $csrf_token ]] || return 1
  session=(--header "Cookie: $session_cookie" --header "X-CSRF-Token: $csrf_token")
  needle "session cookie after the restore" "${session_cookie#*=}"
  needle "CSRF token after the restore" "$csrf_token"
  api "$work/me-again" GET /api/v1/me '' "${session[@]}" >/dev/null
  [[ $(json_field "$work/me-again.body" OrganizationId) == "$org_id" ]]
}

api_token_survived() {
  [[ $(api "$work/token-check" GET "$(project_path)" '' --header "$(bearer)") == 200 ]]
}

channel_opens_again() {
  local name=$1 id=$2 service=$3 text=$4 before got
  before=$(rcount "service=$service" "contains=$text") || return 1
  test_send "after-$name" "$id" || return 1
  for _ in $(seq 120); do
    got=$(rcount "service=$service" "contains=$text") || got=0
    ((got > before)) && return 0
    sleep 1
  done
  why "the $name channel sent nothing after the restore"
  return 1
}

sealed_secrets_open() {
  channel_opens_again slack "$ch_slack" slack 'رسالة اختبار من داو' &&
    channel_opens_again discord "$ch_discord" discord 'Test message from Dhow' &&
    channel_opens_again telegram "$ch_telegram" telegram 'رسالة اختبار من داو' || return 1
  test_send after-webhook "$ch_hook" && arrives service=webhook signed=1 "key=$test_event"
}

stage_pre_destroy_logs() {
  install -d -m 0700 "$work/prelogs"
  docker compose logs --no-color --timestamps server >"$work/prelogs/server.log" 2>&1
  docker compose logs --no-color --timestamps "$runner_service" >"$work/prelogs/runner.log" 2>&1
  docker compose logs --no-color --timestamps db >"$work/prelogs/postgres.log" 2>&1
}

wipe_volume() {
  docker run --rm --volume "${COMPOSE_PROJECT_NAME}_$1:/volume" --entrypoint find "$DHOW_DEV_GO_IMAGE" /volume -mindepth 1 -delete
}

database_and_config_destroyed() {
  docker compose rm --stop --force --volumes server db "$runner_service" >/dev/null 2>&1 || return 1
  docker volume rm "${COMPOSE_PROJECT_NAME}_pgdata" >/dev/null || return 1
  wipe_volume "${state_volumes[0]}" && wipe_volume "${state_volumes[1]}" && wipe_volume blobs || return 1
  docker run --rm --volume "$work:/work" --entrypoint rm "$DHOW_DEV_GO_IMAGE" -rf -- /work/server || return 1
  [[ ! -e $work/server ]] || return 1
  gone_at=$(now_us)
}

restored() {
  docker compose up --detach --wait db >/dev/null 2>&1 || { why "the new database did not become healthy"; return 1; }
  write_db_url || return 1
  host_backup restore "$backup_file" --key-file "$offsite" --pg-restore "$pg_restore_tool" --in-place --in-place-root "$work" \
    --work-dir "$work/stage" --force --confirm replace-dhow >"$work/restore.out" 2>&1 || {
    cat -- "$work/restore.out" >&2
    return 1
  }
  cat -- "$work/restore.out"
  restored_at=$(now_us)
  [[ -s $work/server/keyring && -s $work/server/secret-key ]]
}

restore_refused_without_confirmation() {
  local code
  code=$(exit_code_of "$work/restore-refused.out" host_backup restore "$backup_file" --key-file "$offsite" --pg-restore "$pg_restore_tool" \
    --in-place --in-place-root "$work" --work-dir "$work/stage")
  if [[ $code != 92 ]]; then
    why "a restore with no --force and no confirmation exited $code and not 92: $(tr '\n' '|' <"$work/restore-refused.out")"
    return 1
  fi
  printf '    restore exited 92: %s\n' "$(head -n 1 "$work/restore-refused.out")"
  api_token_survived
}

fake_runner_stand_ins() {
  docker run --rm --volume "${COMPOSE_PROJECT_NAME}_blobs:/volume" --entrypoint touch "$DHOW_DEV_GO_IMAGE" /volume/no-artifact-in-this-drill || return 1
  docker run --rm --volume "${COMPOSE_PROJECT_NAME}_${state_volumes[0]}:/volume" --entrypoint mkdir "$DHOW_DEV_GO_IMAGE" -p /volume/.local/share/containers/storage
}

restored_files_belong_to_the_command() {
  local file=$work/server/keyring uid mode
  uid=$(stat -c %u "$file")
  mode=$(stat -c %a "$file")
  [[ $uid == "$(id -u)" && $mode == 600 ]] || { why "the restored keyring is uid $uid mode $mode, and this command ran as uid $(id -u)"; return 1; }
  [[ $uid != "$container_uid" ]] || { why "the user of this command is the container user, so the chown step proves nothing here"; return 1; }
  printf '    the restored keyring belongs to uid %s, the user who ran the command, and not to uid %s that the container needs\n' "$uid" "$container_uid"
}

chown_step_makes_the_keyring_right() {
  docker run --rm --volume "$work/server:/config" --entrypoint chown "$DHOW_DEV_GO_IMAGE" "$container_uid:$container_uid" /config/keyring || return 1
  [[ $(stat -c '%u %a' "$work/server/keyring") == "$container_uid 600" ]]
}

server_answers_ready() {
  docker compose up --detach server >/dev/null 2>&1 || { why "the server did not start"; return 1; }
  wait_http "$base/api/v1/health/ready" 900 || { why "the server never answered /api/v1/health/ready"; return 1; }
  ready_at=$(now_us)
}

print_rto() {
  printf '\n'
  printf 'RTO: %s seconds from "the database is gone" to "the server answers ready"\n' "$(seconds_between "$gone_at" "$ready_at")"
  printf '     new database up and healthy, then restore: %s s; the server starts and answers ready: %s s\n' \
    "$(seconds_between "$gone_at" "$restored_at")" "$(seconds_between "$restored_at" "$ready_at")"
  printf '     backup file: %s bytes; measured on %s CPUs, %s MiB of memory, kernel %s, Docker %s\n' "$(stat -c %s "$backup_file")" "$(nproc)" \
    "$(awk '/^MemTotal:/ { printf "%d", $2 / 1024 }' /proc/meminfo)" "$(uname -r)" "$(docker version --format '{{.Server.Version}}')"
  printf '     load average at the end: %s\n' "$(cut -d' ' -f1-3 /proc/loadavg)"
}

runner_is_new() {
  [[ $registration_token != "${old_registration_token:-}" && -n $runner_id && $runner_id != "${old_runner_id:-}" ]]
}

backup_swept() {
  grep -qF "$backups" "$work/sweep.out" || { why "the sweep output does not name $backups"; return 1; }
  printf '    swept as a file: %s\n' "$backup_file"
}
