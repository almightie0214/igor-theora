package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestContextPagingInvocationProjectsPrivateFromRetainedPublicHistory(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "paging-private.sqlite"))
	selection, _ := selectionFixture(t, store, true)
	manifest, err := store.Manifest(t.Context(), selection.Lane, selection.Run)
	if err != nil {
		t.Fatal(err)
	}
	request := contextInvocationFixture(t, store, selection, "old")
	request.Content = []InvocationContent{
		{ID: "old", Kind: "text", Role: "assistant", Text: strings.Repeat("old", 1000)},
		{ID: "new", Kind: "text", Role: "assistant", Text: "new"},
	}
	request.Private = []InvocationPrivateRef{{Scope: request.Scope, Reference: "retired/item/0/private"}}
	portable := cloneInvocationRequest(request)
	portable.Private = nil
	wire, err := EncodeCodexInvocation(portable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var catalog CatalogObservation
	if err = store.readObservation(t.Context(), "catalog", request.RouteRevision, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Revision = "paging-private-catalog"
	high := int64(estimateCodexInput(portable, wire))
	catalog.Models[0].Context.AutoCompact = &high
	catalog.Models[0].Context.AutoCompactUnit = "tokens"
	catalog.Models[0].Context.AutoCompactInclusion = contextPagingFinalEnvelope
	if err = store.recordCatalog(t.Context(), catalog); err != nil {
		t.Fatal(err)
	}
	request.RouteRevision = catalog.Revision
	portable.RouteRevision = catalog.Revision
	wire, err = EncodeCodexInvocation(portable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	work := newInitialActiveWork()
	head := ContextView{Run: manifest.ID, ManifestDigest: manifest.Digest, Checkpoint: "checkpoint", RemainingWork: "work", State: "parked", Reason: string(ContextCapacityExceeded), Invocation: &request, CommonDigest: &wire.CommonDigest, EnvelopeDigest: wire.WireDigest, Observation: ContextObservation{EnvelopeBytes: len(wire.Body), EstimatedInputTokens: estimateCodexInput(portable, wire)}, ActiveWork: &work}
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &head); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?)`, manifest.ID, head.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	paged, err := store.PageContext(t.Context(), selection.Lane, selection.Run)
	if err != nil || paged.State != "ready" || paged.PagingGeneration != 1 || len(paged.Invocation.Private) != 0 || len(paged.Invocation.Content) != 2 || archiveProjectionItem(*paged.Invocation) == nil {
		t.Fatalf("portable paging: state=%s generation=%d private=%d content=%d err=%v", paged.State, paged.PagingGeneration, len(paged.Invocation.Private), len(paged.Invocation.Content), err)
	}
}

func TestContextPagingInvocationRejectsStaleResponseBeforeConsumption(t *testing.T) {
	store, command, _ := productionRouteFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(store, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	out, err := executor.Dispatch(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	advancePagingTestHead(t, store, command.Lane, command.Run, command.ContextView)
	loop := LoopCommand{Lane: command.Lane, Run: command.Run}
	if _, err = store.consumeInvocationResponse(t.Context(), loop, command.Request, out.Dispatch); !errors.Is(err, ErrConflict) {
		t.Fatal("stale response consumed", err)
	}
	if saved, readErr := store.DispatchEvidence(t.Context(), command.Lane, command.Run, out.Dispatch); readErr != nil || saved.Dispatch != out.Dispatch {
		t.Fatal("stale response evidence lost", readErr)
	}
}

func TestContextPagingInvocationRejectsStaleToolBeforeConsumption(t *testing.T) {
	store, command, _ := productionRouteFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, nativeCallStream("workspace_read", "stale-call", `{"path":"x"}`))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(store, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	out, err := executor.Dispatch(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	advancePagingTestHead(t, store, command.Lane, command.Run, command.ContextView)
	loop := LoopCommand{Lane: command.Lane, Run: command.Run}
	if _, err = store.consumeInvocationResponse(t.Context(), loop, command.Request, out.Dispatch); !errors.Is(err, ErrConflict) {
		t.Fatal("stale Tool response consumed", err)
	}
	var calls int
	if err = store.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, command.Run).Scan(&calls); err != nil || calls != 0 {
		t.Fatal("stale Tool response executed", calls, err)
	}
}

func TestContextPagingInvocationReplaysResponseAfterContextUpdate(t *testing.T) {
	store, command, _ := productionRouteFixture(t)
	update := emptyActiveWorkUpdate(initialActiveWorkRevision)
	update.Decisions = []ActiveWorkChange{{Operation: "add", ID: "choice", Value: "accepted"}}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, nativeCallStream("context_update", "state-update", string(raw)))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(store, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	out, err := executor.Dispatch(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Lane: command.Lane, Run: command.Run}
	first, err := store.consumeInvocationResponse(t.Context(), loop, command.Request, out.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := store.consumeInvocationResponse(t.Context(), loop, command.Request, out.Dispatch)
	if err != nil || !reflect.DeepEqual(first.Content, replayed.Content) {
		t.Fatal("exact response replay was stranded after context.update", err)
	}
}

func advancePagingTestHead(t *testing.T, store *Store, lane LaneRef, run AgentRunID, view string) {
	t.Helper()
	if err := store.transaction(t.Context(), func(tx *sql.Tx) error {
		head, err := loadContextView(t.Context(), tx, run, view)
		if err != nil {
			return err
		}
		next := head
		next.ID, next.Previous = "", head.ID
		if err = saveContextView(t.Context(), tx, &next); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, next.ID, run)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestContextPagingInvocationPagesFollowUpAndReselects(t *testing.T) {
	store, command, port := productionRouteSetup(t, false)
	loop := LoopCommand{Lane: command.Lane, Run: command.Run, Progress: ProgressPolicy{Revision: "paging-follow-up", WindowSteps: 10}, CodexComposition: true}
	_, fresh, err := store.beginLoop(t.Context(), loop)
	if err != nil || !fresh {
		t.Fatal("begin loop", fresh, err)
	}
	first := fmt.Sprintf("%s-inv-1", command.Run)
	selected, _, err := store.SelectCall(t.Context(), SelectionCommand{Lane: command.Lane, Run: command.Run, Invocation: first, Dispatch: first + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	request, err := store.ComposeCodexRequest(t.Context(), command.Lane, command.Run, selected, CodexRequestInput{Content: []InvocationContent{
		{ID: "old", Kind: "text", Role: "assistant", Text: strings.Repeat("retire me ", 1000)},
		{ID: "newest", Kind: "text", Role: "assistant", Text: "keep me"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := store.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: command.Lane, Run: command.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: request})
	if err != nil || view.State != "ready" {
		t.Fatal("initial view", view.State, err)
	}
	loop, err = store.bindCodexLoop(t.Context(), loop, view)
	if err != nil {
		t.Fatal(err)
	}
	high := int64(view.Observation.EstimatedInputTokens + 1)
	window := int64(11200)
	recordPagingTestCatalog(t, store, request.RouteRevision, "follow-up-paging-catalog", high, window)
	httpExecutor := newTestCodexExecutor(store, fixtureCallObserver{})
	agent := NewAgentExecutor(store, port)
	composer := codexCallComposer{agent: agent, http: httpExecutor, command: loop, view: view, selected: selected}
	next := cloneInvocationRequest(*view.Invocation)
	next.ID = fmt.Sprintf("%s-inv-2", command.Run)
	logicalInvocation := next.ID
	next.Content = append(next.Content, InvocationContent{ID: "follow-up", Kind: "text", Role: "user", Text: strings.Repeat("continue ", 20)})
	if err = composer.prepareNewCall(t.Context(), &next, true); err != nil {
		t.Fatal("follow-up auto paging", err)
	}
	if composer.view.State != "ready" || composer.view.PagingGeneration != 1 || !reflect.DeepEqual(next, *composer.view.Invocation) {
		t.Fatalf("follow-up result: state=%s generation=%d route=%s estimate=%d high=%d", composer.view.State, composer.view.PagingGeneration, next.RouteRevision, composer.view.Observation.EstimatedInputTokens, high)
	}
	assertPagingNoSendEvidence(t, store, command.Lane, command.Run, logicalInvocation+"-http")
	assertFreshSelectionIdentity(t, logicalInvocation, next.ID)
	var attempts int
	if err = store.db.QueryRow(`SELECT count(*) FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? AND invocation=?`, command.Run, logicalInvocation).Scan(&attempts); err != nil || attempts != 2 {
		t.Fatal("paged follow-up did not use a fresh selection", attempts, err)
	}
}

func assertFreshSelectionIdentity(t *testing.T, logical, reserved string) {
	t.Helper()
	if reserved == logical {
		t.Fatal("fresh selection reused the settled no-send Flow identity")
	}
}

func TestContextPagingInvocationPagesInitialPreparation(t *testing.T) {
	store, command, port := productionRouteSetup(t, false)
	loop, request, wire := initialPagingTestRequest(t, store, command, port)
	invocation := request.ID
	estimate := estimateCodexInput(request, wire)
	usable := int64(estimate - 100)
	window := pagingTestWindow(t, usable)
	high := usable - 1
	recordPagingTestCatalog(t, store, request.RouteRevision, "initial-paging-catalog", high, window)
	request.RouteRevision = "initial-paging-catalog"
	view, err := store.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: command.Lane, Run: command.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: request})
	if err != nil || view.State != "parked" || view.Reason != string(ContextCapacityExceeded) {
		t.Fatal("oversized initial view did not park", view.State, view.Reason, err)
	}
	httpExecutor := newTestCodexExecutor(store, fixtureCallObserver{})
	agent := NewAgentExecutor(store, port)
	paged, err := agent.pageCodexPreparation(t.Context(), loop, httpExecutor)
	if err != nil || paged.State != "ready" || paged.PagingGeneration != 1 || paged.Rejected != nil {
		t.Fatalf("initial auto paging: state=%s generation=%d rejected=%v err=%v", paged.State, paged.PagingGeneration, paged.Rejected != nil, err)
	}
	assertPagingNoSendEvidence(t, store, command.Lane, command.Run, invocation+"-http")
	composer := codexCallComposer{agent: agent, http: httpExecutor, command: loop, view: paged}
	next := cloneInvocationRequest(*paged.Invocation)
	if err = composer.prepareNewCall(t.Context(), &next, true); err != nil {
		t.Fatal("initial paged request reselection", err)
	}
	var attempts int
	if err = store.db.QueryRow(`SELECT count(*) FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? AND invocation=?`, command.Run, invocation).Scan(&attempts); err != nil || attempts != 2 {
		t.Fatal("initial paging did not use a fresh selection", attempts, err)
	}
}

func assertPagingNoSendEvidence(t *testing.T, store *Store, lane LaneRef, run AgentRunID, dispatch string) {
	t.Helper()
	evidence, err := store.CallOperationEvidence(t.Context(), lane, run, dispatch)
	if err != nil || evidence.Outcome != "not_dispatched" || evidence.Intent || evidence.Response || evidence.Reference == "" {
		t.Fatal("paging lost durable no-send evidence", evidence.Outcome, err)
	}
}

func TestContextPagingInvocationNonReadyPreparationReturnsWait(t *testing.T) {
	agent := new(AgentExecutor)
	result, err := agent.finishCodexPreparationResult(t.Context(), LoopCommand{}, nil, LoopResult{}, ContextView{ID: "parked-view", State: "parked", Reason: string(EffectUnknown)}, true, nil, 0)
	if err == nil || result.ContextView != "parked-view" || !slices.Contains(toolWaitReasons(err), string(EffectUnknown)) {
		t.Fatal("non-ready paged preparation escaped as success", result, err)
	}
}

func initialPagingTestRequest(t *testing.T, store *Store, command CodexDispatchCommand, port ExecutionAuthority) (LoopCommand, InvocationRequest, EncodedInvocation) {
	t.Helper()
	loop := LoopCommand{Lane: command.Lane, Run: command.Run, Progress: ProgressPolicy{Revision: "paging-initial", WindowSteps: 10}, CodexComposition: true}
	if _, fresh, err := store.beginLoop(t.Context(), loop); err != nil || !fresh {
		t.Fatal("begin loop", fresh, err)
	}
	invocation := fmt.Sprintf("%s-inv-1", command.Run)
	selected, _, err := store.SelectCall(t.Context(), SelectionCommand{Lane: command.Lane, Run: command.Run, Invocation: invocation, Dispatch: invocation + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	request, err := store.ComposeCodexRequest(t.Context(), command.Lane, command.Run, selected, CodexRequestInput{Content: []InvocationContent{
		{ID: "old", Kind: "text", Role: "assistant", Text: strings.Repeat("retire initial ", 1000)},
		{ID: "newest", Kind: "text", Role: "assistant", Text: "keep initial"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return loop, request, wire
}

func recordPagingTestCatalog(t *testing.T, store *Store, current, revision string, high, window int64) {
	t.Helper()
	var catalog CatalogObservation
	if err := store.readObservation(t.Context(), "catalog", current, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Revision = revision
	catalog.Models[0].Context.Window = &window
	catalog.Models[0].Context.MaxWindow = nil
	catalog.Models[0].Context.AutoCompact = &high
	catalog.Models[0].Context.AutoCompactUnit = "tokens"
	catalog.Models[0].Context.AutoCompactInclusion = contextPagingFinalEnvelope
	if err := store.recordCatalog(t.Context(), catalog); err != nil {
		t.Fatal(err)
	}
}

func pagingTestWindow(t *testing.T, usable int64) int64 {
	t.Helper()
	for window := usable * 8 / 7; ; window++ {
		got, _, err := codexUsableContext(window)
		if err != nil {
			t.Fatal(err)
		}
		if got >= usable {
			return window
		}
	}
}

func TestContextPagingInvocationRejectsFinalizationAfterHeadChange(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "submission-fence.sqlite"))
	admission := manifestFixture(t, store)
	admission.Crew = fixTestCrew(t, admission.Crew, "implementer")
	request := admission.Origin.WorkExecution
	worktreeCommand, lease := worktreeFixture(t)
	worktreeCommand.Origin = WorktreeOrigin{Project: request.Project, Goal: request.Goal, Task: request.Task, WorkUnit: request.WorkUnit, RunID: request.RunID, Epoch: request.Epoch, ClaimToken: request.ClaimToken}
	worktree, err := AllocateWorktree(t.Context(), worktreeCommand, lease)
	if err != nil {
		t.Fatal(err)
	}
	admission.Execution.Workspace = worktree.Path
	manifest, err := admitSessionFixture(store, t.Context(), admission)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := store.beginLoop(t.Context(), LoopCommand{Run: manifest.ID, Lane: admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	invocation := codecRequest()
	invocation.Scope.Principal = "principal"
	wire, err := EncodeCodexInvocation(invocation, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	work := newInitialActiveWork()
	view := ContextView{Run: manifest.ID, ManifestDigest: manifest.Digest, Checkpoint: "checkpoint", RemainingWork: "work", State: "ready", Resumable: true, Invocation: &invocation, CommonDigest: &wire.CommonDigest, EnvelopeDigest: wire.WireDigest, Observation: ContextObservation{EnvelopeBytes: len(wire.Body)}, ActiveWork: &work}
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &view); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?)`, manifest.ID, view.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = manifest.ID, manifest.Digest, "submitted"
	result.Output = &LoopOutput{Contract: "implementation_result", Summary: "stale submission"}
	result.ContextBinding = contextBinding(view)
	if err = store.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	if err = store.transaction(t.Context(), func(tx *sql.Tx) error {
		next := view
		next.ID, next.Previous = "", view.ID
		if err := saveContextView(t.Context(), tx, &next); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, next.ID, manifest.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.SealImplementationSubmission(t.Context(), manifest, worktree, result, "implement", lease); !errors.Is(err, ErrConflict) {
		t.Fatal("stale terminal submission sealed", err)
	}
}
