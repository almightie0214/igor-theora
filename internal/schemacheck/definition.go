// Package schemacheck compares owner-declared current SQLite DDL with physical
// storage. It never changes the inspected database or converts stored records.
package schemacheck

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

// Definition contains trusted, compiled owner DDL, not caller-supplied SQL.
// SQLite itself resolves the expected table/index/trigger definitions once in
// an isolated empty in-memory database; no schema version marker is involved.
type Definition struct {
	ddl      string
	once     sync.Once
	err      error
	expected map[string]string
	names    []any
}

func New(ddl string) *Definition { return &Definition{ddl: ddl} }

// Verify reads only the declared objects. Independent subsystem storage may
// coexist in the same database and is checked by its own lifecycle owner.
func (d *Definition) Verify(ctx context.Context, tx *sql.Tx) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.once.Do(func() { d.err = d.load() })
	if d.err != nil {
		return d.err
	}
	query := "SELECT name,sql FROM sqlite_master WHERE name IN (" + strings.TrimSuffix(strings.Repeat("?,", len(d.names)), ",") + ") ORDER BY name"
	rows, err := tx.QueryContext(ctx, query, d.names...)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			return err
		}
		if normalize(ddl) != d.expected[name] {
			return fmt.Errorf("current schema object %s differs from owner DDL", name)
		}
		seen++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if seen != len(d.expected) {
		return fmt.Errorf("current schema is incomplete: found %d of %d declared objects", seen, len(d.expected))
	}
	return nil
}

func (d *Definition) load() error {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(d.ddl); err != nil {
		return fmt.Errorf("invalid compiled schema DDL: %w", err)
	}
	rows, err := db.Query("SELECT name,sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return err
	}
	defer rows.Close()
	d.expected = make(map[string]string)
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			return err
		}
		d.expected[name] = normalize(ddl)
		d.names = append(d.names, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(d.expected) == 0 {
		return fmt.Errorf("compiled schema DDL declares no objects")
	}
	return nil
}

// Only checkout line endings are normalized; SQL literals and constraints must
// remain exact, including whitespace within quoted data.
func normalize(ddl string) string {
	return strings.TrimSpace(ddlTokens.ReplaceAllStringFunc(ddl, func(token string) string {
		if strings.ContainsAny(token[:1], "'\"`[") {
			return token
		}
		return strings.ReplaceAll(token, "\r\n", "\n")
	}))
}

var ddlTokens = regexp.MustCompile("(?s)'(?:''|[^'])*'|\"(?:\"\"|[^\"])*\"|`(?:``|[^`])*`|\\[[^]]*\\]|--[^\\r\\n]*|/\\*.*?\\*/|\\r\\n")
