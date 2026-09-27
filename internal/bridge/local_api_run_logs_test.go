package bridge

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPILogBatchFence(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "logs-claim")
	manifest := admitDetailFixture(t, rt, run)
	query := localLogsQuery{Project: "project", Goal: "goal", Task: run.Task}
	batch := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	assertRunLogSnapshotJSONArrays(t, batch)
	assertMalformedRunLogSnapshotRejected(t, api, token, query, batch)
	batch, pages := drainRunLogSnapshot(t, api, token, query, batch)
	if len(pages) != 1 || pages[0].Manifest.ID != manifest.ID || pages[0].Manifest.NodeRun != run.RunID || batch.Scope == "" || batch.CoveredThrough == "" || batch.ReadyThrough == "" {
		t.Fatal(batch)
	}
	query.Task = "foreign"
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code == 200 {
		t.Fatal("foreign task exposed")
	}
	query.Task = run.Task
	query.Scope, query.After, query.Snapshot = batch.Scope, batch.ReadyThrough, nil
	if replay := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query); len(replay.Pages) != 0 || replay.Scope != batch.Scope {
		t.Fatal("reconnect did not replay exact scope", replay)
	}
	query.After = "01"
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code != http.StatusBadRequest {
		t.Fatal("malformed decimal position accepted", w.Code)
	}
	query.After = "999999999999999999"
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code == http.StatusOK {
		t.Fatal("future position accepted")
	}
	query.Scope, query.After = "foreign", batch.ReadyThrough
	assertRunLogScopeChanged(t, api, token, query)
	query.Project = "foreign"
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code != 403 {
		t.Fatal("foreign project accepted", w.Code)
	}
	if w := localRequest(t, api, "wrong", "/api/run/logs/query", query); w.Code != 401 {
		t.Fatal("unauthenticated batch accepted", w.Code)
	}
}

func TestPublicRunLogBatchPreservesRecordedAt(t *testing.T) {
	want := "2026-09-27T08:05:52.236Z"
	got := publicRunLogBatch(studio.RunLogBatch{RecordedAt: want})
	if got.RecordedAt != want {
		t.Fatal("public log batch lost its recorded time", got)
	}
}

func TestLocalAPILogSnapshotKeepsHistoricalMissingTimeEmpty(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "logs-historical-time")
	manifest := admitDetailFixture(t, rt, run)
	insertBridgeRunLogObservation(t, rt, manifest.ID, "current-dispatch")
	var currentTime string
	if err := rt.database.QueryRow(`SELECT t.recorded_at FROM studio_run_log_observations o JOIN studio_run_log_times t ON t.sequence=o.sequence WHERE o.dispatch='current-dispatch'`).Scan(&currentTime); err != nil {
		t.Fatal(err)
	}
	insertBridgeRunLogObservation(t, rt, manifest.ID, "historical-dispatch")
	if _, err := rt.database.Exec(`DROP TRIGGER studio_run_log_times_no_delete;
DELETE FROM studio_run_log_times WHERE sequence=(SELECT sequence FROM studio_run_log_observations WHERE dispatch='historical-dispatch')`); err != nil {
		t.Fatal(err)
	}
	query := localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task}
	result := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	_, pages := drainRunLogSnapshot(t, api, token, query, result)
	foundCurrent, foundHistorical := false, false
	for _, page := range pages {
		for _, batch := range page.Batches {
			switch batch.Dispatch {
			case "current-dispatch":
				foundCurrent = batch.RecordedAt == currentTime
			case "historical-dispatch":
				foundHistorical = batch.RecordedAt == ""
			}
		}
	}
	if !foundCurrent || !foundHistorical {
		t.Fatal("snapshot did not preserve recorded and missing times", pages)
	}
}

func assertRunLogSnapshotJSONArrays(t *testing.T, batch localLogsResult) {
	t.Helper()
	wire, err := json.Marshal(batch)
	if err != nil || bytes.Contains(wire, []byte(`"Batches":null`)) {
		t.Fatal("snapshot response changed array contract", string(wire), err)
	}
}

func assertRunLogScopeChanged(t *testing.T, api *LocalAPI, token string, query localLogsQuery) {
	t.Helper()
	w := localRequest(t, api, token, "/api/run/logs/query", query)
	var result struct{ Error string }
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != http.StatusConflict || result.Error != "run_log_scope_changed" {
		t.Fatal("foreign scope did not return the recoverable code", w.Code, w.Body.String())
	}
}

func assertMalformedRunLogSnapshotRejected(t *testing.T, api *LocalAPI, token string, query localLogsQuery, batch localLogsResult) {
	t.Helper()
	malformed := *batch.Snapshot
	malformed.Target = "01"
	w := localRequest(t, api, token, "/api/run/logs/query", localLogsQuery{Project: query.Project, Goal: query.Goal, Task: query.Task, Scope: batch.Scope, Snapshot: &malformed})
	if w.Code != http.StatusBadRequest {
		t.Fatal("malformed snapshot position accepted", w.Code)
	}
}

func TestLocalAPILogSnapshotResumesBoundedLegacyKeysetBeforeCatchUp(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "logs-paged")
	manifest := admitDetailFixture(t, rt, run)
	insertLegacyLogIntents(t, rt, manifest.ID, 6)
	oldBudget := runLogSnapshotBytes
	runLogSnapshotBytes = 1
	t.Cleanup(func() { runLogSnapshotBytes = oldBudget })
	query := localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task}
	result := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	insertBridgeRunLogObservation(t, rt, manifest.ID, "late-dispatch")
	var recordedAt string
	if err := rt.database.QueryRow(`SELECT t.recorded_at FROM studio_run_log_observations o JOIN studio_run_log_times t ON t.sequence=o.sequence WHERE o.dispatch='late-dispatch'`).Scan(&recordedAt); err != nil {
		t.Fatal(err)
	}
	seenCursors, seenDispatches := map[string]bool{}, map[string]bool{}
	pages := append([]localRunLogPage(nil), result.Pages...)
	for result.Snapshot != nil {
		raw, _ := json.Marshal(result.Snapshot)
		key := string(raw)
		if seenCursors[key] {
			t.Fatal("snapshot cursor did not advance", key)
		}
		seenCursors[key] = true
		query.Scope, query.Snapshot = result.Scope, result.Snapshot
		result = localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
		pages = append(pages, result.Pages...)
	}
	for _, page := range pages {
		for _, batch := range page.Batches {
			if seenDispatches[batch.Dispatch] {
				t.Fatal("snapshot duplicated dispatch", batch.Dispatch)
			}
			seenDispatches[batch.Dispatch] = true
		}
	}
	if len(seenDispatches) != 6 || seenDispatches["late-dispatch"] || len(result.Replay.Batches) != 1 || result.Replay.Batches[0].Dispatch != "late-dispatch" || result.Replay.Batches[0].RecordedAt != recordedAt || result.ReadyThrough == "" {
		t.Fatal("snapshot did not finish before catch-up", len(seenDispatches), result)
	}
}

func insertLegacyLogIntents(t *testing.T, rt *bridgeRuntime, run studio.AgentRunID, count int) {
	t.Helper()
	tx, err := rt.database.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range count {
		dispatch, invocation := fmt.Sprintf("legacy-dispatch-%d", i), fmt.Sprintf("legacy-invocation-%d", i)
		evidence := studio.DispatchEvidence{Dispatch: dispatch, Reservation: studio.ReservationResult{Binding: studio.CallBinding{AgentRun: string(run), Invocation: invocation, Dispatch: dispatch}}, OAuth: &studio.OAuthDispatchEvidence{Request: studio.InvocationRequest{ID: invocation, OutputContract: "implementation_result"}}}
		raw, err := json.Marshal(evidence)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(`INSERT INTO studio_http_intents(dispatch,run_id,selection,evidence) VALUES(?,?,?,?)`, dispatch, run, fmt.Sprintf("legacy-selection-%d", i), raw); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(raw)
		if _, err = tx.Exec(`INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, run, "legacy-intent-"+dispatch, "invocation", invocation, "dispatch/"+dispatch+"/intent", digest[:]); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func insertBridgeRunLogObservation(t *testing.T, rt *bridgeRuntime, run studio.AgentRunID, dispatch string) {
	insertBridgeRunLogObservationAt(t, rt, run, 0, dispatch)
}

func insertBridgeRunLogObservationAt(t *testing.T, rt *bridgeRuntime, run studio.AgentRunID, sequence int64, dispatch string) {
	t.Helper()
	observation := studio.RunLogPublicObservation{Constituent: "late-constituent", Invocation: "late-invocation", Sequence: 1, Target: "dispatch", TargetID: dispatch, Kind: "dispatch_update", Status: "completed"}
	payload, _ := json.Marshal([]studio.RunLogPublicObservation{observation})
	constituents, _ := json.Marshal([]string{observation.Constituent})
	digest := sha256.Sum256(payload)
	tx, err := rt.database.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	command := "late-observation-" + dispatch
	var result sql.Result
	if sequence == 0 {
		result, err = tx.Exec(`INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, run, command, "public_observation", observation.Invocation, command, digest[:])
	} else {
		result, err = tx.Exec(`INSERT INTO studio_run_evidence(sequence,run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?,?)`, sequence, run, command, "public_observation", observation.Invocation, command, digest[:])
	}
	if err != nil {
		t.Fatal(err)
	}
	sequence, err = result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`INSERT INTO studio_run_log_observations(sequence,dispatch,target,target_id,constituents,payload,payload_bytes) VALUES(?,?,?,?,?,?,?)`, sequence, dispatch, observation.Target, observation.TargetID, constituents, payload, len(payload)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestLocalAPILogBatchSequenceUsesCanonicalDecimalString(t *testing.T) {
	const sequence = int64(1<<53 + 1)
	const decimal = "9007199254740993"
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "logs-decimal-sequence")
	manifest := admitDetailFixture(t, rt, run)
	insertBridgeRunLogObservationAt(t, rt, manifest.ID, sequence, "decimal-dispatch")
	query := localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task}
	result := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	result, pages := drainRunLogSnapshot(t, api, token, query, result)
	var batches []localRunLogBatch
	for _, page := range pages {
		batches = append(batches, page.Batches...)
		if page.CoveredThrough != decimal || len(page.Batches) != 0 && page.Next != decimal {
			t.Fatalf("page cursor precision changed: %+v", page)
		}
	}
	if len(batches) != 1 || batches[0].Sequence != decimal || result.Replay.Through != decimal || result.ReadyThrough != decimal {
		t.Fatalf("sequence precision changed: pages=%+v ready=%q", pages, result.ReadyThrough)
	}
}

func drainRunLogSnapshot(t *testing.T, api *LocalAPI, token string, query localLogsQuery, result localLogsResult) (localLogsResult, []localRunLogPage) {
	t.Helper()
	pages := append([]localRunLogPage(nil), result.Pages...)
	for result.Snapshot != nil {
		query.Scope, query.Snapshot = result.Scope, result.Snapshot
		result = localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
		pages = append(pages, result.Pages...)
	}
	return result, pages
}

func TestLocalAPILogSnapshotIncludesEveryCurrentGraphRetry(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	first := harnessClaim(t, rt.root.flow, "logs-first")
	firstManifest := admitDetailFixture(t, rt, first)
	failure := fakeResult(first)
	failure.CommandID, failure.ResultID = "logs-fail", "logs-failed"
	failure.Class, failure.Outcome, failure.Outputs = "retryable_failure", "", nil
	failure.ReplayClass = flow.ReplaySideEffectFree
	if _, err := rt.root.flow.Settle(t.Context(), failure); err != nil {
		t.Fatal(err)
	}
	retry := harnessClaim(t, rt.root.flow, "logs-retry")
	material, err := rt.root.flow.ReadClaimMaterial(t.Context(), retry)
	if err != nil {
		t.Fatal(err)
	}
	request, err := studioClaimRequest(retry, material)
	if err != nil {
		t.Fatal(err)
	}
	crewMaterial, err := studio.CaptureCrewMaterial(firstManifest.Admission.Crew, firstManifest.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	retryManifest, err := rt.agents.store.Admit(t.Context(), studio.AdmissionCommand{Lane: firstManifest.Admission.Lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &request}, Crew: crewMaterial, Execution: firstManifest.Admission.Execution, ContextView: "logs-retry", Budget: firstManifest.Admission.Budget})
	if err != nil {
		t.Fatal(err)
	}
	result := localResult[localLogsResult](t, api, token, "/api/run/logs/query", localLogsQuery{Project: first.Project, Goal: first.Goal, Task: first.Task})
	found := map[studio.AgentRunID]bool{}
	for _, page := range result.Pages {
		found[page.Manifest.ID] = true
	}
	if len(result.Pages) != 2 || !found[firstManifest.ID] || !found[retryManifest.ID] {
		t.Fatal("current Graph retries missing or reordered", result)
	}
}
