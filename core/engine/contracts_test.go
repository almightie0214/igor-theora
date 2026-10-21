package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskAdmission(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ExecutionAdmission", caseExecutionAdmission},
		{"DependencyOrder", caseDependencyOrder},
		{"TouchesPreventConcurrentStart", caseTouchesPreventConcurrentStart},
	})
}

func TestTaskAttempt(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"HappyPathSingleTask", caseHappyPathSingleTask},
		{"GateFailureTriggersFixRound", caseGateFailureTriggersFixRound},
		{"ReviewRejectionThenPass", caseReviewRejectionThenPass},
		{"RoundsExhaustedConsumeAttempt", caseRoundsExhaustedConsumeAttempt},
		{"NoSubmitFailsAttempt", caseNoSubmitFailsAttempt},
	})
}

func TestTaskMerge(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"MergePushAckLost", caseMergePushAckLost},
		{"MergeResultWriteFailure", caseMergeResultWriteFailure},
	})
}

func TestMergeGate(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"MergedGateRerunRecordsTree", caseMergedGateRerunRecordsTree},
		{"MergedGateFailureContinuesAttempt", caseMergedGateFailureContinuesAttempt},
	})
}

func TestConflictRound(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"MergeConflictKeepsAttempt", caseMergeConflictKeepsAttempt},
		{"CaptureRejectsLeftConflictMarkers", caseCaptureRejectsLeftConflictMarkers},
		{"ConflictRoundRestoresAfterRestart", caseConflictRoundRestoresAfterRestart},
	})
}

func TestHeadSynchronization(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CaptureSyncSkipsMergedGate", caseCaptureSyncSkipsMergedGate},
		{"RestartSyncConflictLeavesWorktree", caseRestartSyncConflictLeavesWorktree},
	})
}

func TestAttemptInheritance(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"NextAttemptInheritsTree", caseNextAttemptInheritsTree},
		{"InheritRejectsMismatchedHead", caseInheritRejectsMismatchedHead},
	})
}

func TestRestart(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RestartContinuesImplement", caseRestartContinuesImplement},
		{"RestartInvalidMaterialResets", caseRestartInvalidMaterialResets},
	})
}

func TestProviderContinuation(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ProviderRejectedContinuesAfterAuth", caseProviderRejectedContinuesAfterAuth},
		{"ProviderFailureInReviewRedoesReview", caseProviderFailureInReviewRedoesReview},
	})
}

func TestAnswerContinuation(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"AnswerContinuesAttempt", caseAnswerContinuesAttempt},
		{"AnswerFallbackInheritsTree", caseAnswerFallbackInheritsTree},
	})
}

func TestTaskStop(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"TaskStopStages", caseTaskStopStages},
		{"TaskStopBeforePrepare", caseTaskStopBeforePrepare},
		{"TaskStopLatestStart", caseTaskStopLatestStart},
		{"TaskStopPublishedMerge", caseTaskStopPublishedMerge},
	})
}

func TestExecutionControl(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RunControlAdmission", caseRunControlAdmission},
		{"RunControlDrainAfterRestart", caseRunControlDrainAfterRestart},
	})
}

func TestGateDefinition(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"GateAbsentSkipsGateRun", caseGateAbsentSkipsGateRun},
		{"GateAddedByTaskAppliesNext", caseGateAddedByTaskAppliesNext},
		{"GateEmptyCommandsStillRejected", caseGateEmptyCommandsStillRejected},
		{"GateAbsenceReadErrors", caseGateAbsenceReadErrors},
	})
}

func TestGateFeedback(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ReadOutputGateResult", caseReadOutputGateResult},
		{"GateSkipPlan", caseGateSkipPlan},
		{"AffectedAndProgress", caseAffectedAndProgress},
	})
}

func TestCodeBudget(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"LineBudgetAutoGrantCandidate", caseLineBudgetAutoGrantCandidate},
		{"LineBudgetTablesStillBlock", caseLineBudgetTablesStillBlock},
		{"CandidateBudgetFileOutOfScope", caseCandidateBudgetFileOutOfScope},
	})
}

func TestBudgetGrant(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"BudgetGrantContinuesAttempt", caseBudgetGrantContinuesAttempt},
		{"BudgetGrantAfterRetry", caseBudgetGrantAfterRetry},
	})
}

func TestGoalDesignPublication(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"DesignTaskEditsRemainOnMain", caseDesignTaskEditsRemainOnMain},
		{"DesignPublishFailureIsPerGoal", caseDesignPublishFailureIsPerGoal},
	})
}

func TestGoalReview(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"GoalReviewPassCompletesTask", caseGoalReviewPassCompletesTask},
		{"GoalReviewFindingsFixedInRounds", caseGoalReviewFindingsFixedInRounds},
		{"GoalReviewStopBeforePoll", caseGoalReviewStopBeforePoll},
	})
}

func TestGoalIssueCopy(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"IssueFailureDoesNotBlockMerge", caseIssueFailureDoesNotBlockMerge},
		{"IssueClosedWhenLastTaskDone", caseIssueClosedWhenLastTaskDone},
	})
}

func TestLocalMain(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"MergeLandsOnTheoraRefWithoutUpstream", caseMergeLandsOnTheoraRefWithoutUpstream},
		{"LocalModeDirtyCheckoutDelaysAdvance", caseLocalModeDirtyCheckoutDelaysAdvance},
		{"LocalModeDivergedMainWarns", caseLocalModeDivergedMainWarns},
	})
}

func TestMaestro(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"MaestroAnswersQuestion", caseMaestroAnswersQuestion},
		{"MaestroUpdatesGoalPatch", caseMaestroUpdatesGoalPatch},
		{"MaestroRetryCap", caseMaestroRetryCap},
		{"MaestroHandsToHuman", caseMaestroHandsToHuman},
		{"MaestroHistoryOnly", caseMaestroHistoryOnly},
	})
}

func TestBriefRun(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"BriefRunAlongsideMaestroAndTask", caseBriefRunAlongsideMaestroAndTask},
		{"BriefRunReplyAnswers", caseBriefRunReplyAnswers},
		{"BriefRunFailureWritesError", caseBriefRunFailureWritesError},
	})
}

func TestDesignConversation(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"DesignerStopOnlyThatChat", caseDesignerStopOnlyThatChat},
		{"DesignerContinuesTurn", caseDesignerContinuesTurn},
		{"DesignerOtherModelWindow", caseDesignerOtherModelWindow},
	})
}

func TestDesignRegistration(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"DesignReviewChanges", caseDesignReviewChanges},
		{"DesignReviewLateReply", caseDesignReviewLateReply},
		{"DesignReviewStopsAtPass", caseDesignReviewStopsAtPass},
		{"DesignChoiceAction", caseDesignChoiceAction},
		{"DesignReviewReset", caseDesignReviewReset},
		{"DesignReviewTable", caseDesignReviewTable},
		{"DesignRegisterPassed", caseDesignRegisterPassed},
		{"DesignRegisterReadFailure", caseDesignRegisterReadFailure},
	})
}

func TestDesignPreview(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"DesignStream", caseDesignStream},
		{"DesignStreamCancel", caseDesignStreamCancel},
	})
}

func TestChatTurn(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ReviewRestart", caseChatReviewRestart},
		{"ReviewCheckout", caseChatReviewCheckout},
		{"DraftCollision", caseChatDraftCollision},
	})
}

func TestAssistantTurn(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"AssistantTurn", caseAssistantTurn},
		{"AssistantTurnContinues", caseAssistantTurnContinues},
		{"AssistantTurnReview", caseAssistantTurnReview},
	})
}

func TestLessonSelection(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"LessonsPickByJudge", caseLessonsPickByJudge},
		{"LessonsPickFallback", caseLessonsPickFallback},
		{"LessonsPickSnapshot", caseLessonsPickSnapshot},
	})
}

func TestRelevantFiles(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RelevantFilesNamedFallback", caseRelevantFilesNamedFallback},
		{"RelevantFilesUsageNote", caseRelevantFilesUsageNote},
	})
}

func TestJudgeAdmission(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"JudgeMonthlyCap", caseJudgeMonthlyCap},
		{"JudgeStopsAfterUnauthorized", caseJudgeStopsAfterUnauthorized},
	})
}

func TestCuratorDigest(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CuratorCorrectsRejectedDigest", caseCuratorCorrectsRejectedDigest},
		{"CuratorPublicationFailureKeepsDigest", caseCuratorPublicationFailureKeepsDigest},
	})
}

func TestRetroCards(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RetroWritesCardFiles", caseRetroWritesCardFiles},
		{"RetroCardAdoptedByRegistration", caseRetroCardAdoptedByRegistration},
		{"RetroCardGhFailureRetries", caseRetroCardGhFailureRetries},
		{"RetroDuplicateMetrics", caseRetroDuplicateMetrics},
		{"RetroLineMetrics", caseRetroLineMetrics},
	})
}

func TestComparison(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CompareAttemptPinsBaseAndModel", caseCompareAttemptPinsBaseAndModel},
		{"CompareMetadataRejected", caseCompareMetadataRejected},
		{"CompareStopPausesRunningArms", caseCompareStopPausesRunningArms},
	})
}

func TestSettingsReload(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"SettingsReloadNextRun", caseSettingsReloadNextRun},
		{"SettingsReloadRejected", caseSettingsReloadRejected},
	})
}

func TestRebuild(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RebuildWorkerAllowsActionsAndCompletedAttempts", caseRebuildWorkerAllowsActionsAndCompletedAttempts},
		{"RebuildPendingCap", caseRebuildPendingCap},
	})
}

func TestEventWake(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"EngineWakesOnStageCompletion", caseEngineWakesOnStageCompletion},
		{"MaestroActionsWakeOnlyAfterSuccess", caseMaestroActionsWakeOnlyAfterSuccess},
	})
}

func TestEngineState(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RunStateShowsAuthPause", caseRunStateShowsAuthPause},
		{"RunStateWriteFailureDoesNotStopAdmission", caseRunStateWriteFailureDoesNotStopAdmission},
		{"MaestroOnceKeepsChildObservations", caseMaestroOnceKeepsChildObservations},
	})
}

type contractInput struct {
	name string
	run  func(*testing.T)
}

// caseRetroDuplicateMetrics covers the injected duplicate measurement: both
// values reach Metrics, the packet and card evidence, an empty measurement
// reports zero for both (not absent), a missing measure function omits them,
// and a measurement error fails the run.
func caseRetroDuplicateMetrics(t *testing.T) {
	zero := agent.Card{Title: "중복 확인", Problem: "같은 본문 함수가 없다", Improvement: "그대로 둔다", Effect: "0줄",
		Evidence: []agent.Evidence{{Metric: "dup_groups", Value: 0}, {Metric: "dup_lines", Value: 0}}, Proposal: "Task 초안과 테스트"}
	empty, emptyPacket, _ := retroDuplicateFixture(t, func(string) ([]Duplicate, error) { return nil, nil }, []agent.Card{zero})
	emptyRun := retroRuns(t, empty)[0]
	requireText(t, emptyRun.Result, `"dup_groups":{"value":0`, `"dup_lines":{"value":0`)
	requireText(t, emptyPacket, "# Duplicates\nFunctions whose normalized bodies are identical (body ≥ 6 lines); evidence metrics dup_groups, dup_lines.\n\n")
	if emptyRun.Status != "succeeded" {
		t.Fatalf("empty measurement run %+v", emptyRun)
	}

	card := agent.Card{Title: "중복 합치기", Problem: "같은 본문 함수가 둘이다", Improvement: "하나로 합친다", Effect: "12줄을 줄인다",
		Evidence: []agent.Evidence{{Metric: "dup_groups", Value: 1}, {Metric: "dup_lines", Value: 12}}, Proposal: "Task 초안과 테스트"}
	f, packet, root := retroDuplicateFixture(t, func(string) ([]Duplicate, error) {
		return []Duplicate{{Lines: 12, Functions: []string{"a.go:3 one", "b.go:3 two"}}}, nil
	}, []agent.Card{card})
	run := retroRuns(t, f)[0]
	if run.Status != "succeeded" || root != f.e.retroTree() {
		t.Fatalf("run %+v measured %q; want the retro worktree", run, root)
	}
	requireText(t, packet, "# Metrics", "# Reviews", "\"dup_groups\":{\"value\":1,\"runs\":[]", "# Duplicates\nFunctions whose normalized bodies are identical (body ≥ 6 lines); evidence metrics dup_groups, dup_lines.\n12 lines: a.go:3 one, b.go:3 two\n")
	if strings.Index(packet, "# Duplicates") < strings.Index(packet, "# Metrics") || strings.Index(packet, "# Duplicates") > strings.Index(packet, "# Reviews") {
		t.Fatalf("# Duplicates is not between Metrics and Reviews: %s", packet)
	}
	requireText(t, run.Result, `"dup_groups":{"value":1`, `"dup_lines":{"value":12`)

	bare, barePacket, _ := retroDuplicateFixture(t, nil, []agent.Card{})
	if bareRun := retroRuns(t, bare)[0]; bareRun.Status != "succeeded" {
		t.Fatalf("unmeasured run %+v", bareRun)
	}
	for _, text := range []string{"# Duplicates", "dup_groups", "dup_lines"} {
		if strings.Contains(barePacket, text) {
			t.Fatalf("unmeasured packet carries %q: %s", text, barePacket)
		}
	}

	broken, _, _ := retroDuplicateFixture(t, func(string) ([]Duplicate, error) {
		return nil, errors.New("parse failure")
	}, []agent.Card{})
	if brokenRun := retroRuns(t, broken)[0]; brokenRun.Status != "failed" || brokenRun.Failure != graph.InternalError {
		t.Fatalf("measurement error run %+v", brokenRun)
	}

	var many []Duplicate
	for i := 0; i < 51; i++ {
		many = append(many, Duplicate{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 two"}})
	}
	_, longPacket, _ := retroDuplicateFixture(t, func(string) ([]Duplicate, error) { return many, nil }, []agent.Card{})
	if strings.Count(longPacket, "6 lines: a.go:3 one, b.go:3 two") != 50 || !strings.Contains(longPacket, "(+1 more)") {
		t.Fatalf("50 groups plus a count line: %s", longPacket)
	}
}

// retroDuplicateFixture ticks one retro run whose measurement is measure, and
// returns the fixture, the packet it was given and the measured root.
func retroDuplicateFixture(t *testing.T, measure func(string) ([]Duplicate, error), cards []agent.Card) (*fixture, string, string) {
	f := newRetro(t)
	var packet, root string
	if measure != nil {
		f.e.deps.MeasureDuplicates = func(path string) ([]Duplicate, error) {
			root = path
			return measure(path)
		}
	}
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet = requestText(req)
		return response(toolCall("submit_cards", agent.Cards{Cards: cards})), nil
	})
	f.tick()
	waitRetro(t, f)
	return f, packet, root
}

// caseRetroLineMetrics covers the injected line measurement: the current tree's
// counts reach Metrics, the packet's Structure section and card evidence in
// descending order, a missing measure function omits them, and a measurement
// error fails the run.
func caseRetroLineMetrics(t *testing.T) {
	card := agent.Card{Title: "engine 책임 나누기", Problem: "한 패키지가 너무 크다", Improvement: "책임을 나눈다", Effect: "engine 1,000줄을 옮긴다",
		Evidence: []agent.Evidence{{Metric: "package_lines@core/engine", Value: 1200}, {Metric: "core_lines", Value: 1500}}, Proposal: "Task 초안과 테스트"}
	f, packet, root := retroStructureFixture(t, func(string) (LineBudget, error) {
		return LineBudget{CoreLines: 1500, CmdTheoraLines: 900, PackageLines: map[string]int{"core/engine": 1200, "core/store": 300}}, nil
	}, []agent.Card{card})
	run := retroRuns(t, f)[0]
	if run.Status != "succeeded" || root != f.e.retroTree() {
		t.Fatalf("run %+v measured %q; want the retro worktree", run, root)
	}
	section := "# Structure\nProduction Go lines per package (tests excluded); evidence metrics core_lines, cmd_theora_lines, package_lines@<package>.\ncore/engine 1200\ncmd/theora 900\ncore/store 300\n"
	requireText(t, packet, section, `"core_lines":{"value":1500,"runs":[]`, `"cmd_theora_lines":{"value":900,"runs":[]`, `"package_lines@core/engine":{"value":1200,"runs":[]`)
	if !(strings.Index(packet, "# Duplicates") < strings.Index(packet, "# Structure") && strings.Index(packet, "# Structure") < strings.Index(packet, "# Reviews")) {
		t.Fatalf("# Structure is not between # Duplicates and # Reviews: %s", packet)
	}
	requireText(t, run.Result, `"package_lines@core/engine":{"value":1200`)

	bare, barePacket, _ := retroStructureFixture(t, nil, []agent.Card{})
	if bareRun := retroRuns(t, bare)[0]; bareRun.Status != "succeeded" {
		t.Fatalf("unmeasured run %+v", bareRun)
	}
	for _, text := range []string{"# Structure", "package_lines@"} {
		if strings.Contains(barePacket, text) {
			t.Fatalf("unmeasured packet carries %q: %s", text, barePacket)
		}
	}

	broken, _, _ := retroStructureFixture(t, func(string) (LineBudget, error) {
		return LineBudget{}, errors.New("measure failure")
	}, []agent.Card{})
	if brokenRun := retroRuns(t, broken)[0]; brokenRun.Status != "failed" || brokenRun.Failure != graph.InternalError {
		t.Fatalf("measurement error run %+v", brokenRun)
	}
}

// retroStructureFixture ticks one retro run whose line measurement is measure,
// and returns the fixture, the packet and the measured root.
func retroStructureFixture(t *testing.T, measure func(string) (LineBudget, error), cards []agent.Card) (*fixture, string, string) {
	f := newRetro(t)
	f.e.deps.MeasureDuplicates = func(string) ([]Duplicate, error) { return nil, nil }
	var packet, root string
	if measure != nil {
		f.e.deps.MeasureLines = func(path string) (LineBudget, error) {
			root = path
			return measure(path)
		}
	}
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet = requestText(req)
		return response(toolCall("submit_cards", agent.Cards{Cards: cards})), nil
	})
	f.tick()
	waitRetro(t, f)
	return f, packet, root
}

func checkInputs(t *testing.T, inputs []contractInput) {
	for _, input := range inputs {
		t.Run(input.name, input.run)
	}
}
