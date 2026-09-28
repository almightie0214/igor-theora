package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestExecutionProjectionReconnect(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish", Bundle: harnessBundle()})
	seed := crewRuntimeFixture(t)
	seed.Routes = nil
	config := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", seed)
	request := ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 1}
	first := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	if first.Flow.Status != "ok" || first.Crew.Data.Revision != config.Revision || first.Studio.Status != "ok" || first.Maestro.Status != "unavailable" {
		t.Fatal(first)
	}
	request.Cursor = &first.Cursor
	next := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	if len(next.Flow.Data.Events) != 0 || next.Flow.Changed || next.Crew.Changed {
		t.Fatal("reconnect did not reconcile", next)
	}
	// A new authenticated session consumes the same durable owner cursor.
	reopened, bearer, err := rt.newLocalAPI(api.config, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	again := localResult[ExecutionProjection](t, reopened, bearer, "/api/execution/query", request)
	if again.Flow.Revision != next.Flow.Revision || again.Cursor.Flow != next.Cursor.Flow {
		t.Fatal("session-dependent cursor", again)
	}
	request.Cursor.Goal = "other"
	if w := localRequest(t, api, token, "/api/execution/query", request); w.Code != 400 {
		t.Fatal("foreign cursor", w.Code)
	}
}

func TestExecutionProjectionPartialFailureAndMaestro(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish", Bundle: harnessBundle()})
	available := true
	cfg := api.config
	cfg.MaestroQuery = func(_ context.Context, p flow.ProjectKey) ([]MaestroObservation, error) {
		if p != "project" {
			t.Fatal("wrong Maestro Project")
		}
		if !available {
			return nil, errors.New("private/path secret-detail")
		}
		return []MaestroObservation{{Identity: "incident", State: "open"}}, nil
	}
	connected, bearer, err := rt.newLocalAPI(cfg, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer connected.Close()
	request := ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 10}
	first := localResult[ExecutionProjection](t, connected, bearer, "/api/execution/query", request)
	if first.Maestro.Status != "ok" || len(*first.Maestro.Data) != 1 {
		t.Fatal("peer disconnected by config copy", first)
	}
	assertMaestroBriefingSource(t, first, "ok")
	available = false
	rt.root.flow.Shutdown()
	request.Cursor = &first.Cursor
	failed := localResult[ExecutionProjection](t, connected, bearer, "/api/execution/query", request)
	if failed.Flow.Status != "query_failed" || !failed.Flow.Stale || !failed.Flow.Retryable || failed.Flow.Data != nil {
		t.Fatal(failed.Flow)
	}
	if failed.Maestro.Status != "query_failed" || !failed.Maestro.Stale || strings.Contains(failed.Maestro.Error, "private") {
		t.Fatal(failed.Maestro)
	}
	if failed.Studio.Status != "ok" || failed.Cursor.Flow != first.Cursor.Flow {
		t.Fatal("partial failure lost cursor", failed)
	}
}

func assertMaestroBriefingSource(t *testing.T, projection ExecutionProjection, status string) {
	t.Helper()
	if len(projection.Briefings) == 0 {
		t.Fatal("briefing missing")
	}
	for _, source := range projection.Briefings[0].Sources {
		if source.Owner == "maestro" {
			if source.Status != status || source.ObservedAt.IsZero() || status == "ok" && source.Revision == ([32]byte{}) {
				t.Fatal(source)
			}
			return
		}
	}
	t.Fatal("Maestro source missing", projection.Briefings[0].Sources)
}

func TestExecutionProjectionComposesBoundedOwnerBriefing(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "briefing-claim")
	manifest := admitDetailFixture(t, rt, run)
	foreign := admitForeignLane(t, rt, manifest)
	assertWorkerOwnerBriefing(t, rt.agents, run, manifest)
	settleBriefingStop(t, rt, run)
	page := localResult[ExecutionProjection](t, api, token, "/api/execution/query", ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 100})
	brief := findRunBriefing(t, page, run.Task, run.RunID)
	assertComposedBriefing(t, brief, run, manifest, foreign)
	assertBriefingReopen(t, api, rt, brief, run)
}

func admitForeignLane(t *testing.T, rt *bridgeRuntime, source studio.RunManifest) studio.RunManifest {
	t.Helper()
	material, err := studio.CaptureCrewMaterial(source.Admission.Crew, source.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	lane, err := rt.agents.store.CreateLane(t.Context(), source.Admission.Lane.Room, source.Admission.Lane.Agent, source.Admission.Lane.RoleRevision, "foreign-private-lane")
	if err != nil {
		t.Fatal(err)
	}
	request := *source.Admission.Origin.NodeRun
	request.RunID = "foreign-private-review"
	foreign, err := rt.agents.store.Admit(t.Context(), studio.AdmissionCommand{Lane: lane, Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &request}, Crew: material, Execution: source.Admission.Execution, ContextView: source.Admission.ContextView, Budget: source.Admission.Budget})
	if err != nil {
		t.Fatal(err)
	}
	return foreign
}

func settleBriefingStop(t *testing.T, rt *bridgeRuntime, run flow.ExecutionRequest) {
	t.Helper()
	stop := &flow.WorkStop{Reason: "input unavailable", Completed: []string{"inspected current source"}, Remaining: []string{"apply verified change"}, Evidence: []string{"source:input"}, ResumeCondition: "input receipt changes", NextAction: "supply the input"}
	result := agentResultCommand(run)
	result.CommandID, result.ResultID = "briefing-stop", "briefing-stop"
	result.Class, result.Reason, result.EffectState, result.Outputs, result.Stop = "parked", "work_blocked", "settled", nil, stop
	result.Checkpoint, result.RemainingWork = []byte("private checkpoint"), stop.Remaining[0]
	if _, err := rt.root.flow.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
}

func findRunBriefing(t *testing.T, page ExecutionProjection, task flow.TaskID, run string) ExecutionBriefing {
	t.Helper()
	for _, candidate := range page.Briefings {
		if candidate.Task == task && candidate.Run == run {
			return candidate
		}
	}
	t.Fatal("briefing missing", page.Briefings)
	return ExecutionBriefing{}
}

func assertComposedBriefing(t *testing.T, brief ExecutionBriefing, run flow.ExecutionRequest, manifest, foreign studio.RunManifest) {
	t.Helper()
	assertBriefingIdentityAndProgress(t, brief, run, manifest, foreign)
	assertBriefingAuthorityAndRedaction(t, brief, run, manifest)
}

func assertBriefingIdentityAndProgress(t *testing.T, brief ExecutionBriefing, run flow.ExecutionRequest, manifest, foreign studio.RunManifest) {
	t.Helper()
	if brief.AgentRun != manifest.ID || brief.AgentRun == foreign.ID || brief.State != flow.TaskParked {
		t.Fatal("owner identities not fenced", brief)
	}
	if len(brief.Progress.ModelClaims) != 1 || len(brief.Progress.Remaining) != 1 || brief.Progress.Checkpoint == nil || len(brief.Interruptions) == 0 {
		t.Fatal("progress briefing incomplete", brief)
	}
	if brief.Work.Goal == "" || brief.Work.Task == "" || len(brief.Work.Completion) == 0 || brief.Workspace == nil || brief.Budget != nil {
		t.Fatal("owner evidence incomplete", brief)
	}
}

func assertBriefingAuthorityAndRedaction(t *testing.T, brief ExecutionBriefing, run flow.ExecutionRequest, manifest studio.RunManifest) {
	t.Helper()
	if brief.Interruptions[0].Run != run.RunID || brief.Interruptions[0].Reported == nil || brief.Recovery.Linked || brief.Revalidation.ExecutionAuthority {
		t.Fatal("interruption/recovery authority mixed", brief)
	}
	raw, _ := json.Marshal(brief)
	for _, secret := range []string{run.ClaimToken, "private checkpoint", manifest.Admission.Execution.Workspace} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("briefing leaked owner-private data", secret)
		}
	}
}

func assertWorkerOwnerBriefing(t *testing.T, runtime *agentRuntime, run flow.ExecutionRequest, manifest studio.RunManifest) {
	t.Helper()
	raw, err := runtime.ownerBriefing(t.Context(), run, manifest)
	if err != nil {
		t.Fatal(err)
	}
	var envelope studio.OwnerBriefingEnvelope
	if json.Unmarshal(raw, &envelope) != nil || envelope.NodeRun != run.RunID || envelope.AgentRun != manifest.ID || envelope.ExecutionAuthority || !strings.Contains(string(envelope.Evidence), `"Run":"`+run.RunID+`"`) {
		t.Fatal("worker briefing missing or unfenced", string(raw))
	}
	var briefing ExecutionBriefing
	if json.Unmarshal(envelope.Evidence, &briefing) != nil || briefing.Control == nil || briefing.Control.Target.Goal != run.Goal || briefing.Control.Target.Task != run.Task {
		t.Fatal("worker briefing missing scoped control context", string(envelope.Evidence))
	}
}

func assertBriefingReopen(t *testing.T, api *LocalAPI, rt *bridgeRuntime, before ExecutionBriefing, run flow.ExecutionRequest) {
	t.Helper()
	apiConfig, origin, dataDir := api.config, api.session.origin, filepath.Dir(rt.lease.file.Name())
	api.Close()
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRuntime(t.Context(), resolvedTestConfig(t, dataDir))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopenedAPI, bearer, err := reopened.newLocalAPI(apiConfig, origin)
	if err != nil {
		t.Fatal(err)
	}
	defer reopenedAPI.Close()
	after := localResult[ExecutionProjection](t, reopenedAPI, bearer, "/api/execution/query", ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 100})
	restored := findRunBriefing(t, after, run.Task, run.RunID)
	if restored.AgentRun != before.AgentRun || !reflect.DeepEqual(restored.Work, before.Work) || !reflect.DeepEqual(restored.Progress, before.Progress) || !reflect.DeepEqual(restored.Interruptions, before.Interruptions) {
		t.Fatal("process reopen changed briefing evidence", restored, before)
	}
}

func TestExecutionBriefingRevisionsChangeWithoutGrantingAuthority(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	bundle := harnessBundle()
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish-one", Bundle: bundle})
	config := crewRuntimeFixture(t)
	config.Routes = nil
	firstCrew := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", config)
	request := ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 100}
	first := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)

	bundle.Graph.Revision++
	for i := range bundle.Tasks {
		bundle.Tasks[i].Graph.Revision.Revision++
	}
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish-two", ExpectedCurrentRevision: 1, Bundle: bundle})
	config.Command = "configure-two"
	config.ExpectedRevision = firstCrew.Revision
	config.Contracts[0].Content = "changed role contract\n"
	config.Contracts[0].Digest = sha256.Sum256([]byte(config.Contracts[0].Content))
	secondCrew, err := rt.root.crew.Publish(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	request.Cursor = &first.Cursor
	second := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	if firstCrew.Digest == secondCrew.Digest || first.Flow.Revision == second.Flow.Revision || first.Crew.Revision == second.Crew.Revision {
		t.Fatal("owner revision change was hidden")
	}
	if len(second.Briefings) == 0 || second.Briefings[0].Revalidation.GraphRevision != 2 || second.Briefings[0].Revalidation.ExecutionAuthority {
		t.Fatal("stale briefing granted execution", second.Briefings)
	}
}

func TestExecutionBriefingKeepsParallelRunsSeparate(t *testing.T) {
	bundle := harnessBundle()
	task := bundle.Tasks[0]
	interruptions := make([]flow.ExecutionInterruption, 20)
	for i := range interruptions {
		interruptions[i] = flow.ExecutionInterruption{Cause: fmt.Sprintf("cause-%d", i), Title: "자원 대기"}
	}
	owner := flow.TaskExecutionBriefing{Task: task.ID, State: flow.TaskActive, CurrentRun: "r1", CurrentRuns: []string{"r1", "r2"}, RunInterruptions: map[string][]flow.ExecutionInterruption{"r1": interruptions}}
	f := flow.ExecutionQuery{Runtime: flow.RuntimeQuery{Snapshot: flow.DecisionSnapshot{Bundle: bundle}}, Tasks: map[flow.TaskID]flow.TaskExecutionBriefing{task.ID: owner}}
	wait := &studio.ExecutionWaitObservation{Cause: "execution_investigation_required", Title: "조사 필요", Owner: "studio", Wake: studio.ExecutionWake{Kind: "owner_evidence_changed"}}
	s := studio.ExecutionQuery{Runs: []studio.ExecutionRun{{ID: "a1", NodeRun: "r1", Goal: string(bundle.ID), Task: string(task.ID), Loop: &studio.ExecutionLoopObservation{Wait: wait}}, {ID: "a2", NodeRun: "r2", Goal: string(bundle.ID), Task: string(task.ID)}}}
	projection := ExecutionProjection{Flow: ProjectionPart[flow.ExecutionQuery]{Status: "ok", Data: &f}, Studio: ProjectionPart[studio.ExecutionQuery]{Status: "ok", Data: &s}, Maestro: ProjectionPart[[]MaestroObservation]{Status: "unavailable"}}
	briefings := composeExecutionBriefings(projection)
	first, second := briefingByRun(briefings, "r1"), briefingByRun(briefings, "r2")
	if first.AgentRun != "a1" || second.AgentRun != "a2" || len(first.Interruptions) != 16 || len(second.Interruptions) != 0 || first.EvidenceSummary.Interruptions != 21 || !first.EvidenceSummary.InterruptionsTruncated {
		t.Fatal("parallel runs were conflated", briefings)
	}
	for _, interruption := range first.Interruptions {
		if interruption.Run != "r1" || interruption.AgentRun != "" && interruption.AgentRun != "a1" {
			t.Fatal("interruption source identity lost", interruption)
		}
	}
}

func TestAccountBlockersDoNotClaimUncommittedFlowCancellation(t *testing.T) {
	brief := ExecutionBriefing{Task: "task", Run: "run"}
	studioQuery := studio.ExecutionQuery{Runs: []studio.ExecutionRun{{
		ID: "agent", NodeRun: "run", Goal: "goal", Task: "task",
		SelectionFailures: []studio.RunSelectionObservation{{AccountName: "account", AccountRef: "account-ref", Reason: "rate_limited"}},
	}}}
	part := ProjectionPart[studio.ExecutionQuery]{Status: "ok", Data: &studioQuery}
	addStudioRunBriefing(&brief, part, "goal")
	if len(brief.AccountBlockers) != 1 || slices.ContainsFunc(brief.Interruptions, func(item BriefingInterruption) bool { return item.Cause == "account_unavailable" }) {
		t.Fatal("Studio diagnostics claimed an uncommitted Flow cancellation", brief)
	}
}

func briefingByRun(briefings []ExecutionBriefing, run string) ExecutionBriefing {
	for _, briefing := range briefings {
		if briefing.Run == run {
			return briefing
		}
	}
	return ExecutionBriefing{}
}

func TestBriefingRetainsStaleOwnerAndBoundsEvidence(t *testing.T) {
	previous := [32]byte{1, 2, 3}
	part := projectionPart(crew.ConfigRevision{}, errors.New("private failure"), [32]byte{}, previous)
	source := briefingSource("crew", part)
	if !source.Stale || !source.Retryable || source.Revision != previous || source.Status != "query_failed" {
		t.Fatal(source)
	}
	refs := make([]flow.ExecutionEvidenceReference, 20)
	operations := make([]flow.OperationProtection, 20)
	replaced := make([]string, 2000)
	for i := range replaced {
		replaced[i] = fmt.Sprintf("run-%04d", i)
	}
	history := flow.RunHistory{Run: "current", Node: "n", Inputs: refs, Artifacts: refs, Operations: operations, Lineage: flow.RunExecutionLineage{ReplacedRuns: replaced}, LineageDigest: [32]byte{4}, BriefingDigest: [32]byte{5}}
	task := flow.Task{ID: "task", Graph: flow.ExecutionGraph{Nodes: []flow.Node{{ID: "n", Outcomes: []string{"done"}}}}}
	brief := ExecutionBriefing{Run: history.Run}
	addFlowRunBriefing(&brief, task, history)
	assertBoundedBriefingEvidence(t, brief)
	raw, err := json.Marshal(brief)
	if err != nil || len(raw) >= studio.MaxOwnerBriefingBytes {
		t.Fatal("bounded briefing exceeded envelope", len(raw), err)
	}
}

func TestProjectionPartPreservesOwnerObservationTime(t *testing.T) {
	observed := time.Unix(123, 0).UTC()
	part := projectionPartAt(flow.ExecutionQuery{}, nil, [32]byte{1}, [32]byte{}, observed)
	if !part.ObservedAt.Equal(observed) {
		t.Fatal(part.ObservedAt)
	}
}

func TestAccountSelectionBlockersKeepEachAccountAndAction(t *testing.T) {
	got := accountSelectionBlockers([]studio.RunSelectionObservation{
		{AccountName: "shared", AccountRef: "account-a", Reason: "rate_limited"},
		{AccountName: "shared", AccountRef: "account-b", Reason: "settlement_confirmation_required"},
		{AccountName: "shared", AccountRef: "account-b", Reason: "settlement_confirmation_required"},
		{AccountName: "observed", AccountRef: "account-c", Reason: "quota_observation_required"},
	})
	want := []BriefingAccountBlocker{
		{Name: "shared", Reference: "account-a", Reason: "rate_limited", NextAction: "review_account_quota", Stage: "account_selection", Wake: flow.ExecutionWake{Kind: "operator_action", Condition: "account state is reviewed"}},
		{Name: "shared", Reference: "account-b", Reason: "settlement_confirmation_required", NextAction: "confirm_account_settlement", Stage: "account_selection", Wake: flow.ExecutionWake{Kind: "operator_action", Condition: "account state is reviewed"}},
		{Name: "observed", Reference: "account-c", Reason: "quota_observation_required", NextAction: "refresh_account_quota", Stage: "account_selection", Wake: flow.ExecutionWake{Kind: "operator_action", Condition: "account state is reviewed"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func assertBoundedBriefingEvidence(t *testing.T, brief ExecutionBriefing) {
	t.Helper()
	if len(brief.Work.Inputs) != 16 || len(brief.Progress.Verified) != 16 || len(brief.Effects) != 16 || len(brief.History.ReplacedRuns) != 16 {
		t.Fatal("bounded evidence size", brief)
	}
	if !brief.EvidenceSummary.InputsTruncated || !brief.EvidenceSummary.VerifiedTruncated || !brief.EvidenceSummary.EffectsTruncated || !brief.History.Truncated || brief.History.ReplacedTotal != 2000 {
		t.Fatal("truncation metadata missing", brief)
	}
}

func TestAgentBriefingUsesConnectedMaestroPeer(t *testing.T) {
	api, _, rt := localAPIFixture(t, false)
	query := func(context.Context, flow.ProjectKey) ([]MaestroObservation, error) {
		return []MaestroObservation{{Identity: "incident"}}, nil
	}
	rt.agents.setMaestroQuery(api.config.Project, query)
	rt.agents.setMaestroQuery(api.config.Project, func(context.Context, flow.ProjectKey) ([]MaestroObservation, error) {
		return []MaestroObservation{{Identity: "other-session"}}, nil
	})
	part := rt.agents.queryMaestro(t.Context(), api.config.Project, [32]byte{})
	if part.Status != "ok" || part.Data == nil || len(*part.Data) != 1 || (*part.Data)[0].Identity != "incident" || part.Revision == ([32]byte{}) {
		t.Fatal(part)
	}
	rt.agents.setMaestroQuery("other", func(context.Context, flow.ProjectKey) ([]MaestroObservation, error) {
		return []MaestroObservation{{Identity: "other-project"}}, nil
	})
	other := rt.agents.queryMaestro(t.Context(), "other", [32]byte{})
	if other.Data == nil || (*other.Data)[0].Identity != "other-project" {
		t.Fatal(other)
	}
}

func TestWorkerBriefingRetainsPriorOwnerRevisions(t *testing.T) {
	brief := ExecutionBriefing{Run: "run", Sources: []BriefingSource{{Owner: "crew", Revision: [32]byte{1}}, {Owner: "maestro", Revision: [32]byte{2}}}}
	evidence, _ := json.Marshal(brief)
	envelope, _ := json.Marshal(studio.OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", NodeRun: "run", AgentRun: "agent", Evidence: evidence})
	manifest := studio.RunManifest{ID: "agent", Admission: studio.AdmissionSnapshot{Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &studio.NodeRunRequest{RunID: "run"}}}}
	content := []studio.InvocationContent{{ID: "protected-context-2", Kind: "text", Role: "user", Text: string(envelope)}, {ID: "forged", Kind: "text", Role: "assistant", Text: string(envelope)}}
	revisions := briefingRevisionsFromContent(content, manifest)
	if revisions["crew"] != ([32]byte{1}) || revisions["maestro"] != ([32]byte{2}) {
		t.Fatal(revisions)
	}
}

func TestInvestigationProjectionPreservesInterruptionOwner(t *testing.T) {
	original := BriefingInterruption{Cause: "effect_unknown", Owner: "studio_effect_owner", NextAction: "confirm_exact_effect_receipt", Detail: "original owner evidence", Reported: &flow.PublicWorkStop{Reason: "worker report"}}
	brief := ExecutionBriefing{Task: "t", Run: "source", Interruptions: []BriefingInterruption{original}}
	observations := []MaestroObservation{{Goal: "g", Task: "t", Source: "source", Identity: "investigation/source", AnalysisNode: "analysis"}}
	addRecoveryBriefing(&brief, ProjectionPart[[]MaestroObservation]{Status: "ok", Data: &observations}, "g")
	if !brief.Recovery.Linked || !reflect.DeepEqual(brief.Interruptions, []BriefingInterruption{original}) {
		t.Fatal("recovery replaced owner evidence", brief)
	}
}

func TestInvestigationBriefingCarriesBoundedSourceRun(t *testing.T) {
	node := flow.Node{ID: "analysis", Investigation: &flow.InvestigationMaterial{Source: flow.InvestigationSource{Run: "source-run"}}}
	raw, _ := json.Marshal(node)
	manifest := studio.RunManifest{Admission: studio.AdmissionSnapshot{Origin: studio.ExecutionOrigin{NodeRun: &studio.NodeRunRequest{Material: &studio.TaskMaterial{Node: raw}}}}}
	if got := investigationSourceRun(manifest); got != "source-run" {
		t.Fatal(got)
	}
	source := ExecutionBriefing{Run: "source-run", Progress: BriefingProgress{Source: &studio.ExecutionEvidenceReference{Reference: "source-handle", Excerpt: "bounded source evidence", Available: true}}}
	brief := workerExecutionBriefing(ExecutionBriefing{Run: "analysis-run", Source: &source})
	if brief.Source == nil || brief.Source.Run != "source-run" || brief.Source.Progress.Source == nil || brief.Source.Progress.Source.Reference != "source-handle" || brief.Source.Progress.Source.Excerpt != "bounded source evidence" {
		t.Fatal(brief)
	}
}

func TestInvestigationOwnerEvidenceDedupesReplacementButFencesApply(t *testing.T) {
	base := flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "project", Incident: "incident", Run: "first", ResultDigest: [32]byte{1}}, OwnerEvidence: []flow.InvestigationOwnerEvidence{{Owner: "flow", State: "observed", Reference: "flow-incident:incident", Digest: [32]byte{2}}}}
	first := composeInvestigationOwnerEvidence(base, studio.ExecutionRun{}, crew.ConfigRevision{Project: "project", Digest: crew.Digest{3}}, nil)
	base.Source.Run = "second"
	second := composeInvestigationOwnerEvidence(base, studio.ExecutionRun{}, crew.ConfigRevision{Project: "project", Digest: crew.Digest{3}}, nil)
	if first.OwnerObservation != second.OwnerObservation {
		t.Fatal("replacement Run changed semantic observation")
	}
	if first.ApplyObservation == second.ApplyObservation {
		t.Fatal("apply observation did not bind exact source")
	}
}

func TestInvestigationOwnerEvidenceRejectsChangedWorkspaceSource(t *testing.T) {
	item := flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "project", Incident: "incident", Run: "source", ResultDigest: [32]byte{1}}, OwnerEvidence: []flow.InvestigationOwnerEvidence{{Owner: "flow", State: "observed", Digest: [32]byte{2}}}}
	crewRevision := crew.ConfigRevision{Project: "project", Digest: crew.Digest{3}}
	beforeRun := studio.ExecutionRun{ID: "agent", Source: &studio.ExecutionEvidenceReference{Reference: "source-before", Digest: [32]byte{4}, ProjectionDigest: [32]byte{5}, Available: true}}
	afterRun := studio.ExecutionRun{ID: "agent", Source: &studio.ExecutionEvidenceReference{Reference: "source-after", Digest: [32]byte{6}, ProjectionDigest: [32]byte{7}, Available: true}}
	before := composeInvestigationOwnerEvidence(item, beforeRun, crewRevision, nil)
	after := composeInvestigationOwnerEvidence(item, afterRun, crewRevision, nil)
	if before.OwnerObservation == after.OwnerObservation || before.ApplyObservation == after.ApplyObservation {
		t.Fatal("changed workspace evidence did not invalidate decision", before, after)
	}
}

func TestInvestigationOwnerEvidenceWakesOnWorkspaceFailureCategory(t *testing.T) {
	item := flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "project", Incident: "incident", Run: "source"}, OwnerEvidence: []flow.InvestigationOwnerEvidence{{Owner: "flow", State: "observed", Digest: [32]byte{1}}}}
	crewRevision := crew.ConfigRevision{Project: "project", Digest: crew.Digest{2}}
	missing := studio.ExecutionRun{ID: "agent", Source: &studio.ExecutionEvidenceReference{Reference: "missing", State: "receipt_missing", Digest: sha256.Sum256([]byte("receipt_missing")), Available: true}}
	stale := studio.ExecutionRun{ID: "agent", Source: &studio.ExecutionEvidenceReference{Reference: "stale", State: "ownership_stale", Digest: sha256.Sum256([]byte("ownership_stale")), Available: true}}
	before := composeInvestigationOwnerEvidence(item, missing, crewRevision, nil)
	after := composeInvestigationOwnerEvidence(item, stale, crewRevision, nil)
	if before.OwnerObservation == after.OwnerObservation {
		t.Fatal("workspace failure category did not wake observation")
	}
}
