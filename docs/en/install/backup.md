[العربية](../../install/backup.md)

# Backup and restore

The `dhow-server backup` command takes one encrypted backup, verifies it, and restores it. The commands are `create`, `list`, `verify` and `restore`, and `dhow-server migrate dry-run --against-backup` tries an upgrade before you make it. The file format and the restore rules are in [ADR-0121](../../../Plan/ADR/0121-backup-format-and-restore-rules.md), and the operations are in [ADR-0128](../../../Plan/ADR/0128-backup-operations.md).

## What a backup holds

The file is named `dhow-backup-<version>-<UTC date>.dhowbak`. It is encrypted as a whole with AES-256-GCM in chunks of 1 MiB, so Dhow detects any changed byte and any chunk that is missing or moved.

| Part | What it holds |
|---|---|
| `database.pgdump` | The whole database in `pg_dump --format=custom` format, with the logs and the audit log |
| `config.tar` | The config directory: `/etc/dhow` with systemd, or `.env` and the `secrets/` directory with Compose. It holds `DHOW_SECRET_KEY` and the [keyring](keys.md) |
| `manifest.json` | The Dhow version, the schema number, the minimum version, the date, a sha256 sum of every part, and the check values of the keyring |

**Not in it:** the directory of built files, `DHOW_BLOB_DIR` (the `blobs` volume with Compose). The built files and the cache are made again, and the runs keep their history. If you want to keep that directory, copy it with another tool next to the backup.

## The key and the keyring

**Warning: if you lose the backup key, no backup made with it can be opened.** There is no way to recover it, and Dhow keeps no spare key.

- The backup key is a file of 32 random bytes, raw or as 64 hex characters. It is separate from `DHOW_SECRET_KEY` and from the keyring, so one leak is not enough to open the rest.
- The installer (`dhow-server install`) creates it at `/etc/dhow/credentials/dhow-backup-key` with systemd, and at `secrets/dhow-backup-key` with Compose, with mode `0600`. With systemd root owns it. With Compose root owns it when the installer made it, and the user that ran `init.sh` owns it when `init.sh` made it. The container never reads this key: the `backup` command reads it on the host. You can run the installer again safely: it never changes a key that is there. `dhow-server doctor` checks that it exists, and its mode and its owner.
- With a manual install, create it yourself: `umask 077 && openssl rand -hex 32 > /etc/dhow/credentials/dhow-backup-key`.
- Copy the key to a place that is not this machine, such as a password manager. Do not keep it next to the backup files: whoever holds the file and the key holds all your secrets.
- The `config.tar` inside every backup holds the backup key itself, but encrypted with itself, so it does not help you recover a lost key.
- The backup carries the keyring, and `manifest.json` carries its check values. A restore does not touch the database before it checks that the keyring matches the check values, and it stops with code `79` when they differ. The details are in [Keyring](keys.md#backups-and-export).

## Take a backup

With systemd, as root. The `CREDENTIALS_DIRECTORY` variable makes the command read the database address, the keyring and the backup key from the same files the service reads:

```sh
sudo CREDENTIALS_DIRECTORY=/etc/dhow/credentials dhow-server backup create
```

| Option | Effect |
|---|---|
| `--out DIR` | The backup directory. The default is `/var/lib/dhow-update/backups`. The command creates it with mode `0700`, and refuses a directory that others can open or that the user running the command does not own |
| `--config PATH` | A config path that goes into the backup, and it can repeat. The default is `/etc/dhow`. The keyring file must be inside one of them |
| `--key-file FILE` | The backup key file. The default is the systemd credential named `dhow-backup-key` |
| `--pg-dump CMD` | The `pg_dump` command to run, for example a command inside a container. The default is `pg_dump`, and it must be version 18 or newer |

Before it writes anything, the command checks that the keyring is the keyring of the database, and that there is enough space: twice the size of the database and the config files, plus 16 MiB, because the parts are prepared in a temporary directory before they are encrypted. When the space is not enough it stops with code `91` and writes nothing. The database password reaches `pg_dump` in the process environment, and never shows in the command or in the messages.

### The limit and the retention

The command sets no limit by itself. Set the two variables in the environment, or in `/etc/dhow/dhow.env` for the service, as in [Server variables](configuration.md#server-variables):

- `DHOW_BACKUP_MAX_BYTES` is the largest size of one backup. The command estimates the size (the database plus the config files) before it writes anything, and stops with code `96` when it is over the limit, so it creates no file and no directory. This check before writing is only an estimate, because it counts the size of the database on disk and `pg_dump` compresses the file. After the file is written the command compares its real size with the limit, and this check is exact: when the file is larger than the limit the command removes it and exits with code `96`, and it prunes no old backup in that run.
- `DHOW_BACKUP_KEEP` is the number of good backups that stay in the directory after each new backup. The command opens every file and verifies it before it counts it as good. It deletes only a good file beyond the count, never deletes the new backup, and deletes only a file whose name has the backup form in the `--out` directory. A damaged file, or a file made with another key, stays where it is with a warning and is not counted as good. When the variable is not set nothing is deleted. When a deletion fails the command exits with code `97`, and the new backup is good.

Every backup you keep costs space, so work out `DHOW_BACKUP_KEEP` times `DHOW_BACKUP_MAX_BYTES` before you choose them.

### A daily backup

The installer asks: "Take an encrypted backup every day?". The default is no. On yes it installs `dhow-backup.service` and `dhow-backup.timer` and turns the timer on. The timer runs every day at about 03:00, with a random delay of up to 30 minutes, and runs at start if the machine was off at that time. The service sets `DHOW_BACKUP_KEEP=7`, and a value in `dhow.env` wins over it. The service runs as root, not as the `dhow` user, because it reads files that root owns with mode `0600`: the backup key and the keyring. It runs with an empty capability set (`CapabilityBoundingSet` is empty) and `NoNewPrivileges`, and it writes only to its own state directory. The other sandbox options are the same as in the `dhow` service.

For a run without questions, add `daily_backup: true` to the answers file. To turn it off, set it to `false` and run the installer again: it stops the timer and deletes its files, and does not delete the key. The installer (and `uninstall`) deletes only the two files it wrote itself, the ones whose content equals its own files exactly. When you edited one or wrote it yourself, it leaves it where it is and prints one line that names the file. Removing `/etc/dhow` with `uninstall --purge` removes the backup key too, and the backups in `/var/lib/dhow-update/backups` cannot be opened without it, so copy the key first.

```sh
systemctl list-timers dhow-backup.timer
systemctl start dhow-backup.service
journalctl -u dhow-backup.service
```

With Compose the installer installs no timer. Run the Compose command from [With Compose](#with-compose) from cron or from a systemd timer.

## List and verify

```sh
dhow-server backup list
dhow-server backup verify /var/lib/dhow-update/backups/dhow-backup-1.4.0-20261203T030000Z.dhowbak --key-file /etc/dhow/credentials/dhow-backup-key
```

`list` shows the files in `--out` whose names have the backup form. `verify` opens every part and checks the sha256 sum of each part, and that the keyring inside the backup matches the check values in `manifest.json`. It touches no database. Run it after you copy the file to another place, and before you need the file.

## Restore

```sh
systemctl stop dhow
dhow-server backup restore /var/lib/dhow-update/backups/dhow-backup-1.4.0-20261203T030000Z.dhowbak --key-file /etc/dhow/credentials/dhow-backup-key --in-place --force --confirm replace-dhow
systemctl start dhow
```

At start Dhow applies the database updates that the version still needs. What the command does, in order:

1. It unpacks the whole backup into a temporary directory and checks every part. Any failure here stops the command before it touches the database.
2. It compares the keyring in the backup with the check values, and stops with code `79` when they differ.
3. It prints what it will do: where the files go, and what it will replace.
4. It clears every schema in the database, then restores in one transaction.
5. It moves the fencing counter above every token issued before the restore, so runners accept new runs after you restore an older backup. It prints the line `Fencing counter moved to`.
6. It checks the keyring a second time against the restored database, then writes the config files.

| Option | Effect |
|---|---|
| `--key-file FILE` | The backup key file |
| `--in-place` | Writes the config files to the paths they were taken from. Allowed inside `/etc/dhow` only, or inside a directory you name with `--in-place-root`. Any other path stops the command with code `92` |
| `--in-place-root DIR` | An extra allowed directory, with `--in-place`, and it can repeat. For example the directory of a Compose project |
| `--config-target DIR` | Writes the config under `DIR/c0` and `DIR/c1`, instead of the original paths. Useful to unpack the files so you can read them |
| `--force --confirm replace-DATABASE` | Both are needed together when the database has tables, or when a file would be replaced. `DATABASE` is the database name that the command prints. Without them the command stops with code `92` and nothing changes |
| `--work-dir DIR` | The temporary directory for unpacking. The default is `/var/lib/dhow-update/backups`. It needs about the size of the backup in free space, and must be `0700` and owned by the current user |
| `--pg-restore CMD` | The `pg_restore` command to run. The default is `pg_restore` |

With `--in-place` or `--config-target` you tell the command where the files go, so it never writes a file silently to a path that came from the backup. When the restore fails after it cleared the database, the database is empty and the command exits with code `93`. The backup and the key are intact, so fix the cause and run the same command again.

Restore with this command only. If you run `pg_restore` by hand, the fencing counter does not move, and the runners refuse every new run after you restore a backup older than the last activity. If the command exits with code `101`, do not start Dhow until you run it again and it succeeds.

## How long a restore takes

The restore drill, `deploy/m9-drill/run.sh`, runs every night in the `demo` workflow. It seeds a stack with secrets, an environment, a deploy target, notification channels and audit events, takes a backup, then destroys the database and the config directory. It brings up a new empty database, runs `dhow-server backup restore`, and starts the server on a binary that is already built, as a real install does. The clock starts when the database is gone and stops when `/api/v1/health/ready` answers. After that the drill checks that sign-in works, that every sealed secret opens, that the audit chain verifies, that a new runner registers, and that a deploy passes.

| Step | Time |
|---|---|
| A new empty PostgreSQL starts and is healthy, then `backup restore` opens the backup, checks the keyring, restores the database and writes the config directory | 7.9 seconds |
| The server starts on the restored data and answers ready | 3.5 seconds |
| The whole time from the lost database to a ready server (RTO of the drill) | 11.4 seconds |

Measured on a virtual machine with 4 CPUs and 16 GiB of memory, kernel 6.18 and Docker 29.9, that other jobs were using at the same time (a load average of 15 to 20). A second run gave 11.0 seconds, with a backup file of 392,094 bytes (the database part is 388 KB). This is the small database that the drill makes, so treat the number as the least time, not as a promise for your data: `pg_restore` takes longer as the database grows. To measure it on your own data without touching the live database, run `dhow-server migrate dry-run --against-backup`, which restores the same file into a temporary database.

The number does not include what happens before the restore starts: noticing the loss, finding the backup file and the backup key, and installing Dhow on a new machine when the whole machine is lost.

## Try an upgrade on a backup

```sh
dhow-server migrate dry-run --against-backup /var/lib/dhow-update/backups/dhow-backup-1.4.0-20261203T030000Z.dhowbak --key-file /etc/dhow/credentials/dhow-backup-key
```

The command tries the database updates that this version is waiting to apply on a copy of your data, without touching the live database:

1. It opens the backup and verifies it. A damaged file stops it with one of the codes `80` to `89`, and a wrong key with code `82`, before anything is created.
2. It creates a temporary database named `dhow_dryrun_` followed by 16 random characters, which can never be the live database. The Dhow database user owns it, and no other user may connect to it.
3. It restores the database part into it, applies the pending updates, and prints what was applied. The restore and the updates connect with the Dhow database address, so as the Dhow database user, never as the user that creates the database.
4. It drops the temporary database when it ends, when it fails, and when you stop it with `Ctrl+C` or with the signals `SIGTERM` and `SIGHUP`.

The user that the installer made has no right to create databases. If the server refuses, pass `--admin-url-file FILE`: a file with mode `0600` that holds the `postgres://` address of a user with `CREATEDB` that is a member of the Dhow database user. The `postgres` superuser works but is not needed. The command uses this connection only to create the temporary database and to drop it, and the restore and the updates never run as that user. So a changed backup runs nothing with more rights than a plain `restore` gives it. With Compose the Dhow database user is already a superuser inside the database container, so this limit changes nothing there.

The query of both addresses must not set `dbname`, `service` or `servicefile`, because they turn the connection to another database. `host`, `port`, `hostaddr`, `user` and `passfile` are allowed, including the address shape that the installer writes with systemd. Before it restores or applies anything, the command checks that the connection reached the temporary database. The apply step times out after 10 minutes, and you change that with `--timeout`.

When something kills the command hard (`SIGKILL`, out of memory or a power cut) a temporary database can stay. The command writes the creation time in the comment of the database, and at the start of every run it drops the temporary databases that are more than 24 hours old, and prints one line for each one it drops. A temporary database with no date, because the command stopped between creating it and writing the date, is never dropped: the command prints one line with its name that says it is a leftover without a date and how to drop it. To remove one by hand, list what stayed with `SELECT datname FROM pg_database WHERE datname LIKE 'dhow\_dryrun\_%'`, then drop each one with `DROP DATABASE "dhow_dryrun_..." WITH (FORCE)`. It holds only a copy of your data.

A failed update with code `100` means you should not upgrade until it is fixed. If the backup is newer than this version, the command exits with code `78`, as in [Upgrades and rolling back](upgrades.md).

## With Compose

With the Compose bundle the `backup` commands run on the host, and the `--pg-dump` and `--pg-restore` options run `pg_dump` and `pg_restore` inside the PostgreSQL container. The `-e PGPASSWORD` option passes the database password from the environment of the command to the container, so it never shows in the command line.

Before the first backup, make the database address file from `.env` without typing the password yourself. The file keeps mode `0600` and belongs to root, and it is not part of the backup because it is outside `secrets/`. Replace `POSTGRES_ADDRESS` with the address of the PostgreSQL container that the host can reach:

```sh
sudo install -m 0600 /dev/null /etc/dhow/compose/backup-database-url
sudo sed -n 's|^POSTGRES_PASSWORD=\(.*\)$|postgres://dhow:\1@POSTGRES_ADDRESS:5432/dhow?sslmode=require|p' /etc/dhow/compose/.env | sudo tee /etc/dhow/compose/backup-database-url > /dev/null
```

Then run the command. The variable `DHOW_DATABASE_URL_FILE` reads the address from that file:

```sh
export DHOW_DATABASE_URL_FILE=/etc/dhow/compose/backup-database-url
export DHOW_KEYRING_FILE=/etc/dhow/compose/secrets/dhow-keyring
sudo -E dhow-server backup create --config /etc/dhow/compose/.env --config /etc/dhow/compose/secrets --key-file /etc/dhow/compose/secrets/dhow-backup-key --pg-dump "docker compose --project-directory /etc/dhow/compose exec -T -e PGPASSWORD postgres pg_dump"
```

A restore uses the same commands, with the restore option:

```sh
docker compose --project-directory /etc/dhow/compose stop dhow
sudo -E dhow-server backup restore FILE --key-file /etc/dhow/compose/secrets/dhow-backup-key --pg-restore "docker compose --project-directory /etc/dhow/compose exec -T -e PGPASSWORD postgres pg_restore" --in-place --in-place-root /etc/dhow/compose --force --confirm replace-dhow
docker compose --project-directory /etc/dhow/compose start dhow
```

The restored files belong to the user who ran the command, which is root. In Compose the keyring must belong to user `65532`, so `dhow-server doctor` prints the `chown` command to run. For a schedule, put the `backup create` command in a script of your own that sets `DHOW_DATABASE_URL_FILE` and `DHOW_BACKUP_KEEP`, and run it from cron or from a systemd timer. The installer sets up no schedule with Compose.

## Exit codes

On an error the command prints two lines after the message: "What to do" in one short sentence, and "More" with a link to this page. The language comes from the `LANG` variable.

| Code | Name | Meaning |
|---|---|---|
| `78` | `SCHEMA_TOO_NEW` | The database is newer than this version, as in [Upgrades](upgrades.md) |
| `79` | `KEYRING_MISMATCH` or `KEYRING_MISSING_VERSION` | The keyring does not match the database in the backup |
| `80` | `BACKUP_NOT_A_BACKUP` | The file is not a backup |
| `81` | `BACKUP_FORMAT_UNSUPPORTED` | The format of the file is newer than this version knows |
| `82` | `BACKUP_WRONG_KEY` | The key does not match the file, or the header of the file is damaged |
| `83` | `BACKUP_CORRUPT` | A part of the file changed |
| `84` | `BACKUP_TRUNCATED` | The file is cut short |
| `85` | `BACKUP_CHUNK_MISSING` | A part of the file is missing |
| `86` | `BACKUP_CHUNK_ORDER` | The parts of the file were moved |
| `87` | `BACKUP_TRAILING_DATA` | Bytes after the last part |
| `88` | `BACKUP_MANIFEST_INVALID` | `manifest.json` is not valid |
| `89` | `BACKUP_PART_MISMATCH` | A part does not match its sha256 sum |
| `90` | `BACKUP_KEY_FILE_INVALID` | The key file is not accepted: not a regular file, open to other users, or the wrong length |
| `91` | `BACKUP_NO_SPACE` | Not enough space, and nothing was written |
| `92` | `BACKUP_RESTORE_REFUSED` | A refused restore: a database with data, a config destination that is not allowed, or files replaced without a confirmation. Nothing changed |
| `93` | `BACKUP_RESTORE_FAILED_AFTER_WIPE` | The restore failed after the database was cleared, so it is empty now |
| `94` | `BACKUP_NO_KEYRING` | The backup has no keyring file, so it cannot be restored |
| `95` | `BACKUP_CONFIG_WRITE_FAILED` | The database was restored and some config files were not written |
| `96` | `BACKUP_TOO_LARGE` | The backup would be over `DHOW_BACKUP_MAX_BYTES`, and nothing was written |
| `97` | `BACKUP_PRUNE_FAILED` | The new backup is good, and an old one could not be deleted |
| `98` | `MIGRATE_DRYRUN_NO_DATABASE` | The temporary database could not be created, or the `--admin-url-file` address is not valid |
| `99` | `MIGRATE_DRYRUN_RESTORE_FAILED` | The restore into the temporary database failed |
| `100` | `MIGRATE_DRYRUN_MIGRATION_FAILED` | An update failed on the copy of your data |
| `101` | `BACKUP_FENCING_ADVANCE_FAILED` | The database was restored and the fencing counter did not move. Do not start Dhow: run the same restore command again with `--force` and the confirmation |

## Lost something? What to do

| You lost | What to do |
|---|---|
| The database, and you have a backup and its key | Stop Dhow, restore as in [Restore](#restore), then start Dhow |
| The whole machine | Install Dhow on a new machine, put the backup key file in place, then restore with `--in-place`. The keyring and `DHOW_SECRET_KEY` come back from the backup |
| The backup key, and all the backups are there | They cannot be opened, and there is no way around that. If the live database is fine no data was lost: run `dhow-server doctor --fix` to generate a new key, take a new backup at once, and copy the key away |
| The keyring or `DHOW_SECRET_KEY`, and the live database is fine | A restore writes the database too, so do not restore over the live database. Create an empty temporary database, point `DHOW_DATABASE_URL` at it, run `dhow-server backup restore FILE --config-target /root/restore`, copy the file you need from `/root/restore/c0`, then drop the temporary database. With no backup and no exported file the secrets are lost, as in [Keyring](keys.md#the-keyring-is-lost) |
| A damaged backup file | Use an older backup from the directory. That is why you should set `DHOW_BACKUP_KEEP` to 3 or more, and copy the files to another place |
| The directory of built files `DHOW_BLOB_DIR` | It is not in the backup. The files are made again when the runs are started again, except what you saved yourself |
| The key and the keyring together, with no copy of either | The database stays, but the secrets saved in it cannot be opened. Follow [The keyring is lost](keys.md#the-keyring-is-lost) and enter the values again |
