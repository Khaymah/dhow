#!/usr/bin/env bash
set -uo pipefail

src=/run/dhow-vm
work=/root/dhow-e2e
console=/dev/ttyS0
log=/var/log/dhow-updater-e2e.log
feed=https://10.0.2.2:8443
base=http://127.0.0.1:8080
bin=/usr/local/bin/dhow-server
cred=/etc/dhow/credentials
env_file=/etc/dhow/dhow.env
pg_port=5432
wait_step=0.2
settle_seconds=900
quiet_seconds=240

mkdir -p "$work"
exec > >(tee -a "$log" "$console") 2>&1
tee_pid=$!

ok() { printf '  ok    %s\n' "$1"; }
bad() {
  printf '  FAIL  %s\n' "$1"
  printf '%s\n' "$1" >>"$work/failed"
}
expect() {
  local what=$1
  shift
  if "$@"; then ok "$what"; else bad "$what"; fi
}
finish() {
  local verdict=PASS
  [[ -s $work/failed ]] && verdict=FAIL
  [[ ${1:-} == FAIL ]] && verdict=FAIL
  printf '\nDHOW-VM-TEST: %s\n' "$verdict"
  exec >/dev/null 2>&1
  wait "$tee_pid"
  sync
  systemctl poweroff
  exit 0
}
die() {
  printf 'updater-e2e: %s\n' "$1" >&2
  bad "$1"
  "$bin" update status 2>&1 | tail -n 40
  ls -la /var/lib/dhow/update /var/lib/dhow-update 2>&1
  systemctl status --no-pager dhow-update.path dhow-update.timer 2>&1 | tail -n 20
  journalctl --no-pager -n 80 -u dhow-update -u dhow-update.path -u dhow-update-recover 2>&1 | tail -n 80
  journalctl --no-pager -n 30 -u dhow 2>&1 | grep -v '"http request"' | tail -n 30
  sandbox_probe
  finish FAIL
}
restore_probe() {
  local work=/var/lib/dhow-dryrun/work backup args=() p
  for p in "$@"; do args+=(-p "$p"); done
  backup=$(find /var/lib/dhow-update/backups -name '*.dhowbak' -printf '%T@ %p\n' 2>/dev/null | sort -n | tail -n 1 | cut -d' ' -f2-)
  [[ -n $backup ]] || { printf 'probe: no backup to try\n'; return; }
  install -d -o dhow -g dhow -m 0700 "$work" "$work/w"
  install -o dhow -g dhow -m 0600 "$backup" "$work/probe.dhowbak"
  install -o dhow -g dhow -m 0400 "$cred/dhow-backup-key" "$work/key"
  install -o dhow -g dhow -m 0400 "$cred/dhow-update-database-url" "$work/db"
  install -o dhow -g dhow -m 0400 "$cred/dhow-update-admin-url" "$work/admin"
  printf '#!/bin/sh\npg_restore "$@" 2>>%s/pgr.err\n' "$work" | install -o dhow -g dhow -m 0700 /dev/stdin "$work/pgr"
  printf 'probe: migrate dry-run as dhow on %s\n' "$backup"
  systemd-run --quiet --wait --pipe --collect -p User=root -p WorkingDirectory="$work" -p Environment=HOME="$work" -p ReadWritePaths=/var/lib/dhow-dryrun \
    -p EnvironmentFile="$env_file" -p Environment=DHOW_DATABASE_URL_FILE="$work/db" "${args[@]}" -- \
    /usr/bin/setpriv --reuid=dhow --regid=dhow --clear-groups -- "$bin" migrate dry-run --against-backup "$work/probe.dhowbak" \
    --key-file "$work/key" --work-dir "$work/w" --pg-restore "$work/pgr" --admin-url-file "$work/admin" 2>&1 | tail -n 8
  printf 'probe: pg_restore said:\n'
  head -c 2000 "$work/pgr.err" 2>&1
  rm -rf "$work"
}
probe_exec() {
  local target=$1 args=() p
  shift
  for p in "$@"; do args+=(-p "$p"); done
  systemd-run --quiet --wait --pipe --collect -p User=root "${args[@]}" -- \
    /usr/bin/setpriv --reuid=dhow --regid=dhow --clear-groups -- "$target" version >/dev/null 2>&1
}
sandbox_probe() {
  local props=() i target=/var/lib/dhow-dryrun/e2e-probe
  mapfile -t props < <(sed -n '/^NoNewPrivileges=/,$p' /etc/systemd/system/dhow-update.service | grep -v '^$')
  install -o dhow -g dhow -m 0700 "$bin" "$target" 2>&1
  printf 'probe: kernel %s, %s\n' "$(uname -r)" "$(systemctl --version | head -n 1)"
  ls -la /var/lib/dhow-dryrun 2>&1
  probe_exec "$target" && printf 'probe: exec as dhow works with no sandbox\n'
  if probe_exec "$target" "${props[@]}"; then
    printf 'probe: exec as dhow works under the full helper sandbox\n'
  else
    printf 'probe: exec as dhow fails under the full helper sandbox\n'
    for i in "${!props[@]}"; do
      probe_exec "$target" "${props[@]:0:i}" "${props[@]:i+1}" && printf 'probe: works without %s\n' "${props[$i]}"
    done
  fi
  rm -f "$target"
  restore_probe "${props[@]}"
  journalctl -k --no-pager -n 200 2>&1 | grep -i -E 'apparmor|audit|denied|seccomp|landlock' | tail -n 20
}
phase() { printf '%s\n' "$1" >"$work/phase"; }

version() { "$bin" version | awk '{print $2; exit}'; }
running_matches_installed() {
  local pid
  pid=$(systemctl show -p MainPID --value dhow)
  [[ $pid -gt 0 ]] && [[ $(sha256sum "/proc/$pid/exe" | cut -d' ' -f1) == "$(sha256sum "$bin" | cut -d' ' -f1)" ]]
}
ready() { curl -fsS --max-time 5 "$base/api/v1/health/ready" >/dev/null 2>&1; }
wait_ready() {
  for _ in $(seq 120); do
    ready && return 0
    sleep 2
  done
  return 1
}
journal_step() { "$bin" update status | awk '/OpenJournal/{f=1} f && /"Step"/{gsub(/[",]/, "", $2); print $2; exit}'; }
helper_idle() { ! systemctl is-active --quiet dhow-update.service && ! systemctl is-activating --quiet dhow-update.service 2>/dev/null; }
settle() {
  local deadline=$((SECONDS + settle_seconds))
  while ((SECONDS < deadline)); do
    if [[ -z $(journal_step) ]] && [[ ! -e /var/lib/dhow/update/request.json ]] && helper_idle && ready; then return 0; fi
    systemctl start --no-block dhow-update.service 2>/dev/null || true
    sleep 5
  done
  return 1
}
published() { curl -fsS --cacert "$work/ca.pem" -X POST "$feed/__publish?version=$1" >/dev/null; }
requests() { curl -fsS --cacert "$work/ca.pem" "$feed/__requests"; }
driver() { "$work/driver" "$@"; }
audit_count() {
  runuser -u postgres -- psql -X -At -d dhow -c "SELECT count(*) FROM \"AuditEvents\" WHERE \"Action\" = '$1'"
}
audited() {
  local deadline=$((SECONDS + 150))
  until (($(audit_count "$1") >= 1)); do
    ((SECONDS < deadline)) || return 1
    sleep 5
  done
}
audit_reason() {
  runuser -u postgres -- psql -X -At -d dhow -c "SELECT \"Data\"->>'Reason' FROM \"AuditEvents\" WHERE \"Action\" = '$1' ORDER BY \"Seq\" DESC LIMIT 1"
}

stop_helper_at() {
  local step=$1 deadline=$((SECONDS + 300))
  while ((SECONDS < deadline)); do
    if [[ $(journal_step) == "$step" ]]; then
      systemctl kill --signal=SIGKILL --kill-whom=all dhow-update.service
      return 0
    fi
    sleep "$wait_step"
  done
  return 1
}

refused() { ! "$@" >/dev/null 2>&1; }

consistent() { [[ $(version) == "$1" ]] && running_matches_installed && ready; }

offer() {
  published "$1" || die "the feed refused to publish $1"
  driver check >/dev/null || die "the update check failed for $1"
  driver apply -version "$1" >/dev/null || die "the apply request for $1 was refused"
}

install_packages() {
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q || die "apt-get update"
  apt-get install -y -q curl ca-certificates openssl postgresql-common gnupg || die "base packages"
  /usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y || die "the PGDG repository"
  apt-get install -y -q postgresql-18 postgresql-client-18 || die "postgresql-18"
  install -m 0644 "$src/ca.pem" /usr/local/share/ca-certificates/dhow-e2e.crt
  update-ca-certificates >/dev/null || die "the test CA"
}

provision_database() {
  local pw pu
  pw=$(openssl rand -hex 24)
  pu=$(openssl rand -hex 24)
  runuser -u postgres -- psql -X -v ON_ERROR_STOP=1 -d postgres <<SQL || die "the database roles"
\set pw '$pw'
\set pu '$pu'
CREATE ROLE dhow LOGIN PASSWORD :'pw';
CREATE DATABASE dhow OWNER dhow;
CREATE ROLE dhow_updater LOGIN NOSUPERUSER CREATEDB NOCREATEROLE NOREPLICATION PASSWORD :'pu';
GRANT dhow TO dhow_updater;
SQL
  umask 077
  install -d -o root -g root -m 0700 /etc/dhow "$cred"
  openssl rand -hex 32 >"$cred/dhow-secret-key"
  openssl rand -hex 32 >"$cred/dhow-backup-key"
  printf 'postgres://dhow:%s@/dhow?host=/var/run/postgresql&port=%s&sslmode=require\n' "$pw" "$pg_port" >"$cred/dhow-database-url"
  printf 'postgres://dhow:%s@127.0.0.1:%s/dhow?sslmode=require\n' "$pw" "$pg_port" >"$cred/dhow-update-database-url"
  printf 'postgres://dhow_updater:%s@127.0.0.1:%s/dhow?sslmode=require\n' "$pu" "$pg_port" >"$cred/dhow-update-admin-url"
  "$bin" keys init --file "$cred/dhow-keyring" || die "keys init"
}

install_service() {
  useradd --system --user-group --no-create-home --home-dir /var/lib/dhow --shell /usr/sbin/nologin dhow || die "useradd"
  install -o root -g root -m 0755 "$src/dhow-server-1.0.0" "$bin"
  install_packages
  provision_database
  cat >"$env_file" <<EOF
DHOW_PUBLIC_URL=https://dhow.test
DHOW_LISTEN_ADDR=127.0.0.1:8080
DHOW_TRUSTED_PROXIES=127.0.0.1/32
DHOW_LOG_LEVEL=info
DHOW_UPDATE_URL=$feed/
EOF
  chmod 600 "$env_file"
  install -d -o root -g root -m 0755 /var/lib/dhow-dryrun
  install -d -m 0755 /etc/motd.d
  for unit in dhow.service dhow-update.service dhow-update.path dhow-update.timer dhow-update-recover.service; do
    install -o root -g root -m 0644 "$src/units/$unit" "/etc/systemd/system/$unit"
  done
  systemctl daemon-reload
  systemctl enable --now dhow.service dhow-update.path dhow-update.timer dhow-update-recover.service || die "enable the units"
  wait_ready || die "dhow did not become ready"
}

resume_unit() {
  install -m 0755 "$src/guest.sh" "$work/guest.sh"
  cat >/etc/systemd/system/dhow-e2e.service <<EOF
[Unit]
Description=Continue the Dhow updater end to end test after a reboot
After=multi-user.target dhow.service

[Service]
Type=oneshot
ExecStart=$work/guest.sh resume

[Install]
WantedBy=multi-user.target
EOF
  systemctl enable dhow-e2e.service
  systemctl mask serial-getty@ttyS0.service
}

enroll() {
  local token
  token=$(journalctl -u dhow --no-pager | grep -o 'setup#[A-Za-z0-9_-]*' | tail -n 1 | cut -d'#' -f2)
  [[ -n $token ]] || die "no setup link in the dhow log"
  driver enroll -token "$token" || die "owner enrolment"
}

check_sandbox() {
  local pid
  pid=$(systemctl show -p MainPID --value dhow)
  expect "dhow cannot write /usr/local/bin" refused nsenter -t "$pid" -m touch /usr/local/bin/e2e-probe
  expect "dhow cannot write /etc/systemd" refused nsenter -t "$pid" -m touch /etc/systemd/e2e-probe
  expect "dhow can write its own request folder" nsenter -t "$pid" -m touch /var/lib/dhow/update/e2e-probe
  rm -f /var/lib/dhow/update/e2e-probe
  expect "the dhow user cannot replace the binary" refused runuser -u dhow -- cp /bin/true /usr/local/bin/dhow-server
  expect "the dhow user cannot write the dry run directory" refused runuser -u dhow -- touch /var/lib/dhow-dryrun/e2e-probe
}

case_button() {
  offer 1.0.1
  driver wait -want succeeded -timeout 15m >/dev/null || die "the button update did not finish"
  expect "the button update installs 1.0.1" consistent 1.0.1
  expect "the update was audited as requested" test "$(audit_count system.updates.apply_requested)" -ge 1
  expect "the update was audited as applied" audited system.updates.applied
}

case_health_rollback() {
  install -m 0755 /dev/stdin /usr/local/lib/dhow-e2e-gate <<'EOF'
#!/bin/sh
exec test "$(/usr/local/bin/dhow-server version | awk '{print $2; exit}')" != "1.0.2"
EOF
  install -d /etc/systemd/system/dhow.service.d
  printf '[Service]\nExecStartPre=/usr/local/lib/dhow-e2e-gate\n' >/etc/systemd/system/dhow.service.d/e2e-gate.conf
  systemctl daemon-reload
  offer 1.0.2
  driver wait -want rolled_back -timeout 20m >/dev/null || die "the failing release was not rolled back"
  expect "a release failing its health check is rolled back to 1.0.1" consistent 1.0.1
  expect "the rollback was audited" audited system.updates.rolled_back
  expect "the rollback audit carries a reason" test -n "$(audit_reason system.updates.rolled_back)"
  rm -f /etc/systemd/system/dhow.service.d/e2e-gate.conf /usr/local/lib/dhow-e2e-gate
  systemctl daemon-reload
}

case_kill() {
  local target=$1 step=$2 reboot=$3
  version >"$work/previous"
  offer "$target"
  stop_helper_at "$step" || die "the helper never reached the step $step for $target"
  ok "the helper was killed with SIGKILL at the step $step of $target"
  if [[ $reboot == yes ]]; then
    phase "after-$target"
    systemctl reboot
    sleep 600
    die "the guest did not reboot"
  fi
  systemctl start --no-block dhow-update.service
}

converged() {
  local target=$1 previous
  previous=$(cat "$work/previous")
  settle || die "the update of $target did not settle"
  if consistent "$target" || consistent "$previous"; then ok "after the kill the install converged on a whole version ($(version))"; else bad "after the kill the install is in between versions"; fi
  expect "no update journal is left open" test -z "$(journal_step)"
}

attention_journal='{"Schema":1,"RequestId":"0198f0a2-0000-7000-8000-0000000000aa","Reason":"user","Step":"attention","From":"1.0.4","To":"1.0.5","FromSha256":"","ToSha256":"","Backup":"","BinaryPrevious":"","Staged":"","RestoreDatabase":false,"Quiesced":false,"FailureCode":"NEEDS_ATTENTION","StartedAt":"2026-12-04T10:00:00Z"}'

case_gate() {
  systemctl stop dhow.service
  printf '%s\n' "$attention_journal" | install -m 0600 /dev/stdin /var/lib/dhow-update/journal.json
  expect "the gate exits 78 while an update needs the operator" test "$("$bin" update gate >/dev/null 2>&1; echo $?)" = 78
  phase after-gate
  systemctl reboot
  sleep 600
  die "the guest did not reboot"
}

after_gate() {
  sleep "$quiet_seconds"
  expect "dhow did not start after the reboot while the update needs the operator" test "$(systemctl is-active dhow.service)" != active
  expect "the update journal still says attention" test "$(journal_step)" = attention
  rm -f /var/lib/dhow-update/journal.json
  systemctl reset-failed dhow.service dhow-update-recover.service 2>/dev/null || true
  systemctl start dhow.service || die "dhow did not start once the journal was cleared"
  wait_ready || die "dhow did not become ready once the journal was cleared"
}

case_offline() {
  sed -i 's/^DHOW_UPDATE_CHECK=.*//' "$env_file"
  printf 'DHOW_UPDATE_CHECK=off\n' >>"$env_file"
  systemctl restart dhow.service
  wait_ready || die "dhow did not restart with the check off"
  local before after
  before=$(requests)
  sleep "$quiet_seconds"
  after=$(requests)
  expect "with DHOW_UPDATE_CHECK=off the feed saw no request in $quiet_seconds seconds" test "$before" = "$after"
  expect "the update check is refused when the check is off" refused "$work/driver" check
}

first_boot() {
  install -m 0755 "$src/driver" "$work/driver"
  install -m 0644 "$src/ca.pem" "$work/ca.pem"
  printf 'Guest: %s\n' "$(grep -m1 '^PRETTY_NAME=' /etc/os-release | cut -d= -f2-)"
  install_service
  resume_unit
  enroll
  check_sandbox
  case_button
  case_health_rollback
  case_kill 1.0.3 prepared yes
}

resume() {
  [[ -f /run/dhow-vm/ca.pem ]] || { mkdir -p /run/dhow-vm; mount -o ro /dev/disk/by-label/cidata /run/dhow-vm || true; }
  wait_ready || systemctl start dhow.service
  case $(cat "$work/phase") in
    after-1.0.3)
      converged 1.0.3
      case_kill 1.0.4 swap yes
      ;;
    after-1.0.4)
      converged 1.0.4
      case_kill 1.0.5 swap no
      converged 1.0.5
      case_gate
      ;;
    after-gate)
      after_gate
      case_offline
      finish
      ;;
    *) die "unknown phase" ;;
  esac
}

if [[ ${1:-} == resume ]]; then resume; else first_boot; fi
