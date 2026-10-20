package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestAccountProfiles(t *testing.T) {
	t.Run("AccountProfileRefresh", caseAccountProfileRefresh)
	t.Run("AccountProfileFailureKeepsFields", caseAccountProfileFailureKeepsFields)
}

func TestAccountSelection(t *testing.T) {
	t.Run("CoralChain", caseCoralChain)
	t.Run("FileProviderSwitchesOnExhausted", caseFileProviderSwitchesOnExhausted)
	t.Run("FileProviderSwitchesOnRejected", caseFileProviderSwitchesOnRejected)
	t.Run("FileProviderFallsToNextModel", caseFileProviderFallsToNextModel)
	t.Run("FileProviderDropsReasoningAfterSwitch", caseFileProviderDropsReasoningAfterSwitch)
	t.Run("ScopedWindowSkipsOnlyThatModel", caseScopedWindowSkipsOnlyThatModel)
}

func TestCLICommands(t *testing.T) {
	t.Run("ArgumentsAndVersion", caseArgumentsAndVersion)
	t.Run("RunControlFlags", caseRunControlFlags)
}

func TestComparisonViews(t *testing.T) {
	t.Run("CompareAddRegistersInterleavedPairs", caseCompareAddRegistersInterleavedPairs)
	t.Run("CompareAddRejections", caseCompareAddRejections)
	t.Run("CompareProjection", caseCompareProjection)
}

func TestConsoleAccounts(t *testing.T) {
	t.Run("ProviderSnapshots", caseProviderSnapshots)
	t.Run("ProviderKeys", caseProviderKeys)
	t.Run("ProviderKeyRejections", caseProviderKeyRejections)
	t.Run("ConsoleSettingsListsAccounts", caseConsoleSettingsListsAccounts)
	t.Run("ConsoleProviderDisconnectAccount", caseConsoleProviderDisconnectAccount)
}

func TestConsoleChat(t *testing.T) {
	t.Run("ConsoleAssistantAPI", caseConsoleAssistantAPI)
	t.Run("ChatActions", caseConsoleChatActions)
	t.Run("choice scope serialization", checkConsoleChatChoiceScope)
	t.Run("Telegram scope serialization", checkConsoleChatTelegramScope)
	t.Run("label warning", checkConsoleChatLabelError)
	t.Run("ChatDOM", func(t *testing.T) {
		runConsoleBrowser(t, consoleModuleDir(t, "console_chat_test.mjs", "rows_dom.mjs"), "console_chat_test.mjs")
	})
	t.Run("ConsoleAssistantDecide", caseConsoleAssistantDecide)
	t.Run("ConsoleAssistantUndo", caseConsoleAssistantUndo)
	t.Run("ConsoleAssistantDOM", caseConsoleAssistantDOM)
	t.Run("ConsoleAssistantSettingsInitialOffDOM", caseConsoleAssistantSettingsInitialOffDOM)
}

func TestConsoleData(t *testing.T) {
	t.Run("Git links", consoleGitCases)
	t.Run("ConsoleSnapshotHidesClosedAndDone", caseConsoleSnapshotHidesClosedAndDone)
	t.Run("ConsoleProjectData", caseConsoleProjectData)
	t.Run("ConsoleTaskDepsAndStage", caseConsoleTaskDepsAndStage)
	t.Run("SnapshotCrossGoalDeps", caseSnapshotCrossGoalDeps)
}

func TestConsoleDesign(t *testing.T) {
	t.Run("ConsoleDesignSend", caseConsoleDesignSend)
	t.Run("ConsoleDesignAttachment", caseConsoleDesignAttachment)
	t.Run("ConsoleDesignRegisterLocks", caseConsoleDesignRegisterLocks)
	t.Run("ConsoleDesignStop", caseConsoleDesignStop)
	t.Run("ConsoleDesignDecision", caseConsoleDesignDecision)
	t.Run("StreamProjection", caseStreamProjection)
	t.Run("ConsoleDesignContinuedLog", caseConsoleDesignContinuedLog)
}

func TestConsoleEngine(t *testing.T) {
	t.Run("ConsoleEngineMenuStart", caseConsoleEngineMenuStart)
	t.Run("ConsoleEngineMenuJS", caseConsoleEngineMenuJS)
	t.Run("ConsoleToastJS", caseConsoleToastJS)
}

func TestConsoleExecution(t *testing.T) {
	t.Run("executionBrowser", executionBrowser)
	t.Run("ConsoleExecutionScope", caseConsoleExecutionScope)
	t.Run("ExecutionResponseWithoutSnapshot", caseExecutionResponseWithoutSnapshot)
}

func TestConsoleGraph(t *testing.T) {
	t.Run("graphBrowser", graphBrowser)
	t.Run("ConsoleSnapshotGraphTasks", caseConsoleSnapshotGraphTasks)
}

func TestConsoleInbox(t *testing.T) {
	t.Run("ConsoleInboxDismiss", caseConsoleInboxDismiss)
	t.Run("InboxShowsRunRequest", caseInboxShowsRunRequest)
	t.Run("ConsoleInboxDropsResolvedMaestro", caseConsoleInboxDropsResolvedMaestro)
}

func TestConsoleLog(t *testing.T) {
	t.Run("ConsoleLogSummaries", caseConsoleLogSummaries)
	t.Run("ConsoleLogEventDetail", caseConsoleLogEventDetail)
	t.Run("ConsoleLogFoldsMergedGate", caseConsoleLogFoldsMergedGate)
}

func TestConsoleMCP(t *testing.T) {
	t.Run("ConsoleMCPAddPreset", caseConsoleMCPAddPreset)
	t.Run("ConsoleMCPDamaged", caseConsoleMCPDamaged)
	t.Run("ConsoleMCPCredentialSnapshot", caseConsoleMCPCredentialSnapshot)
	t.Run("ConsoleMCPDOM", caseConsoleMCPDOM)
}

func TestConsoleModels(t *testing.T) {
	t.Run("ConsoleModelCapabilities", caseConsoleModelCapabilities)
	t.Run("RolesSaveRejectsUnknownWindow", caseRolesSaveRejectsUnknownWindow)
}

func TestConsoleNavigation(t *testing.T) {
	t.Run("navigationBrowser", navigationBrowser)
	t.Run("ConsoleTaskAddress", caseConsoleTaskAddress)
	t.Run("ConsoleAssetsOffline", caseConsoleAssetsOffline)
}

func TestConsoleQuota(t *testing.T) {
	t.Run("ConsoleQuotasReadStoreOnly", caseConsoleQuotasReadStoreOnly)
	t.Run("ConsoleUsagePanelJS", caseConsoleUsagePanelJS)
}

func TestConsoleScreen(t *testing.T) {
	t.Run("rowsBrowser", rowsBrowser)
	t.Run("ScreenRowsOnlyChanged", caseScreenRowsOnlyChanged)
	t.Run("ScreenBaseFirst", caseScreenBaseFirst)
	t.Run("ScreenRemovedKeys", caseScreenRemovedKeys)
}

func TestConsoleSettings(t *testing.T) {
	t.Run("settingsBrowser", settingsBrowser)
	t.Run("ConsoleRolesSaveAndConflict", caseConsoleRolesSaveAndConflict)
	t.Run("SaveLimitsKeepsOtherKeys", caseSaveLimitsKeepsOtherKeys)
}

func TestEngineParent(t *testing.T) {
	t.Run("hostingGitCases", hostingGitCases)
	t.Run("ExecutionColdStart", caseExecutionColdStart)
	t.Run("ExecutionActivation", caseExecutionActivation)
	t.Run("RunParentRefusesSecondParent", caseRunParentRefusesSecondParent)
	t.Run("ParentFailureWindowAndTaskSelection", caseParentFailureWindowAndTaskSelection)
}

func TestEngineWake(t *testing.T) {
	t.Run("ProjectWakeIsolation", caseProjectWakeIsolation)
}

func TestExecutionRequests(t *testing.T) {
	t.Run("ExecutionCommandScopes", caseExecutionCommandScopes)
	t.Run("ExecutionRemovedCommands", caseExecutionRemovedCommands)
	t.Run("ExecutionComparisonCommands", caseExecutionComparisonCommands)
}

func TestGateCommand(t *testing.T) {
	t.Run("output", gateOutputCases)
	t.Run("gateGitCases", gateGitCases)
	t.Run("GateCommandWithoutFile", caseGateCommandWithoutFile)
}

func TestGoalCommands(t *testing.T) {
	t.Run("hosting", issueGitCases)
	t.Run("GoalAddIsAllOrNothing", caseGoalAddIsAllOrNothing)
	t.Run("GoalUpdateCommand", caseGoalUpdateCommand)
	t.Run("GoalCloseMarksRemainingTasks", caseGoalCloseMarksRemainingTasks)
	t.Run("GoalAddIssueFailureKeepsGoal", caseGoalAddIssueFailureKeepsGoal)
	t.Run("ConsoleGoalAddMatchesCLI", caseConsoleGoalAddMatchesCLI)
}

func TestHTTPBoundary(t *testing.T) {
	t.Run("UIRejectsForeignHost", caseUIRejectsForeignHost)
	t.Run("UIRejectsForeignOrigin", caseUIRejectsForeignOrigin)
	t.Run("UIWriteNeedsPost", caseUIWriteNeedsPost)
	t.Run("UIPostRejectsInvalidForms", caseUIPostRejectsInvalidForms)
	t.Run("ConsoleRoutesAndHeaders", caseConsoleRoutesAndHeaders)
	t.Run("ConsoleWritesRejectForeignOrigin", caseConsoleWritesRejectForeignOrigin)
}

func TestJudgeSettings(t *testing.T) {
	t.Run("ConsoleJudgeKey", caseConsoleJudgeKey)
	t.Run("RunJudgeFailsOpen", caseRunJudgeFailsOpen)
}

func TestLogOutput(t *testing.T) {
	t.Run("LogAssemblesRequestRefs", caseLogAssemblesRequestRefs)
	t.Run("LogRejectsInvalidRequestRefs", caseLogRejectsInvalidRequestRefs)
	t.Run("LogInterleavesMergeAndGateEvents", caseLogInterleavesMergeAndGateEvents)
}

func TestLoginAccounts(t *testing.T) {
	t.Run("ProviderRegistration", caseProviderRegistration)
	t.Run("CoralKey", caseCoralKey)
	t.Run("LoginAddsNextAccount", caseLoginAddsNextAccount)
	t.Run("LogoutAccountRemovesFileAndOrder", caseLogoutAccountRemovesFileAndOrder)
	t.Run("AccountLoginFailureCleanup", caseAccountLoginFailureCleanup)
}

func TestNumberArguments(t *testing.T) {
	t.Run("SeqArguments", caseSeqArguments)
	t.Run("SeqArgumentPrefersSlug", caseSeqArgumentPrefersSlug)
}

func TestQuotaRefresh(t *testing.T) {
	t.Run("CoralKeyQuota", caseCoralKeyQuota)
	t.Run("QuotaPerAccount", caseQuotaPerAccount)
	t.Run("QuotaSkipsAccountDeletedDuringRefresh", caseQuotaSkipsAccountDeletedDuringRefresh)
}

func TestRetroControls(t *testing.T) {
	t.Run("ConsoleRetroSettings", caseConsoleRetroSettings)
	t.Run("ConsoleRetroRunNow", caseConsoleRetroRunNow)
	t.Run("ConsoleRetroInbox", caseConsoleRetroInbox)
}

func TestSettingsReload(t *testing.T) {
	t.Run("SettingsReloadFileVersions", caseSettingsReloadFileVersions)
	t.Run("SettingsReloadInvalidJSON", caseSettingsReloadInvalidJSON)
	t.Run("SettingsReloadSingleRead", caseSettingsReloadSingleRead)
}

func TestStatusOutput(t *testing.T) {
	t.Run("statusGitCases", statusGitCases)
	t.Run("StatusHidesFinishedGoals", caseStatusHidesFinishedGoals)
	t.Run("MaestroDestinations", statusMaestroDestinations)
	t.Run("HistoricalMaestro", caseHistoricalMaestro)
}

func TestTaskCommands(t *testing.T) {
	t.Run("TaskApproveCommand", caseTaskApproveCommand)
	t.Run("TaskAnswerOnlyForNeedsInput", caseTaskAnswerOnlyForNeedsInput)
	t.Run("TaskCommandsUseTransactionsWithoutFileLock", caseTaskCommandsUseTransactionsWithoutFileLock)
	t.Run("TellCLIAndUI", caseTellCLIAndUI)
	t.Run("TaskGrantCommand", caseTaskGrantCommand)
}

func TestTelegramBinding(t *testing.T) {
	t.Run("TelegramBindOnlyPendingPrivateChat", caseTelegramBindOnlyPendingPrivateChat)
	t.Run("TelegramIgnoresOtherChats", caseTelegramIgnoresOtherChats)
	t.Run("TelegramConfigurationRoundTrip", caseTelegramConfigurationRoundTrip)
}

func TestTelegramConversation(t *testing.T) {
	t.Run("TelegramReplyAnswersTask", caseTelegramReplyAnswersTask)
	t.Run("TelegramFreeTextCreatesBriefing", caseTelegramFreeTextCreatesBriefing)
	t.Run("TelegramAssistantCards", caseTelegramAssistantCards)
}

func TestTelegramNotices(t *testing.T) {
	t.Run("TelegramNotifiesOnce", caseTelegramNotifiesOnce)
	t.Run("TelegramSeedsWithoutSending", caseTelegramSeedsWithoutSending)
	t.Run("TelegramWaitsForMaestroHandover", caseTelegramWaitsForMaestroHandover)
}

func TestUILifecycle(t *testing.T) {
	t.Run("restartBrowser", restartBrowser)
	t.Run("UIExitOnStateNotice", caseUIExitOnStateNotice)
	t.Run("UIExitStateDeadlineReset", caseUIExitStateDeadlineReset)
	t.Run("ConsoleEngineMenuRestart", caseConsoleEngineMenuRestart)
}

func TestUsageOutput(t *testing.T) {
	t.Run("UsageOutput", caseUsageOutput)
	t.Run("RetroMetricsCommand", caseRetroMetricsCommand)
	t.Run("RetroAttemptsCommand", caseRetroAttemptsCommand)
}

func caseStreamProjection(t *testing.T) {
	_, s, _, _ := writeConsole(t)
	ctx, at := context.Background(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "stream"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, turn, 0, run, at)
	designOK(t, err)
	for _, kind := range []string{"tool_call", "tool_result"} {
		designOK(t, s.AppendEvent(ctx, run, kind, `{"call_id":"call","name":"read_file","arguments":"private","output":"private"}`, at))
	}
	for _, event := range []store.DesignStreamEvent{
		{Request: 1, Attempt: 1, Item: 0, Kind: "commentary", Op: "begin"},
		{Request: 1, Attempt: 1, Item: 0, Kind: "commentary", Op: "append", Text: "first"},
		{Request: 1, Attempt: 1, Item: 0, Kind: "commentary", Op: "end"},
		{Request: 2, Attempt: 1, Item: 0, Kind: "commentary", Op: "begin"},
		{Request: 2, Attempt: 1, Item: 0, Kind: "commentary", Op: "append", Text: "discard"},
		{Request: 2, Attempt: 1, Item: 0, Kind: "commentary", Op: "reset"},
		{Request: 2, Attempt: 2, Item: 0, Kind: "commentary", Op: "begin"},
		{Request: 2, Attempt: 2, Item: 0, Kind: "commentary", Op: "append", Text: "second"},
	} {
		data, err := json.Marshal(map[string]any{"design_stream": event})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, run, "note", string(data), at))
	}
	items, cursor, err := designStreamProjection(ctx, s, designStreamAddress{chat: chat, turn: turn, run: run})
	designOK(t, err)
	var texts []string
	for _, item := range items {
		if item.Kind != "commentary" {
			t.Fatal("non-text projection", items)
		}
		texts = append(texts, item.Text)
	}
	if !reflect.DeepEqual(texts, []string{"first", "second"}) || items[0].Op != "end" || cursor != items[1].Seq {
		t.Fatal(items, cursor)
	}
}
