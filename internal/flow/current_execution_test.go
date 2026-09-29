package flow

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestCurrentExecutionIgnoresHistoryPayloadAndMissingProjection(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "current-query-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	settleProviderRefusal(t, r, q)
	before, err := r.QueryExecutionTargets(t.Context(), caller, b.Project, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Invalid, large result bodies catch accidental deserialization, including
	// the current result. A new history row must not replace the owner pointer.
	seedLargeCurrentExecutionHistory(t, r, q)
	after, err := r.QueryExecutionTargets(t.Context(), caller, b.Project, nil)
	if err != nil {
		t.Fatal(err)
	}
	one, _ := json.Marshal(before.Runs)
	two, _ := json.Marshal(after.Runs)
	if !reflect.DeepEqual(before, after) || len(two) > 16*1024 || len(after.Runs) != len(b.Tasks) {
		t.Fatalf("current snapshot grew or changed with history: before=%d after=%d runs=%d", len(one), len(two), len(after.Runs))
	}
	assertCurrentExecutionPlan(t, r, b.Project)
	if _, err = r.store.db.Exec(`DELETE FROM flow_current_execution WHERE project=? AND task_id=?`, q.Project, q.Task); err != nil {
		t.Fatal(err)
	}
	missing, err := r.QueryExecutionTargets(t.Context(), caller, b.Project, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range missing.Runs {
		if run.Ref.Task == q.Task && (run.Run != "" || run.Diagnostic != "current_state_unavailable") {
			t.Fatal("missing pointer inferred a historical candidate", run)
		}
	}
}

func seedLargeCurrentExecutionHistory(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	large := strings.Repeat("not-json", 128*1024)
	allowNativeObservationCorruption(t, r)
	if _, err := r.store.db.Exec(`UPDATE flow_execution_observations SET result=? WHERE project=? AND run_id=?`, large, q.Project, q.RunID); err != nil {
		t.Fatal(err)
	}
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		return persistExecutionCheckpoint(t.Context(), tx, q.Project, q.RunID, []byte(large))
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		id := fmt.Sprintf("history-%d", i)
		_, err := r.store.db.Exec(`INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin)
 SELECT project,?,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,?,fixed_inputs,fixed_policy,replay_class,origin FROM flow_executions WHERE project=? AND id=?`, id, fmt.Sprintf("history-token-%d", i), q.Project, q.RunID)
		if err == nil {
			_, err = r.store.db.Exec(`INSERT INTO flow_execution_observations(project,run_id,result_id,epoch,claim_token,result_digest,result,receipt) SELECT project,id,?,epoch,claim_token,?,?,'{}' FROM flow_executions WHERE project=? AND id=?`, id+"-result", sha256Digest(large), large, q.Project, id)
		}
		if err == nil {
			_, err = r.store.db.Exec(`INSERT INTO flow_work_results VALUES(?,?,?,'retry_wait',?)`, q.Project, id, sha256Digest(large), id+"-fixture-acceptance")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestCurrentExecutionRetainsOtherActiveWorkAndUnknownEffects(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "active-current"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	seedLargeCurrentExecutionHistory(t, r, q)
	// The latest observed attempt need not be the only active work. Retained
	// external obligations also outlive the attempt displayed as current.
	if _, err = r.store.db.Exec(`UPDATE flow_current_execution SET run_id='history-1',summary=? WHERE project=? AND task_id=?`, canonicalJSON(ExecutionTargetRun{EffectState: "settled"}), q.Project, q.Task); err != nil {
		t.Fatal(err)
	}
	if _, err = r.store.db.Exec(`INSERT INTO flow_execution_operations VALUES(?,'history-0','pending','external-resource',X'','unknown')`, q.Project); err != nil {
		t.Fatal(err)
	}
	query, err := r.QueryExecutionTargets(t.Context(), caller, q.Project, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref := ScopeTaskRef{Goal: q.Goal, Task: q.Task}
	if query.Lifecycles[ref] != TaskRunning {
		t.Fatal("other active work was hidden by the latest attempt")
	}
	for _, current := range query.Runs {
		if current.Ref == ref && current.EffectState != "unknown" {
			t.Fatal("current result erased another attempt's unsettled effect")
		}
	}
}

func assertCurrentExecutionPlan(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	rows, err := r.store.db.Query(`EXPLAIN QUERY PLAN `+currentExecutionQuery, project)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
		if strings.Contains(detail, "SCAN r") || strings.Contains(detail, "SCAN c") {
			t.Fatal("current query scans attempt history", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan, "\n"), "SEARCH r USING INDEX") {
		t.Fatal("Run lookup must use exact identity index", plan)
	}
}

func sha256Digest(text string) []byte {
	digest := sha256.Sum256([]byte(text))
	return digest[:]
}
