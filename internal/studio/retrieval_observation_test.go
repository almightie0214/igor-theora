package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

func TestRetrievalObservationsKeepSelectionInclusionAndUseMeaningsDistinct(t *testing.T) {
	fixture := composedRetrievalContextFixture(t)
	assertObservationKinds(t, fixture.store, fixture.command.Run, map[string]int{"selected": 1})
	wire, err := EncodeCodexInvocation(fixture.command.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = fixture.store.beginOAuthDispatch(t.Context(), fixture.command, wire); err != nil {
		t.Fatal(err)
	}
	assertObservationKinds(t, fixture.store, fixture.command.Run, map[string]int{"selected": 1, "included": 1})

	var binding InvocationRetrievalBinding
	binding = fixture.command.Request.Retrieval[0]
	if binding.Observation == "" {
		t.Fatal("included receipt was not exposed with the exact request range")
	}
	var receipt []byte
	if err = fixture.store.db.QueryRow(`SELECT receipt FROM studio_retrieval_observations WHERE observation_id=?`, binding.Observation).Scan(&receipt); err != nil || strings.Contains(string(receipt), "retry E42") {
		t.Fatal("bounded observation missing or leaked source body", err, string(receipt))
	}
}

func TestLaterReadCreatesOneQualifiedMissOnlyForSameInvocation(t *testing.T) {
	s, command, port := productionRouteSetup(t, false, "miss candidate")
	body := []byte(strings.Repeat("x ", 7_000))
	receipt := indexProjectSource(t, s, ProjectSourceCommand{
		Project: command.Lane.Room.Project, Command: "miss-source", Kind: "knowledge", Lineage: "miss-candidate",
		Revision: sha256.Sum256([]byte("miss-r1")), Title: "miss candidate", Projection: body, ProjectReadable: true, Available: true,
	})
	request, _ := composeRetrievalFixture(t, s, command, port, "miss candidate")
	view, err := s.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: command.Lane, Run: command.Run, Checkpoint: "checkpoint", RemainingWork: "same-stage", Request: request})
	if err != nil || view.Invocation == nil || len(view.Invocation.Retrieval) != 0 {
		t.Fatal("fixture did not select then drop the source", err, view.Invocation)
	}
	assertObservationKinds(t, s, command.Run, map[string]int{"selected": 1})

	call := ToolCall{Lane: command.Lane, Run: command.Run, Invocation: request.ID, ID: "later-read", Tool: "source.read", Source: receipt.Source, Limit: 1}
	recordOpenedFixture(t, s, command.Lane.Room.Project, call)
	recordOpenedFixture(t, s, command.Lane.Room.Project, call)
	assertObservationKinds(t, s, command.Run, map[string]int{"selected": 1, "opened": 1, "miss": 1})

	call.ID, call.Invocation = "changed-stage-read", request.ID+"-changed"
	recordOpenedFixture(t, s, command.Lane.Room.Project, call)
	assertObservationKinds(t, s, command.Run, map[string]int{"selected": 1, "opened": 2, "miss": 1})
}

func TestExplicitSearchThenReadRecordsOneOpenedReceiptOnReplay(t *testing.T) {
	s, read := sourceReadObservationFixture(t)
	search := read
	search.ID, search.Invocation, search.Tool, search.Source, search.Query, search.Limit = "search-before-open", "search-before-open-invocation", "context.search", "", "opened", MaxProjectSourceHits
	result, err := s.DispatchTool(t.Context(), search)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal("explicit search failed", result, err)
	}
	var found ProjectSourceSearchResult
	if err = json.Unmarshal(result.Output, &found); err != nil || len(found.Hits) != 1 || found.Hits[0].Source != read.Source {
		t.Fatal("explicit search did not return the authorized source", found, err)
	}
	first, err := s.DispatchTool(t.Context(), read)
	if err != nil || first.Status != ToolSucceeded {
		t.Fatal("explicit source read failed", first, err)
	}
	var opened ProjectSourceRead
	if err = json.Unmarshal(first.Output, &opened); err != nil || opened.Observation == "" {
		t.Fatal("source read omitted opened receipt", opened, err)
	}
	second, err := s.DispatchTool(t.Context(), read)
	if err != nil || string(second.Output) != string(first.Output) {
		t.Fatal("source read replay changed receipt", second, err)
	}
	assertObservationKinds(t, s, read.Run, map[string]int{"opened": 1})
}

func recordOpenedFixture(t *testing.T, s *Store, project string, call ToolCall) {
	t.Helper()
	read, err := s.readProjectSource(t.Context(), project, call.Source, call.Offset, call.Limit)
	if err != nil {
		t.Fatal(err)
	}
	binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
	read.Observation = newRetrievalObservation(call.Run, call.Invocation, binding, retrievalOpened).Reference
	raw, err := encodeProjectSourceRead(read)
	if err != nil {
		t.Fatal(err)
	}
	result := ToolResult{Run: call.Run, Invocation: call.Invocation, Call: call.ID, Status: ToolSucceeded, Output: raw}
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return recordOpenedRetrievalTx(t.Context(), tx, call, result) }); err != nil {
		t.Fatal(err)
	}
}

func TestLearningUseReportsAndOutcomeLinksOnlyOwnerReceipts(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "cancelled upstream; no causal claim"}
	var included, opened string
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		source := indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "use-source", Kind: "knowledge", Lineage: "use-source", Revision: sha256.Sum256([]byte("use-r1")), Title: "use", Projection: []byte("echo-canary"), ProjectReadable: true, Available: true})
		read, err := s.readProjectSource(t.Context(), m.Admission.Lane.Room.Project, source.Source, 0, len("echo-canary"))
		if err != nil {
			t.Fatal(err)
		}
		binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
		observation := newRetrievalObservation(m.ID, "use-invocation", binding, retrievalIncluded)
		included = observation.Reference
		openedObservation := newRetrievalObservation(m.ID, "opened-use-invocation", binding, retrievalOpened)
		opened = openedObservation.Reference
		if err = s.transaction(t.Context(), func(tx *sql.Tx) error {
			if insertErr := insertRetrievalObservationTx(t.Context(), tx, m.ID, observation); insertErr != nil {
				return insertErr
			}
			return insertRetrievalObservationTx(t.Context(), tx, m.ID, openedObservation)
		}); err != nil {
			t.Fatal(err)
		}
		output.LearningUseRefs = []string{included, opened, "unknown-owner-receipt"}
	}, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || submission.LearningUseCount != 2 || submission.LearningDiagnosticCount != 1 {
		t.Fatal("valid/unknown use refs were not separated", submission, err)
	}
	assertObservationKinds(t, s, m.ID, map[string]int{"included": 1, "opened": 1, "reported_used": 2, "outcome_linked": 2})
	var linkedRaw []byte
	if err = s.db.QueryRow(`SELECT receipt FROM studio_retrieval_observations WHERE run_id=? AND event_kind='outcome_linked'`, m.ID).Scan(&linkedRaw); err != nil || strings.Contains(string(linkedRaw), `"success"`) {
		t.Fatal("outcome link asserted success", err, string(linkedRaw))
	}
	before := observationCount(t, s, m.ID)
	if replay, replayErr := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease); replayErr != nil || replay != submission || observationCount(t, s, m.ID) != before {
		t.Fatal("submission replay duplicated observation credit", replay, replayErr)
	}

	echo := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "model echoed " + included}
	echoStore, echoWorktree, echoManifest, echoResult, echoLease := submissionResultSourceWithOutput(t, nil, echo)
	if _, err = echoStore.SealImplementationSubmission(t.Context(), echoManifest, echoWorktree, echoResult, "implement", echoLease); err != nil {
		t.Fatal(err)
	}
	assertObservationKinds(t, echoStore, echoManifest.ID, map[string]int{})
}

func TestOutcomeLinksIncludedSourceWithoutUseReport(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "included but unused"}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		source := indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "unused-source", Kind: "knowledge", Lineage: "unused", Revision: sha256.Sum256([]byte("unused-r1")), Title: "unused", Projection: []byte("unused source"), ProjectReadable: true, Available: true})
		read, err := s.readProjectSource(t.Context(), m.Admission.Lane.Room.Project, source.Source, 0, len("unused source"))
		if err != nil {
			t.Fatal(err)
		}
		binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
		included := newRetrievalObservation(m.ID, "unused-invocation", binding, retrievalIncluded)
		if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return insertRetrievalObservationTx(t.Context(), tx, m.ID, included) }); err != nil {
			t.Fatal(err)
		}
	}, output)
	if _, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease); err != nil {
		t.Fatal(err)
	}
	assertObservationKinds(t, s, m.ID, map[string]int{"included": 1, "outcome_linked": 1})
}

func TestSelectedAndIncludedObservationsShareOwnerTransactions(t *testing.T) {
	selectedStore, selectedCommand, selectedPort := productionRouteSetup(t, false, "selected crash")
	indexProjectSource(t, selectedStore, ProjectSourceCommand{Project: selectedCommand.Lane.Room.Project, Command: "selected-crash-source", Kind: "knowledge", Lineage: "selected-crash", Revision: sha256.Sum256([]byte("selected-crash-r1")), Title: "selected crash", Projection: []byte("selected crash"), ProjectReadable: true, Available: true})
	selectedRequest, _ := composeRetrievalFixture(t, selectedStore, selectedCommand, selectedPort, "selected crash")
	if _, err := selectedStore.db.Exec(`CREATE TRIGGER reject_selected BEFORE INSERT ON studio_retrieval_observations WHEN NEW.event_kind='selected' BEGIN SELECT RAISE(ABORT,'reject selected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := selectedStore.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: selectedCommand.Lane, Run: selectedCommand.Run, Checkpoint: "checkpoint", RemainingWork: "selected crash", Request: selectedRequest}); err == nil {
		t.Fatal("prepared ContextView survived without selected observation")
	}
	var views int
	if err := selectedStore.db.QueryRow(`SELECT count(*) FROM studio_context_views WHERE run_id=?`, selectedCommand.Run).Scan(&views); err != nil || views != 0 {
		t.Fatal("ContextView escaped rejected selected receipt", views, err)
	}

	fixture := composedRetrievalContextFixture(t)
	if _, err := fixture.store.db.Exec(`CREATE TRIGGER reject_included BEFORE INSERT ON studio_retrieval_observations WHEN NEW.event_kind='included' BEGIN SELECT RAISE(ABORT,'reject included'); END`); err != nil {
		t.Fatal(err)
	}
	wire, err := EncodeCodexInvocation(fixture.command.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = fixture.store.beginOAuthDispatch(t.Context(), fixture.command, wire); err == nil {
		t.Fatal("intent survived without included observation")
	}
	var intents int
	if err = fixture.store.db.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?`, fixture.command.Run).Scan(&intents); err != nil || intents != 0 {
		t.Fatal("intent escaped rejected included receipt", intents, err)
	}
}

func TestOpenedObservationSharesToolSettlementTransaction(t *testing.T) {
	s, command := sourceReadObservationFixture(t)
	search := command
	search.ID, search.Invocation, search.Tool, search.Source, search.Query, search.Limit = "explicit-search", "explicit-search-invocation", "context.search", "", "opened", MaxProjectSourceHits
	searchResult, err := s.DispatchTool(t.Context(), search)
	if err != nil || searchResult.Status != ToolSucceeded {
		t.Fatal("explicit search failed before open", searchResult, err)
	}
	if _, err = s.db.Exec(`CREATE TRIGGER reject_opened BEFORE INSERT ON studio_retrieval_observations WHEN NEW.event_kind='opened' BEGIN SELECT RAISE(ABORT,'reject opened'); END`); err != nil {
		t.Fatal(err)
	}
	result, err := s.DispatchTool(t.Context(), command)
	if err == nil || result.Status != ToolEffectUnknown {
		t.Fatal("successful read escaped without opened observation", result, err)
	}
	var stored []byte
	if err = s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, command.Run, command.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var durable ToolResult
	if json.Unmarshal(stored, &durable) != nil || durable.Status == ToolSucceeded {
		t.Fatal("successful durable read remained after opened rollback", durable)
	}
}

func TestReportedObservationSharesSubmissionTransaction(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "reported crash"}
	reportStore, reportWorktree, reportManifest, reportResult, reportLease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		source := indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "reported-crash-source", Kind: "knowledge", Lineage: "reported-crash", Revision: sha256.Sum256([]byte("reported-crash-r1")), Title: "reported crash", Projection: []byte("reported crash"), ProjectReadable: true, Available: true})
		read, readErr := s.readProjectSource(t.Context(), m.Admission.Lane.Room.Project, source.Source, 0, len("reported crash"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
		included := newRetrievalObservation(m.ID, "reported-crash-invocation", binding, retrievalIncluded)
		if transactionErr := s.transaction(t.Context(), func(tx *sql.Tx) error { return insertRetrievalObservationTx(t.Context(), tx, m.ID, included) }); transactionErr != nil {
			t.Fatal(transactionErr)
		}
		output.LearningUseRefs = []string{included.Reference}
		if _, triggerErr := s.db.Exec(`CREATE TRIGGER reject_reported BEFORE INSERT ON studio_retrieval_observations WHEN NEW.event_kind='reported_used' BEGIN SELECT RAISE(ABORT,'reject reported'); END`); triggerErr != nil {
			t.Fatal(triggerErr)
		}
	}, output)
	if _, err := reportStore.SealImplementationSubmission(t.Context(), reportManifest, reportWorktree, reportResult, "implement", reportLease); err == nil {
		t.Fatal("sealed submission survived without reported_used observation")
	}
	var submissions, reports int
	if err := reportStore.db.QueryRow(`SELECT count(*) FROM studio_implementation_submissions WHERE source_agent_run=?`, reportManifest.ID).Scan(&submissions); err != nil {
		t.Fatal(err)
	}
	if err := reportStore.db.QueryRow(`SELECT count(*) FROM studio_learning_use_reports WHERE source_agent_run=?`, reportManifest.ID).Scan(&reports); err != nil || submissions != 0 || reports != 0 {
		t.Fatal("submission/use sidecar escaped rejected report observation", submissions, reports, err)
	}
}

func sourceReadObservationFixture(t *testing.T) (*Store, ToolCall) {
	t.Helper()
	_, s := openJournal(t, t.TempDir()+"/opened.sqlite")
	source := indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "opened-source", Kind: "knowledge", Lineage: "opened", Revision: sha256.Sum256([]byte("opened-r1")), Title: "opened", Projection: []byte("opened body"), ProjectReadable: true, Available: true})
	m := admitSourceTools(t, s, "p", []string{"context.search", "source.read"})
	return s, ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "opened-invocation", ID: "opened-read", Tool: "source.read", Source: source.Source, Limit: len("opened")}
}

func assertObservationKinds(t *testing.T, s *Store, run AgentRunID, want map[string]int) {
	t.Helper()
	rows, err := s.db.Query(`SELECT event_kind,count(*) FROM studio_retrieval_observations WHERE run_id=? GROUP BY event_kind`, run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]int{}
	for rows.Next() {
		var kind string
		var count int
		if err = rows.Scan(&kind, &count); err != nil {
			t.Fatal(err)
		}
		got[kind] = count
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("observation kinds: got %v want %v", got, want)
	}
	for kind, count := range want {
		if got[kind] != count {
			t.Fatalf("observation %s: got %d want %d (all %v)", kind, got[kind], count, got)
		}
	}
}

func observationCount(t *testing.T, s *Store, run AgentRunID) int {
	t.Helper()
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_retrieval_observations WHERE run_id=?`, run).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
