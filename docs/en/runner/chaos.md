[العربية](../../runner/chaos.md)

# Chaos scenarios

The chaos suite (`apps/runner/Test/Chaos`) runs the real `dhow-server` and `dhow-runner` as processes, with the Podman driver, against PostgreSQL 18. It then breaks things on purpose and checks that a job never runs twice at once and that nothing is left behind. The design is in [ADR-0058](../../../Plan/ADR/0058-graded-kill-and-chaos-suite.md).

## What it checks

| Scenario | Expected outcome |
|---|---|
| A step ignores `SIGTERM` | It dies by `SIGKILL` after `DHOW_RUNNER_CANCEL_GRACE`, and the job ends `canceled`. |
| A step forks a process out of its process group | The process dies with the sandbox, and no process of a job user namespace is left on the host. |
| `kill -9` of the runner during a step that is not mutating | The sandbox is gone within 3 seconds. The restarted runner reports the attempt, the job runs once more and succeeds, and the two attempts never overlap. |
| `kill -9` of the runner after a mutating step began | The job ends `lost` with `LOST_AFTER_MUTATION` and is never run again. |
| `kill -9` of the runner right after a deploy step switched and before it reported | The job ends `lost` with `LOST_AFTER_MUTATION`, the switch happened once, nothing reported the end, and the next deploy runs alone on the same runner. A job that deploys to a target ends `lost` with `DEPLOY_INTERRUPTED` instead (`Releases_test.go`), the server marks the release `unknown`, and the next deploy goes back to the last verified release (`internal/deployrelease/crash_test.go`). |
| The server is down for 20 seconds | The job carries on without a retry. |
| The server is down for 90 seconds | The runner fences itself and kills the sandbox within 35 seconds. When the server comes back, it retries the job once, with no overlap. |
| The network between the runner and the server is a blackhole for 60 seconds | Same as the 90-second outage. |
| PostgreSQL restarts during a job | The job succeeds without a retry. |
| PostgreSQL is stopped for 120 seconds while the server keeps running | `/health/live` stays `200`, and `/health/ready` answers `503` and never `200`. When the database is back, `/health/ready` is `200` again and the server process is the same one, not restarted. The job that did no mutating step runs again once, with no overlap, and the job that began a mutating step ends `lost` with `LOST_AFTER_MUTATION` and never runs again. |
| The database is lost and restored from a backup while a runner is connected | The server is killed and the database is dropped. The run that began a mutating step ends `lost` with `LOST_AFTER_MUTATION`, its old attempt never reports again, and it is not run again. The run that did no mutating step runs again once with a fencing token above every token the runner saw before the restore, and succeeds. The runner accepts that token because `dhow-server backup restore` moved the fencing counter forward ([ADR-0133](../../../Plan/ADR/0133-fencing-after-restore.md)). |
| `kill -9` of the server in the middle of the migrations | On a new database where every DDL command is slowed on purpose, the server is not ready while it migrates, and it is killed after 20 migrations. The next start waits until the database session the killed server left behind is gone, then finishes the migrations: the last version, and the number of columns, indexes and constraints, are the same as on the main database, and no invalid index is left. |
| The job is canceled while its image is still being pulled | The job ends `canceled`, and no sandbox starts. |
| `kill -9` of the server after a notification was queued and before the receiver answered | The server comes back, the lease of the row ends and the notification is sent again with the same `Dhow-Delivery` and a valid signature, then becomes `sent`. No notification is lost. The scenario needs a private IPv4 address on the machine, otherwise it is skipped. |

To detect two attempts running at the same time, each job calls a small HTTP sink on the host once a second through its egress proxy. Every call carries `DHOW_ATTEMPT_ID` and `DHOW_FENCING_TOKEN`. If an older attempt makes a call after a newer one has started, that is an overlap, and the test fails.

## Running it

It needs a Linux host like the [isolation suite](README.md#the-sandbox) does: Podman 5.4 or newer, `crun`, `passt`, `uidmap`, cgroup v2 delegation and sub-ids. It also needs Internet access to pull `postgres:18` and `registry:2`, and an `/etc/hosts` entry for the sink:

```bash
echo "127.0.0.1 sink.dhow.test" | sudo tee -a /etc/hosts
```

```bash
make runner-chaos CHAOS_RUN="systemd-run --user --pipe --wait --collect -p Delegate=yes --"
```

The suite takes about 15 minutes on a CI machine. It sets up everything it needs in a fresh directory under `/tmp`:

- a throwaway CA;
- a TLS registry on `localhost:5000`, with a slow path on `localhost:5001`;
- the server, and a runner registered through the real API.

The backup scenario runs `pg_dump` and `pg_restore` from the same `postgres:18` image, with `podman run --network host`.

It removes all of this when it ends. If a scenario fails, the server and runner logs are in that directory.

In CI the suite runs nightly and on demand from the Actions tab.
