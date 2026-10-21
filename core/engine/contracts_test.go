package engine

import "testing"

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

func checkInputs(t *testing.T, inputs []contractInput) {
	for _, input := range inputs {
		t.Run(input.name, input.run)
	}
}
