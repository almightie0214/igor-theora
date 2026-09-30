package studio

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurrentExecutionReadsBoundedBudgetWithoutHistory(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "current.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	loop, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	loop.Budget.InputTokens = 123
	loop.Budget.Unsettled = []string{"invocation-unknown"}
	if err = s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	wanted := []string{c.Origin.WorkExecution.RunID}
	before, err := s.QueryCurrentExecutionRuns(t.Context(), "p", wanted)
	if err != nil || len(before) != 1 || before[0].Budget.InputTokens != 123 || before[0].Budget.UnknownUsage != 1 {
		t.Fatal(before, err)
	}
	seedLargeCurrentStudioHistory(t, s, m)
	after, err := s.QueryCurrentExecutionRuns(t.Context(), "p", wanted)
	if err != nil {
		t.Fatal(err)
	}
	one, _ := json.Marshal(before)
	two, _ := json.Marshal(after)
	if string(one) != string(two) || len(two) > 8*1024 {
		t.Fatal("query depends on historical payloads", len(one), len(two))
	}
	assertUnavailableCurrentStudioProjection(t, s, m, wanted)
}

func assertUnavailableCurrentStudioProjection(t *testing.T, s *Store, m RunManifest, wanted []string) {
	t.Helper()
	foreign, err := s.QueryCurrentExecutionRuns(t.Context(), "foreign", wanted)
	if err != nil || len(foreign) != 0 {
		t.Fatal("cross-project current binding", foreign, err)
	}
	if _, err = s.db.Exec(`DELETE FROM studio_execution_summaries WHERE run_id=?`, m.ID); err != nil {
		t.Fatal(err)
	}
	missing, err := s.QueryCurrentExecutionRuns(t.Context(), "p", wanted)
	if err != nil || len(missing) != 1 || missing[0].Budget != nil || len(missing[0].PreparationReasons) != 1 || missing[0].PreparationReasons[0] != "current_state_unavailable" {
		t.Fatal("missing projection reconstructed history or reset usage", missing, err)
	}
}

func seedLargeCurrentStudioHistory(t *testing.T, s *Store, m RunManifest) {
	t.Helper()
	large := strings.Repeat("not-json", 128*1024)
	for _, query := range []string{`UPDATE studio_loops SET result=? WHERE run_id=?`, `UPDATE studio_budget_accounts SET summary=? WHERE head=?`} {
		if _, err := s.db.Exec(query, large, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 40 {
		if _, err := s.db.Exec(`INSERT INTO studio_runs(run_id,project,work_execution,lane,admission) VALUES(?,'p',?,?,?)`, fmt.Sprintf("historical-%d", i), fmt.Sprintf("old-node-%d", i), m.Admission.Lane.ID, large); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCurrentExecutionBatchPreservesOrderAndMissingIDs(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "batch.sqlite"))
	command := manifestFixture(t, store)
	first, err := admitSessionFixture(store, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	command.Origin.WorkExecution.RunID = "second-attempt"
	second, err := admitSessionFixture(store, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := store.QueryCurrentExecutionRuns(t.Context(), "p", []string{"second-attempt", "missing-attempt", "node-run", "second-attempt"})
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	if rows[0].ID != second.ID || rows[1].ID != first.ID || rows[2].ID != second.ID {
		t.Fatal("batch reordered or deduplicated requested identities")
	}
}
