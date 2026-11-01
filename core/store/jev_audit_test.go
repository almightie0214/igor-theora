package store

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const auditOldSchema = `CREATE TABLE IF NOT EXISTS judge_usage (
 id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL,
 purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator','lessons','assistant_detect','assistant_review')),
 goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL,
 requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL,
 error TEXT NOT NULL DEFAULT '')`

const auditOldInsert = `INSERT INTO judge_usage(at,purpose,goal_id,task_id,run_id,model,requests,input_tokens,output_tokens,error)
 VALUES('2026-10-12T03:04:05Z','lessons','g','t',7,'typesafe:jev',2,43,5,'failed request')`

func TestJevAudit(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"PartialValues", auditPartialValues},
		{"InvalidStoredValues", auditInvalidStoredValues},
	} {
		t.Run(tc.name, tc.run)
	}
}

func auditDB(t *testing.T, path, definition string) *sql.DB {
	db, err := sql.Open("sqlite", writerDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(definition); err != nil {
		t.Fatal(err)
	}
	return db
}

func auditUsage() JudgeUsage {
	return JudgeUsage{At: time.Date(2026, 11, 1, 1, 2, 3, 0, time.UTC), Purpose: "memory", Model: "typesafe:jev", Requests: 1, InputTokens: 17,
		Spend: &JudgeSpend{Key: "call-one", At: time.Date(2026, 10, 31, 23, 59, 0, 0, time.UTC), EstimatedUSD: 0.125}}
}

func auditPartialValues(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, spend := range []*JudgeSpend{
		{At: auditUsage().At}, {Key: "key"},
		{Key: "key", At: auditUsage().At, EstimatedUSD: -1},
		{Key: "key", At: auditUsage().At, EstimatedUSD: math.NaN()},
		{Key: "key", At: auditUsage().At, EstimatedUSD: math.Inf(1)},
	} {
		u := auditUsage()
		u.Spend = spend
		if err := s.AddJudgeUsage(ctx, u); err == nil {
			t.Fatalf("accepted invalid metadata: %+v", spend)
		}
	}
	for mask := 1; mask < 7; mask++ {
		var key, at, usd any
		if mask&1 != 0 {
			key = "key"
		}
		if mask&2 != 0 {
			at = timestamp(auditUsage().At)
		}
		if mask&4 != 0 {
			usd = 0.25
		}
		query := strings.Replace(auditOldInsert, "error)", "error,spend_key,spend_at,estimated_usd)", 1)
		query = strings.TrimSuffix(query, ")") + ",?,?,?)"
		if _, err := s.db.Exec(query, key, at, usd); err == nil {
			t.Fatalf("INSERT accepted partial mask %d", mask)
		}
		auditBadRead(t, query, key, at, usd)
	}
	if _, err := s.db.Exec(auditOldInsert); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE judge_usage SET spend_key='partial'"); err == nil {
		t.Fatal("UPDATE accepted partial metadata")
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM judge_usage WHERE spend_key IS NOT NULL").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejections changed audit: %d, %v", count, err)
	}
}

func auditInvalidStoredValues(t *testing.T) {
	query := strings.Replace(auditOldInsert, "error)", "error,spend_key,spend_at,estimated_usd)", 1)
	query = strings.TrimSuffix(query, ")") + ",?,?,?)"
	for _, row := range []struct {
		key, at string
		usd     float64
	}{
		{"", "2026-10-12T03:04:05Z", 0.25},
		{"key", "not a time", 0.25},
		{"key", "2026-10-12T03:04:05Z", -1},
		{"key", "2026-10-12T03:04:05Z", math.Inf(1)},
	} {
		auditBadRead(t, query, row.key, row.at, row.usd)
	}
}

func auditBadRead(t *testing.T, query string, args ...any) {
	path := filepath.Join(t.TempDir(), "bad.sqlite3")
	definition := strings.TrimSuffix(auditOldSchema, ")") + ",spend_key TEXT,spend_at TEXT,estimated_usd REAL)"
	db := auditDB(t, path, definition+"; PRAGMA user_version=1")
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadJudgeAudit(context.Background(), path); err == nil || got != nil {
		t.Fatalf("malformed audit returned as complete: %+v, %v", got, err)
	}
}
