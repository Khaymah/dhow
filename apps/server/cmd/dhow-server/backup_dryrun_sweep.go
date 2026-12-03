package main

import (
	"context"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	tempDatabaseStamp    = "dhow-dryrun-created "
	staleTempDatabaseAge = 24 * time.Hour
	tempDatabaseListSQL  = "SELECT datname, COALESCE(shobj_description(oid, 'pg_database'), '') FROM pg_database WHERE datname LIKE $1"
)

func stopSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

func tempDatabaseAge(comment string, now time.Time) (time.Duration, bool) {
	stamp, found := strings.CutPrefix(comment, tempDatabaseStamp)
	if !found {
		return 0, false
	}
	created, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return 0, false
	}
	return now.Sub(created), true
}

func sweepTempDatabases(ctx context.Context, conn *pgx.Conn, l *lines, now time.Time) error {
	rows, err := conn.Query(ctx, tempDatabaseListSQL, tempDatabasePrefix+"%")
	if err != nil {
		l.printf("Warning: could not look for old temporary databases: %v", err)
		return l.err
	}
	type candidate struct{ name, comment string }
	var found []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.name, &c.comment); err != nil {
			rows.Close()
			l.printf("Warning: could not read the list of temporary databases: %v", err)
			return l.err
		}
		found = append(found, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		l.printf("Warning: could not read the list of temporary databases: %v", err)
		return l.err
	}
	for _, c := range found {
		if !reTempDatabase.MatchString(c.name) {
			continue
		}
		age, ok := tempDatabaseAge(c.comment, now)
		if !ok {
			l.printf("Left alone: %s is a leftover temporary database without a creation date, so its age is unknown. If no dry run is running, drop it with: DROP DATABASE %q WITH (FORCE)", c.name, c.name)
			continue
		}
		if age < staleTempDatabaseAge {
			continue
		}
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{c.name}.Sanitize()+" WITH (FORCE)"); err != nil {
			l.printf("Warning: could not drop the old temporary database %s: %v", c.name, err)
			continue
		}
		l.printf("Dropped an old temporary database: %s (created %s ago)", c.name, age.Round(time.Hour))
	}
	return l.err
}
