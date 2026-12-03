package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	migrations "github.com/Khaymah/dhow/apps/server/internal/Database/Migrations"
	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
	"github.com/Khaymah/dhow/internal/backup"
	"github.com/Khaymah/dhow/internal/buildinfo"
)

const (
	databaseSizeSQL = "SELECT pg_database_size(current_database())"
	databaseNameSQL = "SELECT current_database()"
	userSchemasSQL  = "SELECT nspname FROM pg_catalog.pg_namespace WHERE nspname NOT IN ('pg_catalog', 'information_schema') AND nspname NOT LIKE 'pg\\_%'"
	userTablesSQL   = "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace " +
		"WHERE n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg_toast%' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')"
)

type databaseInfo struct {
	schemaVersion int64
	floor         string
	sizeBytes     int64
	keks          []backup.KekCheck
}

func readDatabaseInfo(ctx context.Context, pool *pgxpool.Pool, dev bool) (databaseInfo, error) {
	m, err := migrations.NewMigrator(pool, migrations.Binary{Version: buildinfo.Get().Version, Dev: dev})
	if err != nil {
		return databaseInfo{}, err
	}
	status, statusErr := m.Status(ctx)
	if err := m.Close(); err != nil && statusErr == nil {
		return databaseInfo{}, fmt.Errorf("close the migrator: %w", err)
	}
	if statusErr != nil {
		return databaseInfo{}, statusErr
	}
	info := databaseInfo{schemaVersion: status.DBVersion, floor: status.Floor}
	if err := pool.QueryRow(ctx, databaseSizeSQL).Scan(&info.sizeBytes); err != nil {
		return databaseInfo{}, fmt.Errorf("read the size of the database: %w", err)
	}
	rows, err := sqlc.New(pool).ListKeyEncryptionKeys(ctx)
	if err != nil {
		return databaseInfo{}, fmt.Errorf("read the KEK versions: %w", err)
	}
	for _, r := range rows {
		info.keks = append(info.keks, backup.KekCheck{Version: r.Version, State: r.State, CheckValue: hex.EncodeToString(r.CheckValue)})
	}
	return info, nil
}

func verifyKeyring(ctx context.Context, pool *pgxpool.Pool, ring *keys.Keyring) error {
	provider, err := keys.NewFileProvider(ring)
	if err != nil {
		return err
	}
	return keys.NewManager(pool, provider, slog.New(slog.DiscardHandler)).Verify(ctx)
}

func advanceFencingTokens(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int64, error) {
	floor, err := sqlc.New(pool).AdvanceFencingTokens(ctx, now.UnixMicro())
	if err != nil {
		return 0, fmt.Errorf("%w: the database WAS restored, but the fencing counter could not be moved above every token issued before the restore: %w. "+
			"Do not start dhow-server. Fix the cause and run the same restore command again with --force and the confirmation", errFencingAdvance, err)
	}
	return floor, nil
}

func countUserTables(ctx context.Context, pool *pgxpool.Pool) (int64, string, error) {
	var tables int64
	if err := pool.QueryRow(ctx, userTablesSQL).Scan(&tables); err != nil {
		return 0, "", fmt.Errorf("count the tables of the database: %w", err)
	}
	var name string
	if err := pool.QueryRow(ctx, databaseNameSQL).Scan(&name); err != nil {
		return 0, "", fmt.Errorf("read the name of the database: %w", err)
	}
	return tables, name, nil
}

func checkKeyringAgainstManifest(ctx context.Context, ring *keys.Keyring, checks []backup.KekCheck) error {
	provider, err := keys.NewFileProvider(ring)
	if err != nil {
		return err
	}
	for _, c := range checks {
		if !ring.Has(c.Version) {
			if c.State == keys.KekActive || c.State == keys.KekRetiring {
				return &keys.Error{
					Code: keys.CodeKeyringMissingVersion, Version: c.Version,
					Detail: "the backup needs this " + c.State + " version and the keyring in the backup does not have it",
				}
			}
			continue
		}
		have, err := provider.CheckValue(ctx, c.Version)
		if err != nil {
			return err
		}
		if hex.EncodeToString(have) != c.CheckValue {
			return &keys.Error{
				Code: keys.CodeKeyringMismatch, Version: c.Version,
				Detail: "the keyring in the backup does not match the check value of the database in the backup",
			}
		}
	}
	return nil
}

func wipeDatabase(ctx context.Context, pool *pgxpool.Pool) (retErr error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("start clearing the database: %w", err)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, tx.Rollback(ctx))
		}
	}()
	rows, err := tx.Query(ctx, userSchemasSQL)
	if err != nil {
		return fmt.Errorf("list the schemas: %w", err)
	}
	schemas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list the schemas: %w", err)
	}
	for _, s := range schemas {
		if _, err := tx.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{s}.Sanitize()+" CASCADE"); err != nil {
			return fmt.Errorf("clear the schema %s: %w", s, err)
		}
	}
	if _, err := tx.Exec(ctx, "CREATE SCHEMA public"); err != nil {
		return fmt.Errorf("create the public schema: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("clear the database: %w", err)
	}
	return nil
}
