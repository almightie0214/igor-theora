package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "theora-engine-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		panic(err)
	}
	os.Exit(code)
}

func (f *fixture) writeSettings(body string) {
	home, err := os.UserHomeDir()
	if err != nil {
		f.t.Fatal(err)
	}
	dir := filepath.Join(home, ".theora", "config")
	if err := os.MkdirAll(dir, 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "theora.json"), []byte(body), 0600); err != nil {
		f.t.Fatal(err)
	}
}

func TestTaskAdmission(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ExecutionAdmission", caseExecutionAdmission},
		{"DependencyOrder", caseDependencyOrder},
		{"TouchesPreventConcurrentStart", caseTouchesPreventConcurrentStart},
		{"ClaimsPreventStart", caseClaimsPreventStart},
		{"SharedClaimRestart", caseSharedClaimRestart},
		{"ClaimStartRace", caseClaimStartRace},
		{"SharedSlotReservations", caseSharedSlotReservations},
		{"VacantAdmission", caseVacantAdmission},
	})
}

func TestTaskAttempt(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"HappyPathSingleTask", caseHappyPathSingleTask},
		{"ImplementerHead", caseImplementerHead},
		{"GateFailureTriggersFixRound", caseGateFailureTriggersFixRound},
		{"ReviewRejectionThenPass", caseReviewRejectionThenPass},
		{"RoundsExhaustedConsumeAttempt", caseRoundsExhaustedConsumeAttempt},
		{"LoopBoundaries", caseAttemptLoopBoundaries},
		{"NoSubmitFailsAttempt", caseNoSubmitFailsAttempt},
		{"RoundCache", caseRoundCache},
		{"CauseCheck", caseCauseCheck},
		{"CauseParentLimit", caseCauseParentLimit},
		{"ContextOverflow", caseContextOverflow},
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
		{"MergedGrowth", caseMergedGrowth},
	})
}

func TestConflictRound(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"MergeConflictKeepsAttempt", caseMergeConflictKeepsAttempt},
		{"RepeatedHeadMoves", caseRepeatedHeadMoves},
		{"CaptureRejectsLeftConflictMarkers", caseCaptureRejectsLeftConflictMarkers},
	})
}

func TestHeadSynchronization(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CaptureSyncSkipsMergedGate", caseCaptureSyncSkipsMergedGate},
		{"EmptySyncedCapture", caseEmptySyncedCapture},
		{"OpeningSyncLeavesWorktree", caseOpeningSyncLeavesWorktree},
	})
}

func TestRestart(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ResumeEntry", TestResumeEntry},
		{"RestartConfirmsPublication", caseRestartConfirmsPublication},
		{"RestartReplacesTree", caseRestartReplacesTree},
		{"RestartOwnership", caseRestartOwnership},
		{"RestartRecaptures", caseRestartRecaptures},
		{"ReviewLineageBoundary", caseReviewLineageBoundary},
		{"ReviewLoopRestarts", caseReviewLoopRestarts},
		{"RestartSyncedCandidate", caseRestartSyncedCandidate},
		{"RestartAfterSplit", caseRestartAfterSplit},
		{"TickShutdownErrors", caseRestartTickErrors},
		{"WorkerShutdownErrors", caseRestartWorkerErrors},
		{"ScriptExit", caseRestartScriptExit},
		{"WaitShutdownError", checkRestartWaitError},
		{"LookSavedBeforeRequest", caseRestartLookSaved},
		{"LookResponseSaved", caseRestartLookResponse},
		{"HumanWaitDeadline", caseHumanWaitRestart},
		{"StoppedCheckMergedGate", caseStoppedCheckMergedGate},
		{"StoppedCheckSwitchAndLoop", caseStoppedCheckSwitchAndLoop},
	})
}

func TestProviderContinuation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"ProviderRejectedRestarts", caseProviderRejectedRestarts},
		{"ProviderFailureInReviewRecaptures", caseProviderFailureInReviewRecaptures},
	})
}

func TestAnswerContinuation(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"AnswerCache", caseAnswerCache},
	})
}

func TestTaskStop(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"ClaimStop", caseClaimStop},
		{"ClaimChoiceRace", caseClaimChoiceRace},
		{"PrerequisiteStages", casePrerequisiteStages},
		{"PrerequisiteLandingRace", casePrerequisiteLandingRace},
		{"ReturnedPrerequisiteFailure", caseReturnedPrerequisiteFailure},
		{"PrerequisitePrepare", casePrerequisitePrepare},
		{"PrerequisiteStopSelection", casePrerequisiteStopSelection},
		{"TaskStopStages", caseTaskStopStages},
		{"TaskStopBeforePrepare", caseTaskStopBeforePrepare},
		{"TaskStopLatestStart", caseTaskStopLatestStart},
		{"TaskStopPublishedMerge", caseTaskStopPublishedMerge},
		{"TaskStopMergeWait", caseTaskStopMergeWait},
		{"TaskStopStoppedCheck", caseStoppedCheckCandidate},
		{"HumanWaitStop", caseHumanWaitStop},
	})
}

func TestGateDefinition(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"GateAbsentSkipsGateRun", caseGateAbsentSkipsGateRun},
		{"GateAddedByTaskAppliesNext", caseGateAddedByTaskAppliesNext},
		{"GateEmptyCommandsStillRejected", caseGateEmptyCommandsStillRejected},
		{"GateAbsenceReadErrors", caseGateAbsenceReadErrors},
		{"GateIdleTimeoutAndClock", caseGateIdleTimeoutAndClock},
		{"RepositoryGateDefinition", caseRepositoryGateDefinition},
	})
}

func TestGoalReview(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"GoalReviewPassCompletesTask", caseGoalReviewPassCompletesTask},
		{"RegisteredGoalRelated", caseGoalDefinitionRelated},
		{"PublishedRanges", casePublishedRanges},
		{"GoalReviewFindingsFixedInRounds", caseGoalReviewFindingsFixedInRounds},
		{"GoalReviewUnchangedFix", caseGoalReviewUnchangedFix},
		{"GoalReviewStopBeforePoll", caseGoalReviewStopBeforePoll},
		{"GoalReviewFixNarrowsTouches", caseGoalReviewFixNarrowsTouches},
		{"GoalReviewFixTouchesUseCurrentAllowed", caseGoalReviewFixTouchesUseCurrentAllowed},
		{"GoalReviewTouchesWriteFailure", caseGoalReviewTouchesWriteFailure},
		{"GoalReviewTouchesKeepScope", caseGoalReviewTouchesKeepScope},
	})
}

func TestLandingCheck(t *testing.T) {
	checkLandingMCP(t)
	checkInputs(t, []contractInput{
		{"RequestBeforeCompletion", caseCheckRequestBeforeCompletion},
		{"RequestConditions", caseCheckRequestConditions},
		{"AlreadyDone", caseCheckAlreadyDone},
		{"DefinitionReadFailure", caseCheckDefinitionReadFailure},
		{"DefinitionAtMergedHead", caseCheckDefinitionAtMergedHead},
		{"RunEvidence", caseCheckRunEvidence},
		{"AppStart", caseCheckAppStart},
		{"RunFailures", caseCheckRunFailures},
		{"Reset", caseCheckReset},
		{"LookAccess", caseCheckLookAccess},
		{"Stop", caseCheckStop},
	})
}

func TestGoalIssueCopy(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"IssueReviewFields", caseIssueReviewFields},
		{"IssueFailureDoesNotBlockMerge", caseIssueFailureDoesNotBlockMerge},
		{"IssueClosedWhenLastTaskDone", caseIssueClosedWhenLastTaskDone},
		{"IssueJobCancellation", caseIssueJobCancellation},
		{"IssueJobReplacement", caseIssueJobReplacement},
		{"IssueJobState", caseIssueJobState},
		{"IssueJobIsolation", caseIssueJobIsolation},
	})
}

func TestLocalMain(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"LocalModeDirtyCheckoutDelaysAdvance", caseLocalModeDirtyCheckoutDelaysAdvance},
		{"LocalMainAncestryRetry", caseLocalMainAncestryRetry},
		{"LocalMainRepeatTick", caseLocalMainRepeatTick},
	})
}

func TestDesignRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"DesignListReads", caseDesignListReads},
		{"DesignReviewChanges", caseDesignReviewChanges},
		{"DesignReviewChangesPriorTable", caseDesignReviewChangesPriorTable},
		{"DesignReviewLateReply", caseDesignReviewLateReply},
		{"DesignReviewStopsAtPass", caseDesignReviewStopsAtPass},
		{"DesignChoiceAction", caseDesignChoiceAction},
		{"DesignReviewReset", caseDesignReviewReset},
		{"DesignReviewTable", caseDesignReviewTable},
		{"DesignRegisterPassed", caseDesignRegisterPassed},
		{"DesignRegisterCard", caseDesignRegisterCard},
		{"DesignRegisterReadFailure", caseDesignRegisterReadFailure},
	})
}

func TestDesignPreview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"DesignStream", caseDesignStream},
		{"DesignStreamCancel", caseDesignStreamCancel},
	})
}

func TestChatTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"ReviewRestart", caseChatReviewRestart},
		{"ReviewCheckout", caseChatReviewCheckout},
		{"DraftCollision", caseChatDraftCollision},
	})
}

func TestAssistantTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"AssistantTurn", caseAssistantTurn},
		{"AssistantTurnContinues", caseAssistantTurnContinues},
		{"AssistantTurnReview", caseAssistantTurnReview},
		{"ForwardChat", caseAssistantForwardChat},
		{"NewChat", caseAssistantNewChat},
		{"AssistantExposedRuns", checkAssistantExposedRuns},
	})
}

func TestRetrievalRank(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"Decision", caseRetrievalDecision},
		{"Embedding", caseRetrievalEmbedding},
		{"EmbeddingFailure", caseRetrievalEmbeddingFailure},
		{"InputError", caseRetrievalInputError},
	})
}

func TestLessonSelection(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"LessonsPickByJudge", caseLessonsPickByJudge},
		{"LessonsPickEmbedding", caseLessonsPickEmbedding},
		{"LessonsPickFallback", caseLessonsPickFallback},
		{"LessonsPickSnapshot", caseLessonsPickSnapshot},
		{"SharedLessonsPick", caseSharedLessonsPick},
		{"SharedLessonsPickLag", caseSharedLessonsPickLag},
	})
}

func TestRelevantFiles(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"RelevantFilesNamedFallback", caseRelevantFilesNamedFallback},
		{"RelevantFilesUsageNote", caseRelevantFilesUsageNote},
		{"RelevantRetrieval", caseRelevantRetrieval},
	})
}

func TestJudgeAdmission(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"JudgeOutputUsage", caseJudgeOutputUsage},
		{"JudgeRequestRows", caseJudgeRequestRows},
		{"JudgeStopsAfterUnauthorized", caseJudgeStopsAfterUnauthorized},
		{"JudgeSettingsSnapshot", caseJudgeSettingsSnapshot},
		{"JudgeModeSwitch", caseJudgeModeSwitch},
		{"JudgeOldSnapshotAdmission", caseJudgeOldSnapshotAdmission},
		{"JudgeRequestRevision", caseJudgeRequestRevision},
		{"JudgePurpose", caseJudgePurpose},
	})
}

func TestRetroCards(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"RetroGoalsReads", caseRetroGoalsReads},
		{"RetroWritesCardFiles", caseRetroWritesCardFiles},
		{"RetroCardAdoptedByRegistration", caseRetroCardAdoptedByRegistration},
		{"RetroCardGhFailureRetries", caseRetroCardGhFailureRetries},
		{"RetroDuplicateMetrics", caseRetroDuplicateMetrics},
	})
}

func TestComparison(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CompareAttemptPinsBaseAndModel", caseCompareAttemptPinsBaseAndModel},
		{"CompareMetadataRejected", caseCompareMetadataRejected},
		{"CompareRoleRuns", caseCompareRoleRuns},
		{"CompareAuthModels", caseCompareAuthModels},
		{"CompareStopPausesRunningArms", caseCompareStopPausesRunningArms},
		{"CompareGrade", caseCompareGrade},
		{"CompareGradeFailures", caseCompareGradeFailures},
	})
}

func TestSettingsReload(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"SettingsReloadNextRun", caseSettingsReloadNextRun},
		{"SettingsReloadCompactionSnapshot", checkSettingsReloadCompactionSnapshot},
		{"SettingsReloadRejected", caseSettingsReloadRejected},
	})
}

func TestRebuild(t *testing.T) {
	checkInputs(t, append([]contractInput{
		{"RebuildGoalBoundary", caseRebuildGoalBoundary},
		{"RebuildCompletionOrder", caseRebuildCompletionOrder},
		{"RebuildHistoryBatch", caseRebuildHistoryBatch},
		{"RebuildIntermediateDiff", caseRebuildIntermediateDiff},
		{"RebuildGitRetry", caseRebuildGitRetry},
		{"RebuildGitCancel", caseRebuildGitCancel},
		{"RebuildWorkerAllowsCompletedAttempts", caseRebuildWorkerAllowsCompletedAttempts},
		{"RebuildPendingWait", caseRebuildPendingWait},
		{"RebuildWaitStartsAttempt", caseRebuildWaitStartsAttempt},
		{"RebuildWaitDefersJobs", caseRebuildWaitDefersJobs},
		{"RebuildWaitDesigner", caseRebuildWaitDesigner},
		{"RebuildPublication", caseRebuildPublication},
		{"RebuildStartupFiles", caseRebuildStartupFiles},
		{"RebuildPendingCandidate", caseRebuildPendingCandidate},
		{"HostSource", caseRebuildHostSource},
		{"HostSafety", caseRebuildHostSafety},
	}, rebuildStageInputs()...))
}

func TestEventWake(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"EngineWakesOnStageCompletion", caseEngineWakesOnStageCompletion},
	})
}

func TestEngineState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	checkInputs(t, []contractInput{
		{"RunStateShowsAuthPause", caseRunStateShowsAuthPause},
		{"RunStateWriteFailureDoesNotStopAdmission", caseRunStateWriteFailureDoesNotStopAdmission},
		{"RunState", caseRunState},
		{"HostStateRouting", caseHostStateRouting},
	})
}

type contractInput struct {
	name string
	run  func(*testing.T)
}

// An empty measurement reports zero for both keys, not an absent key.
func caseRetroDuplicateMetrics(t *testing.T) { synctest.Test(t, bubblecaseRetroDuplicateMetrics) }

func bubblecaseRetroDuplicateMetrics(t *testing.T) {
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

// The measurement is the injected function, not a repository walk.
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

func caseGoalReviewFixNarrowsTouches(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGoalReviewFixNarrowsTouches)
}

func bubblecaseGoalReviewFixNarrowsTouches(t *testing.T) {

	f := reviewTouchesFixture(t)
	reviewEntered, reviewRelease := make(chan struct{}, 1), make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.Items[0].Text, "# Goal review\n") {
			return passPacketReview(req), nil
		}
		reviewEntered <- struct{}{}
		select {
		case <-reviewRelease:
			indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
			requireText(t, requestText(req), "# Task index", indexPath)
			data, err := os.ReadFile(indexPath)
			if err != nil {
				t.Errorf("read Goal review index: %v", err)
			} else {
				requireText(t, string(data), "# Changed files\n\na/x.go\na/y.go\n")
			}
			return goalFileFindings("a/x.go"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	fixEntered, fixRelease := holdReviewFile(f, "goal-review", "a/x.go")
	f.until(func() bool { return f.e.goalReview != nil })
	awaitSignal(t, f.waitCtx, reviewEntered)
	probeEntered, probeRelease := holdReviewFile(f, "probe", "a/probe.go")
	addExecutionGoal(t, f, "probe", []graph.Task{{ID: "probe", Touches: []string{"a/x.go"}, Allowed: []string{"a/"}}}, nil)
	f.tick()
	awaitSignal(t, f.waitCtx, probeEntered)
	close(probeRelease)
	f.until(func() bool { return reviewTask(f, "probe", "probe").Status == graph.Done })

	close(reviewRelease)
	f.until(func() bool { return f.e.active[taskKey{"g1", "goal-review"}] != nil })
	awaitSignal(t, f.waitCtx, fixEntered)
	freeEntered, freeRelease := holdReviewFile(f, "free", "a/y.go")
	for _, item := range []struct{ goal, file string }{{"busy", "a/x.go"}, {"free", "a/y.go"}} {
		addExecutionGoal(t, f, item.goal, []graph.Task{{ID: item.goal, Touches: []string{item.file}, Allowed: []string{"a/"}}}, nil)
	}
	f.tick()
	checkReviewFileAdmission(t, f)
	awaitSignal(t, f.waitCtx, freeEntered)

	f.cancel()
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	f.tick()
	checkReviewFileAdmission(t, f)
	awaitSignal(t, f.waitCtx, fixEntered)
	awaitSignal(t, f.waitCtx, freeEntered)
	close(fixRelease)
	close(freeRelease)
	f.done()
}

func reviewTouchesFixture(t *testing.T) *fixture {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"a/"}, Allowed: []string{"a/"}}, {ID: "t2", Touches: []string{"a/"}, Allowed: []string{"a/"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	f.deps.Limits.MaxParallelTasks = 4
	f.e = New(f.deps)
	for i, id := range []string{"t1", "t2"} {
		f.provider.set(id+"/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
			return writeSubmit([]string{"a/x.go", "a/y.go"}[i], id+"\n"), nil
		})
	}
	return f
}

func holdReviewFile(f *fixture, id, file string, extra ...int) (chan struct{}, chan struct{}) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	f.provider.set(id+"/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
			if id == "goal-review" {
				result := goalFixedSubmit("fixed\n", currentRoundHasFindings(req), extra...)
				result.Items[0] = toolCall("write_file", map[string]any{"path": file, "content": "fixed\n"})
				return result, nil
			}
			return writeSubmit(file, id+"\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return entered, release
}

func checkReviewFileAdmission(t *testing.T, f *fixture) {
	task := f.task("goal-review")
	if !reflect.DeepEqual(task.Touches, []string{"a/x.go"}) || !reflect.DeepEqual(task.Allowed, []string{"a/"}) || task.Status != graph.Running {
		t.Fatalf("fix scope/lifecycle: %+v", task)
	}
	if f.e.active[taskKey{"free", "free"}] == nil || f.e.active[taskKey{"busy", "busy"}] != nil || reviewTask(f, "busy", "busy").Attempt != 0 {
		t.Fatalf("wrong admission: busy=%+v free=%+v", reviewTask(f, "busy", "busy"), reviewTask(f, "free", "free"))
	}
}

func reviewTask(f *fixture, goal, id string) graph.Task {
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		f.t.Fatal(err)
	}
	return task
}

func caseGoalReviewFixTouchesUseCurrentAllowed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGoalReviewFixTouchesUseCurrentAllowed)
}

func bubblecaseGoalReviewFixTouchesUseCurrentAllowed(t *testing.T) {

	f := reviewTouchesFixture(t)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","update":[{"id":"t2","touches":["b/"],"allowed":["b/"]},{"id":"goal-review","allowed":["a/","b/"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("b/x.go", "t2\n"), nil
	})
	reviewEntered, reviewRelease := make(chan struct{}, 1), make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.Items[0].Text, "# Goal review\n") {
			return passPacketReview(req), nil
		}
		indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
		requireText(t, requestText(req), "# Task index", indexPath)
		data, err := os.ReadFile(indexPath)
		if err != nil {
			t.Errorf("read Goal review index: %v", err)
		} else {
			requireText(t, string(data), "# Changed files\n\na/x.go\nb/x.go\n")
		}
		reviewEntered <- struct{}{}
		select {
		case <-reviewRelease:
			return goalFileFindings("a/x.go", "b/x.go"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	fixEntered, fixRelease := holdReviewFile(f, "goal-review", "a/x.go", 2)
	f.until(func() bool { return f.e.goalReview != nil })
	awaitSignal(t, f.waitCtx, reviewEntered)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","update":[{"id":"goal-review","allowed":["a/"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	close(reviewRelease)
	f.until(func() bool { return f.e.active[taskKey{"g1", "goal-review"}] != nil })
	awaitSignal(t, f.waitCtx, fixEntered)
	task := f.task("goal-review")
	if !reflect.DeepEqual(task.Touches, []string{"a/x.go"}) || !reflect.DeepEqual(task.Allowed, []string{"a/"}) {
		t.Fatalf("fix scope ignores current allowed: %+v", task)
	}
	close(fixRelease)
	f.done()
}

func caseGoalReviewTouchesWriteFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGoalReviewTouchesWriteFailure)
}

func bubblecaseGoalReviewTouchesWriteFailure(t *testing.T) {

	f := reviewTouchesFixture(t)
	entered, release := make(chan struct{}, 2), make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.Items[0].Text, "# Goal review\n") {
			return passPacketReview(req), nil
		}
		entered <- struct{}{}
		select {
		case <-release:
			return goalFileFindings("a/x.go"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	fixEntered, fixRelease := holdReviewFile(f, "goal-review", "a/x.go")
	f.until(func() bool { return f.e.goalReview != nil })
	awaitSignal(t, f.waitCtx, entered)
	before := f.task("goal-review")
	executionSQL(t, f, `CREATE TRIGGER reject_review_touches BEFORE UPDATE OF touches ON tasks
		WHEN NEW.id='goal-review' BEGIN SELECT RAISE(ABORT,'reject review touches'); END`)
	close(release)
	j := f.e.goalReview
	err := awaitSignal(t, f.waitCtx, j.done)
	j.done <- err
	if err == nil || !strings.Contains(err.Error(), "reject review touches") {
		t.Fatalf("touches write failure not returned: %v", err)
	}
	runs := f.runs("goal-review")
	if len(runs) != 1 || runs[0].Status != "running" || runs[0].Result != "" || !reflect.DeepEqual(f.task("goal-review"), before) {
		t.Fatalf("failed write published fix result or changed task: %+v %+v", runs, f.task("goal-review"))
	}
	executionSQL(t, f, "DROP TRIGGER reject_review_touches")
	f.cancel()
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	f.until(func() bool { return f.e.active[taskKey{"g1", "goal-review"}] != nil })
	awaitSignal(t, f.waitCtx, fixEntered)
	if !reflect.DeepEqual(f.task("goal-review").Touches, []string{"a/x.go"}) {
		t.Fatal("retry lost finding-file scope", f.task("goal-review"))
	}
	close(fixRelease)
	f.done()
}

func caseGoalReviewTouchesKeepScope(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGoalReviewTouchesKeepScope)
}

func bubblecaseGoalReviewTouchesKeepScope(t *testing.T) {

	f := reviewTouchesFixture(t)
	before := f.task("goal-review")
	var many []string
	for i := range 60 {
		many = append(many, "a/"+strings.Repeat("x", i+1)+".go")
	}
	for _, files := range [][]string{nil, {"b/x.go"}, many} {
		if err := f.db.SetGoalReviewTouches(f.ctx, "g1", "goal-review", files); err != nil {
			t.Fatal(err)
		}
		if got := f.task("goal-review"); !reflect.DeepEqual(got, before) {
			t.Fatalf("empty/oversized scope changed task: %+v", got)
		}
	}
	f.done()
	done := f.task("goal-review")
	if !reflect.DeepEqual(done.Touches, before.Touches) || !reflect.DeepEqual(done.Allowed, before.Allowed) || done.Attempt != 0 {
		t.Fatal("PASS changed registered scope or opened a fix attempt", done)
	}
	if err := f.db.SetGoalReviewTouches(f.ctx, "g1", "goal-review", []string{"a/z.go"}); err != nil {
		t.Fatal(err)
	}
	if got := f.task("goal-review"); !reflect.DeepEqual(got, done) {
		t.Fatalf("done Task changed: %+v", got)
	}
	ordinary := f.task("t1")
	if err := f.db.SetGoalReviewTouches(f.ctx, "g1", "t1", []string{"a/z.go"}); err == nil || !reflect.DeepEqual(f.task("t1"), ordinary) {
		t.Fatal("ordinary Task write was not rejected without effects", err)
	}
}

func briefJSON(value any) string { data, _ := json.Marshal(value); return string(data) }

func checkInputs(t *testing.T, inputs []contractInput) {
	for _, input := range inputs {
		t.Run(input.name, input.run)
	}
}

func checkSettingsReloadCompactionSnapshot(t *testing.T) {
	synctest.Test(t, bubbleSettingsReloadCompactionSnapshot)
}

func bubbleSettingsReloadCompactionSnapshot(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := f.e.newAttempt(f.task("t1"), nil)
	a.worktree = f.dir
	a.packet.TaskID = "t1"
	f.e.deps.RunIdleTimeout = 30 * time.Minute
	opened := f.e.agentSpec(f.ctx, a, "implementer")
	next := f.e.settings()
	next.RunIdleTimeout = 45 * time.Minute
	next.Limits.CompactionPercent = 80
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	later := f.e.agentSpec(f.ctx, a, "implementer")
	lane := f.e.laneSpec(f.ctx, a, &laneState{index: 1}, []agent.Lane{{Paths: []string{"t1.txt"}}}, f.e.settings())
	a.compare = &compareMeta{Role: f.e.settings().Roles.Implementer}
	comparison := f.e.agentSpec(f.ctx, a, "implementer")
	if comparison.RunIdleTimeout != 45*time.Minute {
		t.Fatalf("comparison idle timeout=%v", comparison.RunIdleTimeout)
	}
	if opened.Limits.CompactionPercent != 50 || later.Limits.CompactionPercent != 80 || lane.Limits.CompactionPercent != 80 {
		t.Fatal(opened.Limits, later.Limits, lane.Limits)
	}
	if got, want := [3]time.Duration{opened.RunIdleTimeout, later.RunIdleTimeout, lane.RunIdleTimeout}, [3]time.Duration{30 * time.Minute, 45 * time.Minute, 45 * time.Minute}; got != want {
		t.Fatalf("idle snapshot=%v want=%v", got, want)
	}
	var needs []int
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		needs = append(needs, req.NeedsWindow)
		return response(toolCall("submit", map[string]any{"summary": "done", "tests_run": []string{}})), nil
	})
	for _, spec := range []agent.Spec{opened, later, lane} {
		spec.Provider, spec.Sink, spec.CheckSubmit, spec.SubmitNotice = f.provider, nil, nil, nil
		spec.Prior = &agent.Conversation{CharsPerToken: 4, Items: []codex.Item{{Kind: "message", Role: "user", Text: "ID: t1\n"}, {Kind: "message", Role: "assistant", Text: strings.Repeat("x", 100000)}}}
		if result, err := agent.Run(f.ctx, spec); err != nil || result.Kind != "submit" {
			t.Fatal(result.Kind, err)
		}
	}
	if len(needs) != 3 || needs[1] >= needs[0] || needs[2] >= needs[0] {
		t.Fatalf("run and lane requirements: %v", needs)
	}
	for _, percent := range []int{49, 96} {
		next.Limits.CompactionPercent = percent
		useSettings(f, next)
		f.e.reloadSettings(f.ctx)
		if f.e.settings().Limits.CompactionPercent != 80 {
			t.Fatal("invalid reload replaced active percent", percent)
		}
	}
}

func checkAssistantExposedRuns(t *testing.T) { synctest.Test(t, bubbleAssistantExposedRuns) }

func bubbleAssistantExposedRuns(t *testing.T) {
	f, _ := newAssistantFixture(t)
	for i, payload := range []string{`{"assistant_blocked":{}}`, `{"assistant_taint":"continued"}`, `{"assistant_exposed":{"source":"read_file","call_id":"read"}}`, `{"assistant_blocked":"text","assistant_taint":{},"assistant_exposed":"text"}`, `{}`} {
		run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
		designOK(t, err)
		designOK(t, f.db.AppendEvent(f.ctx, run, agent.Note, payload, f.clock.Now()))
		exposed, err := f.db.AssistantExposedRuns(f.ctx, []int64{run, run, 0})
		designOK(t, err)
		if exposed[run] != (i < 3) || len(exposed) > 1 {
			t.Fatal("exposure query selected the wrong runs", i, exposed)
		}
	}
}
