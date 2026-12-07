#!/usr/bin/env bash
# shellcheck disable=SC2317
set -uo pipefail

src=/run/dhow-vm
work=/root/dhow-server-vm
console=/dev/ttyS0
log=/var/log/dhow-server-vm.log
bin=/usr/local/bin/dhow-server
base=http://127.0.0.1:8080
request_dir=/var/lib/dhow/update
pg_port=5432

mkdir -p "$work"
exec > >(tee -a "$log" "$console") 2>&1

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
  sync
  systemctl poweroff
  exit 0
}
backup_runs() {
  systemctl start dhow-backup.service && return 0
  journalctl --no-pager -n 40 -u dhow-backup 2>&1 | tail -n 40
  return 1
}
die() {
  bad "$1"
  journalctl --no-pager -n 80 -u dhow -u dhow-update -u dhow-backup 2>&1 | tail -n 80
  finish FAIL
}

mode_is() { [[ $(stat -c '%a %U:%G' "$1") == "$2" ]]; }
ready() { curl -fsS --max-time 5 "$base/api/v1/health/ready" >/dev/null 2>&1; }
wait_ready() {
  for _ in $(seq 90); do
    ready && return 0
    sleep 2
  done
  return 1
}
only_advisories() {
  grep -qx 'Everything looks good.' "$1" && return 0
  grep -qx 'Nothing blocks Dhow, but read the warnings above.' "$1" || return 1
  ! grep -E '^  (WARN|FAIL) ' "$1" | grep -v -e 'MPTCP, CVE-2026-98432' -e 'The keyring was never exported'
}
doctor_clean() {
  "$bin" doctor >"$work/doctor.log" 2>&1
  cat -- "$work/doctor.log"
  only_advisories "$work/doctor.log"
}
doctor_says() { grep -qE "$1" "$work/doctor.log"; }
unit_enabled() { systemctl is-enabled --quiet "$1"; }
timer_noticed() {
  systemctl disable --now dhow-update.timer || return 1
  "$bin" doctor >"$work/doctor.log" 2>&1
  cat -- "$work/doctor.log"
  doctor_says 'These systemd units are not enabled: dhow-update.timer'
}
timer_restored() {
  systemctl enable --now dhow-update.timer || return 1
  doctor_clean
}
helper_reported() {
  systemctl start dhow-update.service || return 1
  [[ -s $request_dir/host.json ]] && grep -q '"Schema":1' "$request_dir/host.json"
}

install_postgres() {
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q || die "apt-get update"
  apt-get install -y -q curl ca-certificates openssl postgresql-common gnupg || die "base packages"
  /usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y || die "the PGDG repository"
  apt-get install -y -q postgresql-18 postgresql-client-18 || die "postgresql-18"
}

provision_database() {
  local pw
  pw=$(openssl rand -hex 24)
  runuser -u postgres -- psql -X -v ON_ERROR_STOP=1 -d postgres <<SQL || die "the database role"
\set pw '$pw'
CREATE ROLE dhow LOGIN PASSWORD :'pw';
CREATE DATABASE dhow OWNER dhow;
SQL
  umask 077
  printf 'postgres://dhow:%s@127.0.0.1:%s/dhow?sslmode=require\n' "$pw" "$pg_port" >"$work/database-url"
}

install_server() {
  install -m 0755 "$src/dhow-server" "$work/dhow-server"
  install -m 0600 "$src/answers.yaml" "$work/answers.yaml"
  "$work/dhow-server" install --answers "$work/answers.yaml" --yes | tee "$work/install.log"
}

printf 'Guest: %s\n' "$(grep -m1 '^PRETTY_NAME=' /etc/os-release | cut -d= -f2-)"
install_postgres
provision_database
expect "dhow-server install finishes on this distribution" install_server
[[ -s $work/failed ]] && finish FAIL
wait_ready || die "dhow did not become ready"

expect "dhow is active" systemctl is-active --quiet dhow
expect "dhow is enabled" systemctl is-enabled --quiet dhow
expect "the installer printed the setup link" grep -q 'https://dhow.vm.test/setup#' "$work/install.log"
expect "healthcheck answers" env DHOW_LISTEN_ADDR=127.0.0.1:8080 "$bin" healthcheck
for f in /etc/dhow/credentials/dhow-secret-key /etc/dhow/credentials/dhow-database-url /etc/dhow/credentials/dhow-keyring /etc/dhow/dhow.env; do
  expect "$f is 600 root:root" mode_is "$f" "600 root:root"
done
for unit in dhow-update.path dhow-update.timer dhow-update-recover.service dhow-backup.timer; do
  expect "$unit is enabled" unit_enabled "$unit"
done

printf 'Doctor on a fresh install\n'
expect "the update helper writes its host checks" helper_reported
expect "doctor is green" doctor_clean
expect "doctor knows that no backup was taken yet" doctor_says 'No backup has been taken yet'
expect "doctor lists where the settings come from" doctor_says 'DHOW_SMTP_HOST comes from'

printf 'Daily backup and doctor\n'
expect "the backup service runs" backup_runs
expect "the helper writes its host checks again" helper_reported
expect "doctor is green with a backup" doctor_clean
expect "doctor reports the age of the backup" doctor_says 'The last backup is [0-9]+ hours old'

printf 'A timer that is switched off\n'
expect "disabling the update timer is noticed" timer_noticed
expect "enabling it again makes doctor green" timer_restored

finish "$([[ -s $work/failed ]] && echo FAIL || echo PASS)"
