package store

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"reflect"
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
		{"ReadOnlyOld", auditReadOnlyOld},
		{"WriterReopen", auditWriterReopen},
		{"PartialValues", auditPartialValues},
		{"InvalidStoredValues", auditInvalidStoredValues},
		{"ConcurrentOpen", auditConcurrentOpen},
		{"OpenRollback", auditOpenRollback},
		{"PurposeRebuild", auditPurposeRebuild},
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

func auditReadOnlyOld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.sqlite3")
	db := auditDB(t, path, auditOldSchema)
	if _, err := db.Exec(auditOldInsert); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := db.QueryRow("PRAGMA schema_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	got, err := ReadJudgeAudit(context.Background(), path)
	want := JudgeAudit{ID: 1, JudgeUsage: JudgeUsage{
		At: time.Date(2026, 10, 12, 3, 4, 5, 0, time.UTC), Purpose: "lessons", GoalID: "g", TaskID: "t", RunID: 7,
		Model: "typesafe:jev", Requests: 2, InputTokens: 43, OutputTokens: 5, Error: "failed request",
	}}
	if err != nil || !reflect.DeepEqual(got, []JudgeAudit{want}) {
		t.Fatalf("old audit = %+v, %v", got, err)
	}
	var after int
	if err := db.QueryRow("PRAGMA schema_version").Scan(&after); err != nil || after != version {
		t.Fatalf("read changed schema: %d -> %d, %v", version, after, err)
	}
	if _, err := ReadJudgeAudit(context.Background(), filepath.Join(t.TempDir(), "absent.sqlite3")); err == nil {
		t.Fatal("missing audit database accepted")
	}
	if _, err := db.Exec("ALTER TABLE judge_usage ADD COLUMN spend_key TEXT"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadJudgeAudit(context.Background(), path); err == nil {
		t.Fatal("incomplete audit schema accepted")
	}
}

func auditUsage() JudgeUsage {
	return JudgeUsage{At: time.Date(2026, 11, 1, 1, 2, 3, 0, time.UTC), Purpose: "memory", Model: "typesafe:jev", Requests: 1, InputTokens: 17,
		Spend: &JudgeSpend{Key: "call-one", At: time.Date(2026, 10, 31, 23, 59, 0, 0, time.UTC), EstimatedUSD: 0.125}}
}

func auditWriterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.sqlite3")
	old := auditDB(t, path, auditOldSchema)
	insert, err := old.Prepare(auditOldInsert)
	if err != nil {
		t.Fatal(err)
	}
	defer insert.Close()
	if _, err := insert.Exec(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := insert.Exec(); err != nil {
		t.Fatalf("already open writer: %v", err)
	}
	u := auditUsage()
	if err := s.AddJudgeUsage(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	auditReopenedWriters(t, path)
}

func auditReopenedWriters(t *testing.T, path string) {
	old := auditDB(t, path, auditOldSchema)
	if _, err := old.Exec(auditOldInsert); err != nil {
		t.Fatalf("reopened old SQL writer: %v", err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u := auditUsage()
	u.Spend = &JudgeSpend{Key: "zero-cost", At: u.Spend.At}
	if err := s.AddJudgeUsage(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	got, err := ReadJudgeAudit(context.Background(), path)
	if err != nil || len(got) != 5 {
		t.Fatalf("audit after writers: %+v, %v", got, err)
	}
	if got[0].Spend != nil || got[1].Spend != nil || got[3].Spend != nil || !reflect.DeepEqual(got[2].JudgeUsage, auditUsage()) || !reflect.DeepEqual(got[4].JudgeUsage, u) {
		t.Fatalf("writer identity or metadata changed: %+v", got)
	}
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
	db := auditDB(t, path, definition)
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadJudgeAudit(context.Background(), path); err == nil || got != nil {
		t.Fatalf("malformed audit returned as complete: %+v, %v", got, err)
	}
}

func auditConcurrentOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent.sqlite3")
	db := auditDB(t, path, auditOldSchema)
	if _, err := db.Exec(auditOldInsert); err != nil {
		t.Fatal(err)
	}
	start, result := make(chan struct{}), make(chan error, 4)
	for range 4 {
		go func() {
			<-start
			s, err := Open(path)
			if err == nil {
				err = s.Close()
			}
			result <- err
		}()
	}
	close(start)
	for range 4 {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
	got, err := ReadJudgeAudit(context.Background(), path)
	if err != nil || len(got) != 1 || got[0].ID != 1 || got[0].Spend != nil {
		t.Fatalf("concurrent audit: %+v, %v", got, err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.AddJudgeUsage(context.Background(), auditUsage()); err != nil {
		t.Fatal(err)
	}
}

func auditOpenRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.sqlite3")
	db := auditDB(t, path, auditOldSchema)
	if _, err := db.Exec(auditOldInsert + "; CREATE TABLE judge_usage_next (kept TEXT)"); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := db.QueryRow("SELECT sql FROM sqlite_master WHERE name='judge_usage'").Scan(&before); err != nil {
		t.Fatal(err)
	}
	beforeRows, err := ReadJudgeAudit(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err == nil {
		opened.Close()
		t.Fatal("Open accepted blocked purpose rebuild")
	}
	var after string
	if err := db.QueryRow("SELECT sql FROM sqlite_master WHERE name='judge_usage'").Scan(&after); err != nil || after != before {
		t.Fatalf("failed Open changed schema: %q, %v", after, err)
	}
	got, err := ReadJudgeAudit(context.Background(), path)
	if err != nil || !reflect.DeepEqual(got, beforeRows) {
		t.Fatalf("failed Open changed data: %+v, %v", got, err)
	}
	if _, err := db.Exec("DROP TABLE judge_usage_next"); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.AddJudgeUsage(context.Background(), auditUsage()); err != nil {
		t.Fatal(err)
	}
	got, err = ReadJudgeAudit(context.Background(), path)
	if err != nil || len(got) != 2 || got[1].ID != 2 {
		t.Fatalf("retry id or data changed: %+v, %v", got, err)
	}
}

func auditPurposeRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rebuild.sqlite3")
	// Metadata precedes the original fields to distinguish named copying from SELECT *.
	definition := strings.Replace(auditOldSchema, "at TEXT NOT NULL,", "spend_at TEXT, estimated_usd REAL, spend_key TEXT, at TEXT NOT NULL,", 1)
	db := auditDB(t, path, definition)
	query := strings.Replace(auditOldInsert, "error)", "error,spend_key,spend_at,estimated_usd)", 1)
	query = strings.TrimSuffix(query, ")") + ",'linked','2026-09-30T23:59:00Z',0.5)"
	if _, err := db.Exec(query + ";" + auditOldInsert + ";DELETE FROM judge_usage WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	before, err := ReadJudgeAudit(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	for round := range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddJudgeUsage(context.Background(), auditUsage()); err != nil {
			s.Close()
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := ReadJudgeAudit(context.Background(), path)
		if err != nil || len(got) != round+2 || !reflect.DeepEqual(got[:1], before) || got[len(got)-1].ID != int64(round+3) {
			t.Fatalf("rebuild round %d: %+v, %v; before=%+v", round, got, err, before)
		}
	}
}
