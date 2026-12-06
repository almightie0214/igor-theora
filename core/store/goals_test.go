package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestWheelVerdictIsAtomic(t *testing.T) {
	home := testdir.New(t)
	s, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.StartGoal("goal", "repo", "main", "run", "ref", "work", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.StartGoal("goal", "repo", "main", "run", "ref", "work", nil); err == nil {
		t.Fatal("duplicate Goal accepted")
	}
	if err := s.StartWheel("goal", 1); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "data", "theora.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER failed_handoff BEFORE INSERT ON handoffs BEGIN SELECT RAISE(ABORT, 'failed'); END"); err != nil {
		t.Fatal(err)
	}
	result := store.WheelResult{Snapshot: "candidate", Verdict: map[string]bool{"pass": true}, Project: "project",
		PairMetrics: map[string]int{"added": 2}, Decision: &store.Decision{Wheel: 1, Actor: "harness", Choice: "reset"}}
	if err := s.FinishWheel("goal", 1, result); err == nil {
		t.Fatal("wheel write error lost")
	}
	var count int
	for _, query := range []string{"SELECT count(*) FROM verdicts", "SELECT count(*) FROM wheels WHERE ended_at IS NOT NULL",
		"SELECT count(*) FROM decisions", "SELECT count(*) FROM pair_metrics"} {
		if err := db.QueryRow(query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial write: %s = %d, %v", query, count, err)
		}
	}
	if _, err := db.Exec("CREATE TRIGGER failed BEFORE UPDATE ON wheels BEGIN SELECT RAISE(ABORT, 'failed'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.StopGoal("goal", "error"); err == nil {
		t.Fatal("failed wheel update suppressed")
	}
	var reason string
	if err := db.QueryRow("SELECT end_reason FROM goals WHERE id='goal' AND status='stopped'").Scan(&reason); err != nil || reason != "error" {
		t.Fatalf("Goal remained active after a wheel write error: %q, %v", reason, err)
	}
}
