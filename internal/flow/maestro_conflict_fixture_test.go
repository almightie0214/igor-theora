package flow

import (
	"os"
	"path/filepath"
	"testing"
)

// MaestroConflictFixture exposes the existing conflict admission fixture only to
// external integration tests, without production fixture or storage authority.
func MaestroConflictFixture(t *testing.T) (Root, func(Root) Root) {
	t.Helper()
	r, _ := analysisFixture(t)
	return r, func(r Root) Root { return reopenDevelopmentDatabase(t, r) }
}

func MaestroRepairDeliveryFixture(t *testing.T) (Root, func(Root) Root) {
	t.Helper()
	r, _ := analysisBundleFixture(t, func(b *GoalBundle) {
		b.Tasks[0].Graph.Development.ConflictRepair = &ConflictRepairPolicy{
			PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "budget", MaxRepairs: 2,
			Allowed: []ConflictRepairAction{ConflictReprepare},
		}
	})
	return r, func(r Root) Root { return reopenDevelopmentDatabase(t, r) }
}

// Snapshot only this test's settled conflict fixture. No live database or model
// result is substituted for a successful formal execution.
func MaestroProcessConflictFixture(t *testing.T) (string, GoalID) {
	t.Helper()
	r, c := analysisFixture(t)
	var sequence int
	var name, path string
	if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	r.Shutdown()
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "bridge.sqlite3"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return directory, c.Goal
}
