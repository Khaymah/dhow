package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	outboxChannelConcurrency = 2
	outboxBreakerFailures    = 10
	outboxDrainFactor        = 4
	outboxSampleEvery        = time.Second
	outboxInsert             = `INSERT INTO "NotificationOutbox" ("OrganizationId", "ChannelId", "Kind", "EventId", "EventName", "Payload", "NextAttemptAt")
SELECT $1::uuid, $2::uuid, 'webhook', e.id, 'run.finished',
       jsonb_build_object('Event', 'run.finished', 'EventId', e.id::text, 'Time', to_char(now() AT TIME ZONE 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
                          'Status', 'failed', 'Project', 'load', 'Ref', 'refs/heads/main', 'Run', e.n),
       now()
FROM (SELECT uuidv7() AS id, g AS n FROM generate_series(1, $3::int) g) e`
	outboxCount = `SELECT count(*) FILTER (WHERE "State" = 'pending'), count(*) FILTER (WHERE "State" = 'sending'),
       count(*) FILTER (WHERE "State" = 'sent'), count(*) FILTER (WHERE "State" = 'dead'),
       coalesce(sum("Attempts"), 0)::bigint, pg_total_relation_size('"NotificationOutbox"')::bigint
FROM "NotificationOutbox" WHERE "ChannelId" = $1::uuid`
	outboxRows   = `SELECT count(*) FROM "NotificationOutbox"`
	outboxRetire = `UPDATE "NotificationOutbox" SET "IsDeleted" = true, "UpdatedAt" = now() WHERE "ChannelId" = $1::uuid AND NOT "IsDeleted"`
)

type outboxSnap struct {
	Pending, Sending, Sent, Dead int
	Attempts, TableBytes         int64
}

func (s outboxSnap) Total() int { return s.Pending + s.Sending + s.Sent + s.Dead }

type outboxMode struct {
	Name string
	Path string
}

func outboxModes() []outboxMode {
	return []outboxMode{{"receiver answers 500", "/fail"}, {"receiver answers slowly", "/slow"}, {"receiver answers 200 at once", "/ok"}}
}

func snapshot(ctx context.Context, conn *pgx.Conn, channel string) (outboxSnap, error) {
	var s outboxSnap
	err := conn.QueryRow(ctx, outboxCount, channel).Scan(&s.Pending, &s.Sending, &s.Sent, &s.Dead, &s.Attempts, &s.TableBytes)
	return s, err
}

func (w *loadWorld) createChannel(ctx context.Context, name, address string) (string, error) {
	r := w.send(ctx, request{
		Method: http.MethodPost, Path: w.orgPath("/notification-channels"), Session: &w.Owner,
		Body: map[string]any{
			"Kind": "webhook", "Name": name, "Url": address,
			"CurrentFactor": map[string]string{"Method": "password", "Password": w.Password},
		},
	})
	if err := r.Failure(); err != nil {
		return "", fmt.Errorf("create the channel %q: %w", name, err)
	}
	var created struct{ Channel struct{ ID string } }
	if err := r.Decode(&created); err != nil {
		return "", fmt.Errorf("read the channel %q: %w", name, err)
	}
	if created.Channel.ID == "" {
		return "", fmt.Errorf("create the channel %q: no id in the answer", name)
	}
	return created.Channel.ID, nil
}

func runOutbox(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	if !w.Authority.IP.IsValid() {
		res.Skipped = true
		res.Note("skipped: this machine has no IPv4 address outside loopback, and the server refuses a receiver on loopback")
		return
	}
	slow := w.Scale.OutboxSlow
	rcv, err := startReceiver(ctx, w.Authority, slow, "/fail", "/slow", "/ok")
	if err != nil {
		res.Problem = err.Error()
		return
	}
	defer rcv.Close(ctx)
	conn, err := pgx.Connect(ctx, w.Opts.DatabaseURL)
	if err != nil {
		res.Problem = "connect to the database: " + err.Error()
		return
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	inserted := 0
	for i, mode := range outboxModes() {
		channel, err := w.createChannel(ctx, fmt.Sprintf("load %d", i), rcv.URL(mode.Path))
		if err != nil {
			res.Problem = err.Error()
			return
		}
		if _, err := conn.Exec(ctx, outboxInsert, w.Org, channel, w.Scale.OutboxItems); err != nil {
			res.Problem = "insert the notifications: " + err.Error()
			return
		}
		inserted += w.Scale.OutboxItems
		window := w.Scale.OutboxWindow
		if mode.Path == "/ok" {
			window *= outboxDrainFactor
		}
		obs, err := observeOutbox(ctx, conn, channel, window)
		if err != nil {
			res.Problem = err.Error()
			return
		}
		var rows int
		if err := conn.QueryRow(ctx, outboxRows).Scan(&rows); err != nil {
			res.Problem = err.Error()
			return
		}
		stats := rcv.Stats(mode.Path)
		judgeOutbox(res, mode, w.Scale.OutboxItems, obs, receiverView{Hits: stats.Hits.Load(), OK: stats.OK.Load(), Peak: stats.Peak.Load()}, rows, inserted)
		if _, err := conn.Exec(ctx, outboxRetire, channel); err != nil {
			res.Problem = "retire the notifications: " + err.Error()
			return
		}
	}
}

type outboxObservation struct {
	Samples []outboxSnap
	Window  time.Duration
	Drained time.Duration
}

func (o outboxObservation) Last() outboxSnap { return o.Samples[len(o.Samples)-1] }

func observeOutbox(ctx context.Context, conn *pgx.Conn, channel string, window time.Duration) (outboxObservation, error) {
	obs := outboxObservation{Window: window}
	start := time.Now()
	for time.Since(start) < window {
		s, err := snapshot(ctx, conn, channel)
		if err != nil {
			return obs, fmt.Errorf("count the notifications: %w", err)
		}
		obs.Samples = append(obs.Samples, s)
		if s.Pending == 0 && s.Sending == 0 && obs.Drained == 0 {
			obs.Drained = time.Since(start)
			break
		}
		if err := sleep(ctx, outboxSampleEvery); err != nil {
			return obs, err
		}
	}
	if len(obs.Samples) == 0 {
		return obs, fmt.Errorf("no samples in a window of %s", window)
	}
	return obs, nil
}

type receiverView struct {
	Hits, OK, Peak int64
}

func judgeOutbox(res *ScenarioResult, mode outboxMode, items int, obs outboxObservation, rcv receiverView, tableRows, inserted int) {
	first, last := obs.Samples[0], obs.Last()
	every := true
	for _, s := range obs.Samples {
		every = every && s.Total() == items
	}
	name := mode.Name + ": "
	res.Check(name+"no notification is lost or added", every && tableRows == inserted, "every sample counted %d, the table holds %d rows of the %d inserted", items, tableRows, inserted)
	res.Check(name+"the worker keeps to the channel concurrency limit", rcv.Peak <= outboxChannelConcurrency, "the receiver saw %d at once, the limit is %d", rcv.Peak, outboxChannelConcurrency)
	res.Check(name+"the worker tried the receiver", rcv.Hits > 0, "%d requests reached the receiver", rcv.Hits)
	switch mode.Path {
	case "/fail":
		res.Check(name+"nothing is marked sent while the receiver fails", last.Sent == 0, "%d marked sent", last.Sent)
		res.Check(name+"the circuit breaker stops the requests", rcv.Hits <= outboxBreakerFailures+outboxChannelConcurrency, "%d requests reached the receiver, the breaker opens after %d failures", rcv.Hits, outboxBreakerFailures)
	default:
		res.Check(name+"nothing is marked sent that the receiver did not accept", int64(last.Sent) <= rcv.OK, "%d marked sent, the receiver accepted %d", last.Sent, rcv.OK)
	}
	if mode.Path == "/ok" {
		res.Check(name+"a healthy receiver drains the queue", obs.Drained > 0 && last.Sent == items, "%d of %d sent", last.Sent, items)
	}
	seconds := obs.Window.Seconds()
	if obs.Drained > 0 {
		seconds = obs.Drained.Seconds()
	}
	res.Metric(name+"attempts per second", "per second", Ratio(float64(last.Attempts-first.Attempts), seconds))
	res.Metric(name+"requests that reached the receiver", "requests", float64(rcv.Hits))
	res.Metric(name+"sent", "items", float64(last.Sent))
	res.Metric(name+"pending", "items", float64(last.Pending+last.Sending))
	res.Metric(name+"dead", "items", float64(last.Dead))
	res.Metric(name+"table size after", "MiB", float64(last.TableBytes)/(1<<20))
	if obs.Drained > 0 {
		res.Metric(name+"time to drain", "s", obs.Drained.Seconds())
	}
}
