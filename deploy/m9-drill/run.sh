#!/usr/bin/env bash
set -euo pipefail
umask 077

usage() {
  printf 'usage: %s\n' "$0" >&2
  printf 'Runs the M9 restore drill in Docker, on the stack of the M7 demo: Forgejo, Postgres, the server, a rootless Podman runner, a real\n' >&2
  printf 'sshd and the notification receiver. It seeds the secrets of three scopes, an environment, an SSH deploy target, five notification\n' >&2
  printf 'channels and the audit log, deploys a release, takes an encrypted backup with dhow-server backup create and verifies it, and shows\n' >&2
  printf 'that a backup with one changed byte, a keyring that is not the keyring of the database and a restore with no confirmation are all refused. Then it destroys the\n' >&2
  printf 'database and the config directory, brings up a new database, restores the backup and starts the server, and measures the time from\n' >&2
  printf '"the database is gone" to "the server answers ready". After the restore it checks that sign-in works, that the sealed secrets open\n' >&2
  printf '(a test message through every channel), that the audit chain verifies, that a new runner registers and that a deploy passes, that\n' >&2
  printf 'the restored files belong to the user who ran the command and the chown step gives the keyring to the container user, and that a\n' >&2
  printf 'server with a keyring that is not the keyring of the database exits with KEYRING_MISMATCH before it serves. It ends with the leak sweep,\n' >&2
  printf 'run on the backup file as well. The backup commands run on the host, as the Compose guide describes, so the host reaches the database\n' >&2
  printf 'container by its address on the Docker network. Needs Docker with Compose v2 and cgroup v2.\n' >&2
  printf 'Settings: DHOW_M9_PORT (8790), DHOW_M9_DB_PORT (55790), DHOW_M9_REGISTRY_PORT (55791), DHOW_M9_SUBNET (10.231.140.0/24),\n' >&2
  printf 'DHOW_M9_RUNNER=fake uses the fake runner for a machine without cgroup v2: it skips the steps that run a pipeline (the two deploys)\n' >&2
  printf 'and says so, DHOW_M9_COMPOSE_EXTRA adds a Compose file, DHOW_M9_BREAK=tamper or keyring makes a refusal case receive a valid input,\n' >&2
  printf 'which must fail the drill, DHOW_DEMO_KEEP=1 keeps the stack.\n' >&2
  exit 2
}
[[ ${1:-} != -h && ${1:-} != --help ]] || usage
(($# == 0)) || usage

export DHOW_DEMO_PORT=${DHOW_M9_PORT:-8790}
export DHOW_DEMO_DB_PORT=${DHOW_M9_DB_PORT:-55790}
export DHOW_DEMO_REGISTRY_PORT=${DHOW_M9_REGISTRY_PORT:-55791}
export DHOW_DEMO_SUBNET=${DHOW_M9_SUBNET:-10.231.140.0/24}
export DHOW_DEMO_FORGEJO_IP=${DHOW_M9_FORGEJO_IP:-10.231.140.10}
export DHOW_M6_SSHD_IP=${DHOW_M9_SSHD_IP:-10.231.140.20}
export DHOW_M6_COMPOSE_HOST_IP=${DHOW_M9_COMPOSE_HOST_IP:-10.231.140.30}
export DHOW_M7_NOTIFY_IP=${DHOW_M9_NOTIFY_IP:-10.231.140.40}
export COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-dhow-m9}
token_name='m9 drill'
sealed_environment=production
sealed_creates_environment=1
sshd_ip=$DHOW_M6_SSHD_IP
m9_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
export DHOW_DEMO_COMPOSE_EXTRA="$m9_dir/../m6-demo/compose.yaml:$m9_dir/../m7-demo/compose.yaml:$m9_dir/compose.yaml${DHOW_M9_COMPOSE_EXTRA:+:$DHOW_M9_COMPOSE_EXTRA}"
if [[ ${DHOW_M9_RUNNER:-} == fake ]]; then
  export DHOW_DEMO_COMPOSE_EXTRA="$DHOW_DEMO_COMPOSE_EXTRA:$m9_dir/compose.fake.yaml"
  export COMPOSE_PROFILES=fake-runner
fi

# shellcheck source=deploy/m4-demo/lib.sh
. "$m9_dir/../m4-demo/lib.sh"
# shellcheck source=deploy/m4-demo/project.sh
. "$demo_dir/project.sh"
# shellcheck source=deploy/m5-demo/lib.sh
. "$m9_dir/../m5-demo/lib.sh"
# shellcheck source=deploy/m6-demo/lib.sh
. "$m9_dir/../m6-demo/lib.sh"
# shellcheck source=deploy/m6-demo/pipeline.sh
. "$m9_dir/../m6-demo/pipeline.sh"
# shellcheck source=deploy/m7-demo/notify.sh
. "$m9_dir/../m7-demo/notify.sh"
# shellcheck source=deploy/m7-demo/scenario.sh
. "$m9_dir/../m7-demo/scenario.sh"
# shellcheck source=deploy/m9-drill/lib.sh
. "$m9_dir/lib.sh"

if [[ ${DHOW_M9_RUNNER:-} == fake ]]; then
  runner_service=fake-runner
  state_volumes=(fake-runner-state fake-runner-dev)
  sandbox=0
fi

finish() {
  local code=$?
  (exit "$code")
  teardown
}

skipped() { printf '  SKIP  %s (%s)\n' "$1" "$2"; }

prerequisites
prepare_work
install -d -m 0755 "$work/bin"
trap finish EXIT
clean_start
: >"$work/needles"
captures=$work/captures
sweep_extra=$work/backups:$work/prelogs
install -d -m 0755 "$work/keys-ssh"
: >"$work/keys-ssh/authorized_keys"
chmod 0644 "$work/keys-ssh/authorized_keys"

say "The stack of the M7 demo, with the notification receiver and the SSH target"
need "the receiver is built, runs behind the hosts of the four services and answers over TLS with its own CA" notify_receiver
need "the dhow-git image is built and pushed to a TLS registry" checkout_image
if ((sandbox)); then
  need "the SSH plugin is built from its Dockerfile and pushed under its official name" plugin_images
fi
docker compose up --detach --build db server forgejo "$runner_service" tools sshd >/dev/null
need "the server starts and prints its setup link" server_ready
need "the owner and the organization are set up" setup_owner
needle "session cookie" "${session_cookie#*=}"
needle "CSRF token" "$csrf_token"
needle "owner password" "$password"
need "the runner registers and comes online" runner_online
old_runner_id=$runner_id
old_registration_token=$registration_token
needle "runner registration token" "$registration_token"
need "an API token is made" api_token
need "Forgejo has a user and an empty repository" forgejo_repo
need "the sshd is up" hosts_up
if ((sandbox)); then
  need "the pipeline reaches Forgejo before the project is linked" first_push
fi
need "a project is made" project
need "the repository is linked and its host key is pinned after a fingerprint check" link
need "Forgejo has the read-only deploy key and the webhook" forgejo_hooks

say "Seed: secrets, an environment, a deploy target, notification channels and audit events"
need "a secret in each scope, a registry password and the production environment are stored" sealed_values
need "the access key of the target is made and stored as a secret of the environment" own_key
need "the private key is stored as the secret $key_secret and no response shows it back" store_target_key
need "the public key is allowed on the sshd" authorize_key sshd "$(cat -- "$work/target-key.pub")"
need "the target web is made with the server's address and the key secret" create_target web ssh "$sshd_ip" "\"KeySecretName\":\"$key_secret\","
need "the host key of the sshd is read from the server itself" pending_host_key web sshd
need "the right fingerprint is confirmed" confirm_host_key web
need "the target is ready" target_ready web
need "the secrets of the channels are made up" make_values
need "a webhook, a Slack, a Discord, a Telegram and an in-app channel are made" channels
check "no list of channels shows an address, a token or a secret" secrets_shown_once
if ((sandbox)); then
  need "a release deploys to the sshd" ship_release 'release one' healthy 'Release one'
  need "the run succeeds" run_ends "$current_run"
  check "the sshd serves release one" served /current/site/index.html 'release one'
else
  skipped "a release deploys to the sshd" "the fake runner runs no pipeline"
fi
need "the audit chain verifies and holds the events of the seed" audit_verified 10

say "Backup: create and verify, then the cases that must be refused"
need "the dhow-server binary the server runs is copied to the host, which runs the backup commands as the Compose guide says" host_binary
need "the backup key is made and kept off the config directory, as a copy off the machine" offsite_key
need "backup create writes one encrypted file with the database and the config directory" backup_created
need "backup verify opens every part and finds the keyring right" backup_verified
check "a backup with one changed byte fails verify with a BACKUP_ code, and restore refuses it before it changes anything" tampered_backup_refused
check "backup create refuses a keyring that is not the keyring of the database with KEYRING_MISMATCH and writes no file" backup_refuses_foreign_keyring
need "the logs before the loss are kept for the sweep" stage_pre_destroy_logs

say "Loss: the database and the config directory are destroyed, then restored"
need "the database, its volume, the config directory, the blob store and the runner state are gone" database_and_config_destroyed
need "a new database is up and the backup is restored into it, with the config directory back in place" restored
check "the restored files belong to the user who ran the command and not to the container user" restored_files_belong_to_the_command
need "the documented chown gives the keyring to the container user, mode 0600" chown_step_makes_the_keyring_right
need "the server starts on the restored data and answers ready" server_answers_ready
print_rto

say "After the restore"
check "a restore over the database that now holds data is refused without --force and the confirmation, and changes nothing" restore_refused_without_confirmation
need "sign-in works with the old password" sign_in
check "the API token made before the loss still works" api_token_survived
check "the environment, the three secrets, the five channels and the target are all there" seeded_data_found
check "every channel sends a test message again, so every sealed secret opens with the restored keyring, and the webhook signature is valid" sealed_secrets_open
check "the audit chain verifies and has at least the events it had" audit_verified "$audit_before"
check "a server with a keyring that is not the keyring of the database exits with KEYRING_MISMATCH before it serves" server_refuses_foreign_keyring
need "a new runner starts on a clean state, registers on the restored server and comes online" new_runner
check "the runner is a new one, with a new identity and a new token" runner_is_new
needle "runner registration token after the restore" "$registration_token"
if ((sandbox)); then
  need "release two deploys through the restored project, with the restored sealed deploy key and secrets" ship_release 'release two' healthy 'Release two'
  need "the run succeeds" run_ends "$current_run"
  check "the sshd serves release two" served /current/site/index.html 'release two'
else
  skipped "release two deploys through the restored project" "the fake runner runs no pipeline"
fi

say "The credential leak sweep, run on the backup file as well"
if ((!sandbox)); then
  need "the blob store holds a marker file and the runner state an empty Podman storage, which the fake runner does not make and the sweep expects" fake_runner_stand_ins
fi
need "the answers of the secrets, keys and tokens routes are kept for the sweep" capture_all
check "no credential, no secret value, no keyring key and no password is stored in clear anywhere, the backup file included" leak_sweep
check "the sweep read the backup file" backup_swept

summary
((failed == 0))
