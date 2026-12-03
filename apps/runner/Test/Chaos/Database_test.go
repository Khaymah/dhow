//go:build chaos

package chaos_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	chaosDatabase   = "dhow"
	adminDatabase   = "postgres"
	sqlTimeout      = 30 * time.Second
	dropDatabaseSQL = "DROP DATABASE IF EXISTS %s WITH (FORCE)"
	makeDatabaseSQL = "CREATE DATABASE %s"
)

func stopPostgres() error {
	_, err := podman("stop", "--time", "1", pgContainer)
	return err
}

func startStoppedPostgres(dbURL string) error {
	if _, err := podman("start", pgContainer); err != nil {
		return err
	}
	return waitPostgres(dbURL)
}

func urlForDatabase(dbURL, name string) (string, error) {
	u, err := url.Parse(dbURL)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

func withConn(dbURL string, fn func(ctx context.Context, conn *pgx.Conn) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), sqlTimeout)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.Background()) }()
	return fn(ctx, conn)
}

func execSQL(dbURL, statement string, args ...any) error {
	return withConn(dbURL, func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, statement, args...)
		return err
	})
}

func scanRow(dbURL, statement string, dest ...any) error {
	return withConn(dbURL, func(ctx context.Context, conn *pgx.Conn) error {
		return conn.QueryRow(ctx, statement).Scan(dest...)
	})
}

func recreateDatabase(dbURL, name string) error {
	admin, err := urlForDatabase(dbURL, adminDatabase)
	if err != nil {
		return err
	}
	ident := pgx.Identifier{name}.Sanitize()
	if err := execSQL(admin, fmt.Sprintf(dropDatabaseSQL, ident)); err != nil {
		return fmt.Errorf("drop the database %s: %w", name, err)
	}
	if err := execSQL(admin, fmt.Sprintf(makeDatabaseSQL, ident)); err != nil {
		return fmt.Errorf("create the database %s: %w", name, err)
	}
	return nil
}

func dropDatabase(dbURL, name string) error {
	admin, err := urlForDatabase(dbURL, adminDatabase)
	if err != nil {
		return err
	}
	return execSQL(admin, fmt.Sprintf(dropDatabaseSQL, pgx.Identifier{name}.Sanitize()))
}

func statusOf(rawURL string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}
