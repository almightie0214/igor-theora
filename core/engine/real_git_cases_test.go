package engine

import "strings"

type realGitGroup struct {
	reason string
	names  string
}

func requiredGitNames() string {
	return `
TestE2EHappyPathSingleTask
TestE2EParallelTasksSerializedMerge
TestE2EGateFailureTriggersFixRound
TestE2EMergeConflictOpensRound
TestE2ERestartContinuesImplement
TestE2ENextAttemptInheritsTree
TestE2EMaestroAnswersQuestion
TestRebuildTriggersOnCoreChange
TestE2EInterruptKillsChildren
TestEngineWakesOnStageCompletion
TestE2EAppliedCommitRemainsDoneAfterUserAdvancesBranch
TestCaptureSyncSkipsMergedGate
TestCaptureSyncConflictOpensRound
TestE2ECleanupFailureKeepsMergedTaskDone
TestAbortDropsMovedConflictMarkersBeforeSalvageAndCarry
TestConflictRoundRestoresAfterRestart
TestE2ERestartFallsBackToReset
TestE2EAttemptsExhaustedBlocksAndRetryUnblocks
TestE2EGateAffectedUsesAttemptBase
TestRestartSyncsCleanHead
TestInheritKeepsWorktreeOnConflict
TestRetryInheritsBlockedTree
TestResetKeepsTreeForPrepare
TestMaestroShutdown
TestMaestroOnceRecordsEngineFailure
TestRestartMergeWithoutContinueRedoesMerge
TestNextAttemptInheritsMergedContinueBase
TestE2EMergedGateFailureContinuesAttempt
TestMergedGateRerunOncePerMerge
TestE2EMergedTreeGateFailureDoesNotAdvanceBranch
TestE2ECompletedAttemptBecomesDoneDuringCancellation
TestE2EProviderFailureContinuesImplement
TestProviderFailureFallbackCarriesSalvage
TestRebuildStopsActiveRun
TestE2ERestartSkipsAppliedMerge
TestE2ETaskMergesIntoMain
TestE2EMergeRetriesWhenRemoteMainMoved
TestE2EMergePushAckLost
TestE2EMergeAckLostOnLastTry
TestE2EMergeResultWriteFailure
TestE2EDetachedPrimaryUpdatesBranchWithCAS
TestE2ELocalMainAdvancedAfterPush
TestE2EGoalReviewFindingsFixedInRounds
TestE2ECleanupAfterDone
TestE2ECleanupAfterDoneWithHeadSync
TestE2ENoLandRunOrSyncTask
TestE2EUnchangedCandidateAlreadyInMain
`
}

func extraGitGroups() []realGitGroup {
	return []realGitGroup{
		{"Repository binding, locking or real fixture identity is the subject", `
TestBindRejectsUnknownBranch
TestBindSharesRepository
TestEngineWrapperSharesRepoLock
TestFixtureGitUsesEngineRepo`},
		{"Budget merge content/resolution; fake ResolveBudgetConflict is a stub", `
TestBudgetCaptureSyncLeavesOtherConflicts
TestBudgetCaptureSyncRestartsWithoutRound
TestBudgetConflictRoundPrepare
TestE2EBudgetCaptureSyncMergesWithoutRound
TestE2EBudgetConflictMergesWithoutRound`},
		{"Conflict markers, Git checkpoint commits or upstream log; fake has no markers and UpstreamLog is a stub", `
TestCaptureConflictKeepsReviewDispositions
TestCaptureRejectsLeftConflictMarkers
TestConflictImplementCommitKeepsEditsAfterRestart
TestConflictRoundsDoNotCountAsFixRounds
TestInterruptedCaptureResultFinishesSync
TestRestartSyncConflictLeavesWorktree
TestConflictRoundBudgetGrant
TestConflictRoundBudgetRetry`},
		{"Design publication/content/history; fake design methods are stubs", `
TestDesignAckLostAfterFileEdit
TestDesignTaskEditsRemainOnMain
TestE2EDesignCommittedOnRegistration
TestE2EDesignPublishFailureIsPerGoal
TestE2EDesignUpdatePublishedAfterGoalDone
TestE2EMergeUpdatesIssueChecklist
TestRunControlAdmission`},
		{"Salvage patch content/availability is needed; fake Salvage is a stub", `
TestAttemptFailureKeepsTree
TestCompactionFailureFailsRun
TestE2ERetryWithUnavailableSalvagePatch`},
		{"Fails with fake merged continuation (internal_error / missing salvage); keep existing assertions", `
TestE2EProviderStopInMergedRound
TestMergedContinueKeepsReviewDispositions
TestMergedGateUnchangedRoundWithoutPassedGateRunsGate
TestProviderFailureAfterMergedGateContinue
TestRestartAfterMergedGateContinue`},
		{"Worktree/branch movement, ownership and inherited head inspection", `
TestInheritAmbiguousMovedTreePreparesFresh
TestInheritCarriesSameNumber
TestInheritDoneBeforePrepareResult
TestInheritFindsPreviousTree
TestInheritMergesMovedHead
TestInheritMoveCompletesAfterInterrupt
TestInheritRecordsSelectedHead
TestInheritRejectsBrokenOwner
TestInheritRejectsInheritedHead
TestInheritRejectsMismatchedHead
TestRestartHeadSyncRejectsMovedTree`},
		{"Line-level Git merge of the same file; fake merges whole files", `
TestLessonsReadFromBaseCommit
TestMergedGateIgnoresCandidateFile`},
		{"Real branch/reset, build VCS stamping or checkout behavior", `
TestE2ERebuildFollowsIntegrationWithoutRelease
TestRebuildBuildsWithoutVCSStamp`},
		{"Primary checkout synchronization observed by maestro", `TestMaestroReadsRemoteMain`},
		{"Agent watchTrace executes Git", `
TestE2EWatchRunDuringImplement
TestResetClosesOpenWatchRun
TestSettingsReloadBabysitter
TestWatchRunDurationCap`},
	}
}

func realGitReason(name string) string {
	groups := append(extraGitGroups(), realGitGroup{"Required representative/stage or task-to-main E2E (design 4-5)", requiredGitNames()})
	for _, group := range groups {
		for _, candidate := range strings.Fields(group.names) {
			if candidate == name {
				return group.reason
			}
		}
	}
	return ""
}
