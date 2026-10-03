package studio

import (
	"database/sql"
	"encoding/json"
	"testing"
)

// Reader fixtures still create a real selection parent. Deliberately orphaned
// journals must disable FK enforcement explicitly on their fixture connection.
func seedCallParent(t testing.TB, db *sql.DB, run AgentRunID, id, dispatch string) {
	t.Helper()
	var raw []byte
	if err := db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var admission AdmissionSnapshot
	if err := json.Unmarshal(raw, &admission); err != nil {
		t.Fatal(err)
	}
	q := admission.Origin.WorkExecution
	binding := CallBinding{Project: q.Project, CommandID: id, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: string(run), Invocation: id, Dispatch: dispatch}
	owner, _ := json.Marshal(studioCallOwner(binding))
	receipt, _ := json.Marshal(SelectionReceipt{ID: id, Binding: binding})
	if _, err := db.Exec(`INSERT INTO studio_selections VALUES(?,?,?,?,?,1,1,?,?,0)`, id, owner, id, dispatch, "fixture-"+id, []byte(`{}`), receipt); err != nil {
		t.Fatal(err)
	}
}
