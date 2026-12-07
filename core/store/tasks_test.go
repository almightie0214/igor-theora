package store_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestConcurrentTaskNumbers(t *testing.T) {
	home := testdir.New(t)
	var wg sync.WaitGroup
	start := make(chan struct{})
	ids := make(chan string, 12)
	for range 2 {
		db, err := store.Open(home)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		wg.Go(func() {
			<-start
			for range 6 {
				id, err := db.AddTask("repo", "main", nil)
				if err != nil {
					t.Error(err)
					return
				}
				ids <- id
			}
		})
	}
	close(start)
	wg.Wait()
	close(ids)
	got := map[string]bool{}
	for id := range ids {
		got[id] = true
	}
	for i := range 12 {
		if id := fmt.Sprintf("T-%d", i+1); !got[id] {
			t.Errorf("missing %s in %v", id, got)
		}
	}
}

func TestRoundVerdictIsAtomic(t *testing.T) {
	home := testdir.New(t)
	s, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, err := s.AddTask("repo", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartRound(id, 1); err != nil {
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
	result := store.RoundResult{Snapshot: "candidate", Verdict: map[string]bool{"pass": true}, Project: "project",
		PairMetrics: map[string]int{"added": 2}, Decision: &store.Decision{Kind: "intervention", Round: 1, Actor: "harness", Choice: "reset"}}
	if err := s.FinishRound(id, 1, result); err == nil {
		t.Fatal("round write error lost")
	}
	var count int
	for _, query := range []string{"SELECT count(*) FROM verdicts", "SELECT count(*) FROM rounds WHERE ended_at IS NOT NULL",
		"SELECT count(*) FROM decisions", "SELECT count(*) FROM pair_metrics"} {
		if err := db.QueryRow(query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial write: %s = %d, %v", query, count, err)
		}
	}
	if _, err := db.Exec("CREATE TRIGGER failed BEFORE UPDATE ON rounds BEGIN SELECT RAISE(ABORT, 'failed'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.StopTask(id, "error", "테스트"); err == nil {
		t.Fatal("failed round update suppressed")
	}
	var reason string
	if err := db.QueryRow("SELECT end_reason FROM tasks WHERE id=? AND status='stopped'", id).Scan(&reason); err != nil || reason != "error" {
		t.Fatalf("Task remained active after a round write error: %q, %v", reason, err)
	}
}
