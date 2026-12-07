package store_test

import (
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestUsageReportIncludesTotalsBeyondRecentRows(t *testing.T) {
	db, err := store.Open(testdir.Home(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := range 201 {
		id, err := db.AddTask("repo", "main", map[string]string{"outcome": "한 줄 제목\r\n본문"})
		if err != nil {
			t.Fatal(err)
		}
		u := codex.Usage{Input: 3, CachedInput: 2, Output: 1, Known: codex.UsageKnown{CachedInput: i != 0}}
		if err := db.Usage(id, 0, "", "reviewer", 0, "codex", "m", "codex", u); err != nil {
			t.Fatal(err)
		}
	}
	report, err := db.UsageReport("repo", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Rows) != 200 || report.Total.Input != 603 || report.Total.CachedInput != nil || report.Total.Output != 201 {
		t.Fatalf("rows=%d total=%+v", len(report.Rows), report.Total)
	}
	latest := report.Rows[0]
	if latest.Title != "한 줄 제목" || latest.CachedInput == nil || *latest.CachedInput != 2 {
		t.Fatalf("latest=%+v", latest)
	}
	checkUsageBoundary(t, db, latest)
}

func checkUsageBoundary(t *testing.T, db *store.Store, latest store.UsageRow) {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, latest.LastAt)
	if err != nil {
		t.Fatal(err)
	}
	report, err := db.UsageReport("repo", at.In(time.FixedZone("KST", 9*3600)))
	if err != nil || len(report.Rows) == 0 || report.Rows[0].ID != latest.ID {
		t.Fatalf("inclusive boundary rows=%d err=%v", len(report.Rows), err)
	}
	report, err = db.UsageReport("repo", at.Add(time.Nanosecond))
	if err != nil || len(report.Rows) != 0 || report.Total.Input != 0 {
		t.Fatalf("after latest=%+v err=%v", report, err)
	}
}
