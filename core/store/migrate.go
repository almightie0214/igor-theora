package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const minVersion = 4

type migration struct {
	from, to int
	name     string
	apply    func(context.Context, *sql.Tx) error
}

var migrations = []migration{{4, 5, "remove retired features", migrateV5}}

// MigrateReport describes the committed upgrade and its pre-migration snapshot.
type MigrateReport struct {
	FromVersion, ToVersion int
	Steps                  []string
	BackupPath             string
	Migrated               bool
}

// Migrate opens the database through the same upgrade path as Open.
func Migrate(dbPath string) (MigrateReport, error) {
	s, report, err := openStore(dbPath)
	if err != nil {
		return report, err
	}
	return report, s.Close()
}

func planMigrations(from, target int, steps []migration) ([]migration, error) {
	if from > target {
		return nil, versionMismatch(from, target, "downgrade refused; a newer Theora binary is required")
	}
	if from < minVersion {
		return nil, versionMismatch(from, target, "unsupported legacy version; back up and use an external upgrade procedure")
	}
	byVersion := make(map[int]migration, len(steps))
	previous := -1
	for _, step := range steps {
		if step.from < minVersion || step.to != step.from+1 || step.apply == nil || step.name == "" {
			return nil, fmt.Errorf("invalid migration %d -> %d (%s)", step.from, step.to, step.name)
		}
		if _, exists := byVersion[step.from]; exists || step.from <= previous {
			return nil, fmt.Errorf("duplicate or unordered migration from v%d", step.from)
		}
		if previous >= 0 && step.from != previous+1 {
			return nil, fmt.Errorf("migration registry gap before v%d", step.from)
		}
		byVersion[step.from], previous = step, step.from
	}
	var plan []migration
	for version := from; version < target; version++ {
		step, ok := byVersion[version]
		if !ok {
			return nil, fmt.Errorf("no migration from v%d to v%d", version, target)
		}
		plan = append(plan, step)
	}
	return plan, nil
}

func versionMismatch(from, target int, advice string) error {
	return fmt.Errorf("DB schema version mismatch: user_version=%d (expected %d): %s; 백업·업그레이드 안내", from, target, advice)
}

func migrateDatabase(ctx context.Context, db *sql.DB, path string, from, target int, steps []migration, latestSchema string) (report MigrateReport, err error) {
	report = MigrateReport{FromVersion: from, ToVersion: from}
	plan, err := planMigrations(from, target, steps)
	if err != nil || len(plan) == 0 {
		return report, err
	}
	report.BackupPath = defaultBackupPath(path, from)
	if err = backupDB(ctx, db, report.BackupPath); err != nil {
		return report, fmt.Errorf("pre-migration backup %s: %w", report.BackupPath, err)
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("migration failed (backup: %s): %w", report.BackupPath, err)
		}
	}()
	if err = applyMigrations(ctx, db, from, plan, latestSchema); err != nil {
		return report, err
	}
	for _, step := range plan {
		report.Steps = append(report.Steps, step.name)
	}
	report.ToVersion, report.Migrated = target, true
	return report, nil
}

func applyMigrations(ctx context.Context, db *sql.DB, from int, plan []migration, latestSchema string) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	// SQLite ignores foreign_keys changes inside a transaction. Pin this connection.
	defer func() {
		_, restoreErr := conn.ExecContext(context.Background(), "PRAGMA foreign_keys=ON")
		err = errors.Join(err, restoreErr)
	}()
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != from {
		return fmt.Errorf("database version changed during backup: v%d -> v%d; retry migration", from, version)
	}
	for _, step := range plan {
		if err = step.apply(ctx, tx); err != nil {
			return fmt.Errorf("v%d -> v%d (%s): %w", step.from, step.to, step.name, err)
		}
		if _, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", step.to)); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, latestSchema); err != nil {
		return fmt.Errorf("apply latest schema: %w", err)
	}
	if err = verifyDatabase(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// createSQL declares __migrate_<table>. Indexes and triggers are reapplied by the runner.
func rebuildTable(ctx context.Context, tx *sql.Tx, table, createSQL string, copyColumns []string) error {
	temporary := "__migrate_" + table
	if _, err := tx.ExecContext(ctx, createSQL); err != nil {
		return err
	}
	columns := make([]string, len(copyColumns))
	for i, column := range copyColumns {
		columns[i] = quoteIdentifier(column)
	}
	list := strings.Join(columns, ",")
	copySQL := "INSERT INTO " + quoteIdentifier(temporary) + " (" + list + ") SELECT " + list + " FROM " + quoteIdentifier(table)
	if _, err := tx.ExecContext(ctx, copySQL); err != nil {
		return err
	}
	if strings.Contains(strings.ToUpper(createSQL), "AUTOINCREMENT") {
		// Deleted identities can still be referenced by durable history outside this table.
		_, err := tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq=max(seq,COALESCE((SELECT seq FROM sqlite_sequence WHERE name=?),0)) WHERE name=?`, table, temporary)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DROP TABLE "+quoteIdentifier(table)+"; ALTER TABLE "+quoteIdentifier(temporary)+" RENAME TO "+quoteIdentifier(table))
	return err
}

func quoteIdentifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func verifyDatabase(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check: %w", err)
	}
	var violation error
	if rows.Next() {
		var table, parent string
		var row sql.NullInt64
		var fk int
		if err := rows.Scan(&table, &row, &parent, &fk); err != nil {
			violation = err
		} else {
			violation = fmt.Errorf("table %s row %v references %s (FK %d)", table, row, parent, fk)
		}
	}
	if err := errors.Join(violation, rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("foreign_key_check: %w", err)
	}
	return quickCheck(ctx, tx)
}

func quickCheck(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) error {
	rows, err := db.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return fmt.Errorf("quick_check: %s", result)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("quick_check: expected one ok row, got %d", count)
	}
	return rows.Close()
}
