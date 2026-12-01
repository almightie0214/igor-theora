package main

import (
	"bytes"
	"context"

	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// A production wait stays long enough for a real browser, lock or screen; a test that checks its
// outcome runs the same wait shorter. The value is restored after the test's own goroutines join.
func shortenWait(t *testing.T, wait *time.Duration, short time.Duration) {
	saved := *wait
	*wait = short
	t.Cleanup(func() { *wait = saved })
}

func TestAccountProfiles(t *testing.T) {
	testHome(t)
	t.Run("AccountProfileRefresh", caseAccountProfileRefresh)
	t.Run("AccountProfileFailureKeepsFields", caseAccountProfileFailureKeepsFields)
}

func TestAccountSelection(t *testing.T) {
	testHome(t)
	t.Run("CoralChain", caseCoralChain)
	t.Run("JudgeAccountIsolation", caseJudgeAccountIsolation)
	t.Run("JudgeReadBoundary", caseJudgeReadBoundary)
	t.Run("JudgeReadJoin", caseJudgeReadJoin)
	t.Run("FileProviderSwitchesOnExhausted", caseFileProviderSwitchesOnExhausted)
	t.Run("FileProviderSwitchesOnRejected", caseFileProviderSwitchesOnRejected)
	t.Run("FailureCause", caseAccountFailureCause)
	t.Run("CreditOutcomePriority", caseCreditOutcomePriority)
	t.Run("CreditRecordedOnce", caseCreditRecordedOnce)
	t.Run("SwitchReason", caseAccountSwitchReason)
	t.Run("RequestRejectionScope", caseRequestRejectionScope)
	t.Run("FileProviderFallsToNextModel", caseFileProviderFallsToNextModel)
	t.Run("FileProviderDropsReasoningAfterSwitch", caseFileProviderDropsReasoningAfterSwitch)
	t.Run("FileProviderCacheTTL", caseFileProviderCacheTTL)
	t.Run("ScopedWindowSkipsOnlyThatModel", caseScopedWindowSkipsOnlyThatModel)
	t.Run("QuotaNoTargetWindows", caseQuotaNoTargetWindows)
	t.Run("QuotaNoTargetWithoutWindows", caseQuotaNoTargetWithoutWindows)
	t.Run("QuotaLastSelection", caseQuotaLastSelection)
	t.Run("QuotaAndExhaustedTargets", caseQuotaAndExhaustedTargets)
	t.Run("SkippedTargetsRecord", caseSkippedTargetsRecord)
	t.Run("WindowTooSmallStopsTheChain", func(t *testing.T) {
		for _, tc := range []struct {
			name          string
			window, needs int
			want          string
		}{
			{"second target too small", 100000, 500000, "context window too small: xai/second 100000"},
			{"second target fits", 100000, 50000, ""},
			{"unmeasured request is sent", 100000, 0, ""},
			{"unknown target window is sent", 0, 500000, ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasPrefix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "codex") {
						w.WriteHeader(429)
						fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
						return
					}
					if tc.want != "" {
						t.Error("the refused target received the request")
					}
					sendCompleted(w)
				}))
				defer srv.Close()
				p := newChainProvider(t, srv.URL)
				req := chainRequest()
				req.Fallback[0].ContextTokens, req.NeedsWindow = tc.window, tc.needs
				resp, err := p.Complete(context.Background(), req)
				if tc.want != "" && (err == nil || err.Error() != tc.want || resp.Tried != nil) ||
					tc.want == "" && (err != nil || resp.Status != "completed" || resp.Model != "second") {
					t.Fatalf("resp=%+v err=%v", resp, err)
				}
			})
		}
	})
}

func TestCLICommands(t *testing.T) {
	testHome(t)
	t.Run("ArgumentsAndVersion", caseArgumentsAndVersion)
	t.Run("HelpAndChatArguments", caseHelpAndChatArguments)
	t.Run("RunControlFlags", caseRunControlFlags)
	t.Run("GoalAddIsAllOrNothing", caseGoalAddIsAllOrNothing)
	t.Run("GoalAddGateRunnable", caseGoalAddGateRunnable)
	t.Run("TaskReopenArguments", func(t *testing.T) {
		dir := t.TempDir()
		for _, args := range [][]string{
			{"task", "reopen"}, {"task", "reopen", "g/t", "extra"},
			{"task", "reopen", "g/t", "--raw"}, {"task", "reopen", "g/t", "--attempt", "1"},
		} {
			if _, err := parseArguments(args, dir); err == nil {
				t.Fatal("accepted", args)
			}
		}
		a, err := parseArguments([]string{"task", "reopen", "g/t", "--project", "tree"}, dir)
		if err != nil || a.command != "task reopen" || a.project != filepath.Join(dir, "tree") || !reflect.DeepEqual(a.values, []string{"g/t"}) {
			t.Fatal(a, err)
		}
	})
}

func TestComparisonViews(t *testing.T) {
	testHome(t)
	t.Run("CompareAddRegistersInterleavedPairs", caseCompareAddRegistersInterleavedPairs)
	t.Run("CompareAddRejections", caseCompareAddRejections)
	t.Run("CompareArmSettings", caseCompareArmSettings)
	t.Run("CompareContractRejections", caseCompareContractRejections)
	t.Run("CompareTaskFields", caseCompareTaskFields)
	t.Run("ConsoleComparePlan", caseConsoleComparePlan)
	t.Run("CompareProjection", caseCompareProjection)
	t.Run("CompareLaneCost", caseCompareLaneCost)
}

func caseCompareLaneCost(t *testing.T) {
	testHome(t)
	_, s, db := consoleCompareFixture(t, "lane-cost", "G-1/T-1")
	ctx := context.Background()
	compareSQL(t, db, "UPDATE tasks SET status='done',attempt=1 WHERE goal_id='G-2' AND id='T-5'")
	parent, err := s.StartRun(ctx, store.Run{GoalID: "G-2", TaskID: "T-5", Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(1)})
	designOK(t, err)
	for _, usage := range []store.Usage{{Input: 200, CachedInput: 50, Output: 20}, {Input: 300, CachedInput: 70, Output: 30}} {
		lane, err := s.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: parent, Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(2)})
		designOK(t, err)
		appendUsageRow(t, s, lane, compareAt(3), usage)
		designOK(t, s.FinishRun(ctx, lane, "succeeded", "", "", compareAt(3)))
	}
	appendUsageRow(t, s, parent, compareAt(4), store.Usage{Input: 100, CachedInput: 40, Output: 10})
	designOK(t, s.FinishRun(ctx, parent, "succeeded", "", "", compareAt(4)))
	report, err := consoleCompareReport(ctx, s, "G-2", compareAt(100))
	designOK(t, err)
	summary := report["summary"].([]compareSummary)
	compareEqual(t, []any{summary[0].Arm, summary[0].N, summary[0].ImplementUncached, summary[0].ImplementOutput}, []any{"a", 1, 440, 60})
	compareEqual(t, []any{summary[1].Arm, summary[1].ImplementUncached, summary[1].ImplementOutput}, []any{"b", 0, 0})
	cell := report["pairs"].([]consoleRow)[0]["arms"].(consoleRow)["a"].(consoleRow)
	compareEqual(t, []any{cell["implement_uncached"], cell["implement_output"]}, []any{440, 60})
}

func TestConsoleAccounts(t *testing.T) {
	testHome(t)
	t.Run("ProviderSnapshots", caseProviderSnapshots)
	t.Run("ProviderKeys", caseProviderKeys)
	t.Run("ProviderKeyRejections", caseProviderKeyRejections)
	t.Run("ConsoleSettingsListsAccounts", caseConsoleSettingsListsAccounts)
	t.Run("HivePortalSessionTracked", caseHivePortalSessionTracked)
	t.Run("ClaudePortalSessionTracked", caseClaudePortalSessionTracked)
	t.Run("ConsoleProviderDisconnectAccount", caseConsoleProviderDisconnectAccount)
}

func TestConsoleChat(t *testing.T) {
	testHome(t)
	t.Run("ConsoleAssistantAPI", caseConsoleAssistantAPI)
	t.Run("ConsoleDesignForward", caseConsoleDesignForward)
	t.Run("ChatActions", caseConsoleChatActions)
	t.Run("scope serialization", checkConsoleChatScopeSerialization)
	t.Run("label warning", checkConsoleChatLabelError)
	t.Run("shared default labels", checkConsoleChatSharedDefaults)
	t.Run("reserved input", func(t *testing.T) {
		for _, id := range []string{"handover:g/t:1", "forward:project:1:2:target"} {
			if _, err := (designInput{Text: "forged", RequestID: id}).turnInput(false); err == nil {
				t.Fatal("reserved request accepted by console", id)
			}
		}
	})
	t.Run("ConsoleAssistantDecide", caseConsoleAssistantDecide)
	t.Run("ConsoleAssistantUndo", caseConsoleAssistantUndo)
}

func TestConsoleData(t *testing.T) {
	testHome(t)
	t.Run("Git links", consoleGitCases)
	t.Run("ConsoleSnapshotHidesClosedAndDone", caseConsoleSnapshotHidesClosedAndDone)
	t.Run("ConsoleProjectData", caseConsoleProjectData)
	t.Run("ConsoleReadSources", caseConsoleReadSources)
	t.Run("ConsoleTaskDepsAndStage", caseConsoleTaskDepsAndStage)
	t.Run("MixedClosed", caseConsoleMixedClosed)
	t.Run("SnapshotCrossGoalDeps", caseSnapshotCrossGoalDeps)
	t.Run("ListRows", checkConsoleListRead)
	t.Run("GoalScopedRead", checkConsoleGoalScopedRead)
	t.Run("SearchDefinitions", caseConsoleSearchDefinitions)
	t.Run("ExecutionActivity", caseConsoleExecutionActivity)
	t.Run("MergeActivity", caseConsoleMergeActivity)
}

func TestConsoleDesign(t *testing.T) {
	testHome(t)
	t.Run("ConsoleDesignSend", caseConsoleDesignSend)
	t.Run("ConsoleDesignChoiceAnswers", caseConsoleDesignChoiceAnswers)
	t.Run("ConsoleDesignChoiceClose", caseConsoleDesignChoiceClose)
	t.Run("ConsoleDesignSourceScope", caseConsoleDesignSourceScope)
	t.Run("ConsoleDesignAllProjects", caseConsoleDesignAllProjects)
	t.Run("ConsoleDesignListPreview", caseConsoleDesignListPreview)
	t.Run("ConsoleDesignStartPathScope", checkDesignStartPathScope)
	t.Run("ConsoleDesignCompareScope", checkDesignCompareScope)
	t.Run("ConsoleDesignAttachment", caseConsoleDesignAttachment)
	t.Run("ConsoleDesignRegisterLocks", caseConsoleDesignRegisterLocks)
	t.Run("ConsoleDesignStop", caseConsoleDesignStop)
	t.Run("ConsoleDesignDecision", caseConsoleDesignDecision)
	t.Run("StreamProjection", caseStreamProjection)
	t.Run("SendLife", caseDesignSendLife)
}

func TestConsoleEngine(t *testing.T) {
	testHome(t)
	t.Run("ParentUIContext", caseParentUIContext)
	t.Run("ConsoleEngineMenuStart", caseConsoleEngineMenuStart)
	t.Run("ConsoleEngineSignals", caseConsoleEngineSignals)
	t.Run("ConsoleEngineObservation", caseConsoleEngineObservation)
	t.Run("ConsoleComparison", caseConsoleComparison)
}

func TestConsoleExecution(t *testing.T) {
	testHome(t)
	t.Run("ConsoleExecutionScope", caseConsoleExecutionScope)
	t.Run("ConsoleExecutionWriteScope", caseConsoleExecutionWriteScope)
}

func TestConsoleGraph(t *testing.T) {
	testHome(t)
	t.Run("ConsoleSnapshotGraphTasks", caseConsoleSnapshotGraphTasks)
}

func TestConsoleInbox(t *testing.T) {
	testHome(t)
	t.Run("ConsoleInboxDismiss", caseConsoleInboxDismiss)
	t.Run("InboxShowsDesignReady", caseInboxShowsDesignReady)
	t.Run("EngineStopNames", consoleInboxScreenNames)
	t.Run("HumanQuestions", caseConsoleHumanQuestions)
}

func TestConsoleLog(t *testing.T) {
	testHome(t)
	t.Run("ConsoleLogSummaries", caseConsoleLogSummaries)
	t.Run("ServedSummary", caseConsoleServedSummary)
	t.Run("ServedProjection", caseConsoleServedProjection)
	t.Run("ConsoleLogEventDetail", caseConsoleLogEventDetail)
	t.Run("ConsoleLogFoldsMergedGate", caseConsoleLogFoldsMergedGate)
	t.Run("RefreshProjection", caseConsoleRefreshProjection)
	t.Run("SkippedNoteSummary", caseConsoleSkippedNoteSummary)
}

func caseConsoleRefreshProjection(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := contractContext(t)
	for _, tc := range []struct{ kind, payload string }{
		{"model_request", `{"Refresh":true,"Model":"m","Keep":3,"Append":[]}`},
		{"model_response", `{"Refresh":true,"Provider":"claude","Model":"m","Account":"claude","Usage":{"Input":100,"CachedInput":99,"Output":1,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Items":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"discarded"}]}]}`},
	} {
		designOK(t, s.AppendEvent(ctx, id, tc.kind, tc.payload, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	}
	projected, err := s.ScreenEvents(ctx, 0)
	if err != nil || len(projected) != 2 {
		t.Fatal(projected, err)
	}
	for _, event := range projected {
		row := consoleLogEvent(event)
		wantText := ""
		if event.Kind == "model_request" {
			wantText = "캐시 갱신"
		}
		if !reflect.DeepEqual([]any{row["refresh"], row["label"], row["text"]}, []any{true, "캐시 갱신", wantText}) {
			t.Fatal("screen projection lost Refresh", row)
		}
	}
	var runs []struct{ Events []consoleRow }
	designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/G-1/T-1")), &runs))
	if len(runs) != 1 || len(runs[0].Events) != 2 {
		t.Fatal(runs)
	}
	for _, event := range runs[0].Events {
		if event["refresh"] != true || event["label"] != "캐시 갱신" {
			t.Fatal("log API lost Refresh", event)
		}
	}
	if got := runs[0].Events[1]; !reflect.DeepEqual([]any{got["text"], got["usage"], got["usage_title"]}, []any{"", "입력 100 · 히트 99.0% · 재사용 — · 출력 1", "입력 100 · 캐시 읽기 99 · 직전 입력 0 (제공 여부 미확인) · 출력 1 · 히트 99.0% (캐시 읽기 / 전체 입력) · 재사용 — (캐시 읽기 / 직전 입력, 최대 100%) · 재사용: 비교 대상 아님"}) {
		t.Fatal("refresh response should show only usage", got)
	}
}

func TestConsoleMCP(t *testing.T) {
	testHome(t)
	t.Run("ConsoleMCPAddPreset", caseConsoleMCPAddPreset)
	t.Run("ConsoleMCPDirect", caseConsoleMCPDirect)
	t.Run("ConsoleMCPDamaged", caseConsoleMCPDamaged)
	t.Run("ConsoleMCPCredentialSnapshot", caseConsoleMCPCredentialSnapshot)
}

func TestConsoleModels(t *testing.T) {
	testHome(t)
	t.Run("ConsoleModelCapabilities", caseConsoleModelCapabilities)
	t.Run("RolesSaveRejectsUnknownWindow", caseRolesSaveRejectsUnknownWindow)
	t.Run("ConcurrentProviderLookups", caseConsoleModelsConcurrent)
	t.Run("ExpiredTokenRetry", caseConsoleModelsExpiredRetry)
}

func TestConsoleNavigation(t *testing.T) {
	testHome(t)
	t.Run("ConsoleTaskAddress", caseConsoleTaskAddress)
	t.Run("ConsoleAssetsOffline", caseConsoleAssetsOffline)
}

func TestConsoleQuota(t *testing.T) {
	testHome(t)
	t.Run("ConsoleQuotasReadStoreOnly", caseConsoleQuotasReadStoreOnly)
}

func TestConsoleScreen(t *testing.T) {
	testHome(t)
	t.Run("ScreenRowsOnlyChanged", caseScreenRowsOnlyChanged)
	t.Run("ScreenBoardReuse", caseScreenBoardReuse)
	t.Run("ScreenRunHeaders", caseScreenRunHeaders)
	t.Run("ScreenBaseFirst", caseScreenBaseFirst)
	t.Run("ScreenBaseGit", checkScreenBaseGit)
	t.Run("ScreenProjectEngine", caseScreenProjectEngine)
	t.Run("ScreenEngineFailure", caseScreenEngineFailure)
	t.Run("JudgeScreenAvailability", caseJudgeScreenAvailability)
	t.Run("JudgeScreenSettings", caseJudgeScreenSettings)
	t.Run("JudgeScreenSources", caseJudgeScreenSources)
	t.Run("JudgeScreenPCUsage", caseJudgeScreenPCUsage)
	t.Run("JudgeUsageNoAvailability", caseJudgeUsageNoAvailability)
	t.Run("JudgeScreenWrites", caseJudgeScreenWrites)
	t.Run("ScreenRemovedKeys", caseScreenRemovedKeys)
	t.Run("SendLife", caseScreenSendLife)
	t.Run("GzipFlush", caseScreenGzipFlush)
	t.Run("ScreenBaseCancel", caseScreenBaseCancel)
	t.Run("ScreenSourceClosing", caseScreenSourceClosing)
	t.Run("ScreenSourcesCancel", caseScreenSourcesCancel)
}

func TestConsoleSettings(t *testing.T) {
	testHome(t)
	t.Run("ConsoleRolesSaveAndConflict", caseConsoleRolesSaveAndConflict)
	t.Run("SaveLimitsKeepsOtherKeys", caseSaveLimitsKeepsOtherKeys)
	t.Run("ConsoleSharedSettingsWrite", caseConsoleSharedSettingsWrite)
}

func TestEngineParent(t *testing.T) {
	testHome(t)
	t.Run("hostingGitCases", hostingGitCases)
	t.Run("ExecutionColdStart", caseExecutionColdStart)
	t.Run("ExternalColdCandidate", caseExternalColdCandidate)
	t.Run("ReplacementAdmission", caseReplacementAdmission)
	t.Run("RunParentRefusesSecondParent", caseRunParentRefusesSecondParent)
	t.Run("RunHarnessFile", caseRunHarnessFile)
	t.Run("ChildMixedTickFailure", caseChildMixedTickFailure)
}

func caseRunHarnessFile(t *testing.T) {
	testHome(t)
	project := t.TempDir()
	contracts := filepath.Join(t.TempDir(), "roles")
	designOK(t, os.MkdirAll(contracts, 0700))
	readable := filepath.Join(t.TempDir(), "AGENTS.md")
	writeTestFile(t, readable, "# configured harness\n")
	directory := t.TempDir()
	missing := filepath.Join(directory, "missing.md")
	projectHarness := filepath.Join(project, ".theora", "AGENTS.md")
	for _, tc := range []struct {
		name, harness string
		projectText   string
		wantErr       error
		wantPath      string
		wantReason    string
		wantSource    string
		wantFile      string
	}{
		{"missing file", missing, "", errRunHarnessUnreadable, missing, "", "", ""},
		// The mode comes from os.Stat: opening a non-regular path first would wait on a FIFO or report the open error.
		{"directory", directory, "", errRunHarnessUnreadable, directory, "not a regular file", "", ""},
		{"readable file", readable, "", nil, "", "", "theora", readable},
		{"project cannot replace missing common file", missing, "# project rules\n", errRunHarnessUnreadable, missing, "", "", ""},
		{"project rules added", readable, "# project rules\n", nil, "", "", "theora", readable},
		{"empty value", "", "", errRunHarnessMissing, "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			designOK(t, os.RemoveAll(filepath.Join(project, ".theora")))
			if tc.projectText != "" {
				writeTestFile(t, projectHarness, tc.projectText)
			}
			var logs bytes.Buffer
			err := logContractSources(config.Project{Path: project, RoleContracts: contracts, HarnessContract: tc.harness}, slog.New(slog.NewJSONHandler(&logs, nil)))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || !runConfigurationError(err) || !strings.Contains(err.Error(), tc.wantPath) || !strings.Contains(err.Error(), tc.wantReason) {
					t.Fatalf("harness %q error = %v; want %v with %s", tc.harness, err, tc.wantErr, tc.wantPath)
				}
				if logs.Len() != 0 {
					t.Fatalf("refused harness %q logged %s", tc.harness, logs.String())
				}
				return
			}
			designOK(t, err)
			var record struct {
				Msg          string `json:"msg"`
				Harness      string `json:"harness"`
				HarnessFile  string `json:"harness_file"`
				ProjectRules string `json:"project_rules"`
			}
			designOK(t, json.Unmarshal(logs.Bytes(), &record))
			if record.Msg != "contracts" || record.Harness != tc.wantSource || record.HarnessFile != tc.wantFile || (record.ProjectRules == "project") != (tc.projectText != "") {
				t.Fatalf("contracts log = %+v; want %q %q", record, tc.wantSource, tc.wantFile)
			}
		})
	}
}

func TestEngineWake(t *testing.T) {
	testHome(t)
	t.Run("ProjectWakeIsolation", caseProjectWakeIsolation)
}

func TestExecutionRequests(t *testing.T) {
	testHome(t)
	t.Run("GoalPriority", caseExecutionPriorityRequests)
	t.Run("ExecutionCommandScopes", caseExecutionCommandScopes)
	t.Run("ExecutionComparisonCommands", caseExecutionComparisonCommands)
	t.Run("ComparisonStartOldDatabase", caseComparisonStartOldDatabase)
}

func TestGateCommand(t *testing.T) {
	testHome(t)
	t.Run("output", gateOutputCases)
	t.Run("gateGitCases", gateGitCases)
	t.Run("GateCommandWithoutFile", caseGateCommandWithoutFile)
	t.Run("GateChangedAndAll", caseGateChangedAndAll)
	t.Run("GateJUnitCleanup", caseGateJUnitCleanup)
	t.Run("GateCommandIgnoredKeys", caseGateCommandIgnoredKeys)
}

func TestGoalCommands(t *testing.T) {
	testHome(t)
	t.Run("GoalShowPrintsCard", caseGoalShowPrintsCard)
	t.Run("GoalShowReadOnly", caseGoalShowReadOnly)
	t.Run("GoalUpdateCommand", caseGoalUpdateCommand)
	t.Run("GoalCloseMarksRemainingTasks", caseGoalCloseMarksRemainingTasks)
	t.Run("GoalRevertRequests", caseGoalRevertRequests)
}

func TestHTTPBoundary(t *testing.T) {
	testHome(t)
	t.Run("UIRejectsForeignHost", caseUIRejectsForeignHost)
	t.Run("UIRejectsForeignOrigin", caseUIRejectsForeignOrigin)
	t.Run("UIWriteNeedsPost", caseUIWriteNeedsPost)
	t.Run("UIPostRejectsInvalidForms", caseUIPostRejectsInvalidForms)
	t.Run("ConsoleRoutesAndHeaders", caseConsoleRoutesAndHeaders)
	t.Run("ConsoleCompression", caseConsoleCompression)
	t.Run("ConsoleStaticRevalidation", caseConsoleStaticRevalidation)
	t.Run("ConsoleVersionedAssets", caseConsoleVersionedAssets)
	t.Run("ConsoleCompressionBodyRules", caseConsoleCompressionBodyRules)
	t.Run("ConsoleWritesRejectForeignOrigin", caseConsoleWritesRejectForeignOrigin)
	t.Run("ConsoleWriteSourceBoundary", caseConsoleWriteSourceBoundary)
	t.Run("ConsoleInspectSite", caseConsoleInspectSite)
}

func TestEmbedderSettings(t *testing.T) {
	testHome(t)
	t.Run("GoogleKey", caseEmbeddingGoogleKey)
	t.Run("CacheAndSettings", caseEmbeddingCache)
	t.Run("Snapshot", caseEmbeddingSnapshot)
}

func TestJudgeSettings(t *testing.T) {
	testHome(t)
	t.Run("ConsoleJudgeKey", caseConsoleJudgeKey)
	t.Run("GoogleJudge", caseGoogleJudge)
	t.Run("ChatJudge", caseChatJudge)
	t.Run("ChatAvailability", caseJudgeAvailability)
	t.Run("ChildStateChanges", caseJudgeChildStateChanges)
	t.Run("LiveSaveAvailability", caseJudgeLiveSaveAvailability)
	t.Run("CredentialRead", caseJudgeCredentialRead)
	t.Run("StoppedAvailability", caseJudgeStoppedAvailability)
	t.Run("AvailabilityFailure", caseJudgeAvailabilityFailure)
	t.Run("ChatCredentials", caseChatJudgeCredentials)
	t.Run("LocalJudgeKey", caseLocalJudgeKey)
	t.Run("SourceCosts", caseJudgeSourceCosts)
	t.Run("RunJudgeFailsOpen", caseRunJudgeFailsOpen)
}

func TestLogOutput(t *testing.T) {
	testHome(t)
	t.Run("LogAssemblesRequestRefs", caseLogAssemblesRequestRefs)
	t.Run("LogRejectsInvalidRequestRefs", caseLogRejectsInvalidRequestRefs)
	t.Run("LogInterleavesMergeAndGateEvents", caseLogInterleavesMergeAndGateEvents)
	t.Run("LogModelSkipSummary", caseLogModelSkipSummary)
}

func TestLoginAccounts(t *testing.T) {
	testHome(t)
	t.Run("ProviderRegistration", caseProviderRegistration)
	t.Run("CoralKey", caseCoralKey)
	t.Run("LoginAddsNextAccount", caseLoginAddsNextAccount)
	t.Run("LogoutAccountRemovesFileAndOrder", caseLogoutAccountRemovesFileAndOrder)
	t.Run("ScreenAccountChanges", caseJudgeScreenCLIAccounts)
	t.Run("AccountLoginFailureCleanup", caseAccountLoginFailureCleanup)
}

func TestProjectPrefix(t *testing.T) {
	testHome(t)
	t.Run("read", caseProjectPrefixRead)
	t.Run("write", caseProjectPrefixWrite)
	t.Run("stored", caseProjectPrefixStored)
	t.Run("add", caseProjectPrefixAdd)
	t.Run("format", caseProjectPrefixFormat)
	t.Run("edit", caseProjectPrefixEdit)
	t.Run("sources", caseProjectPrefixSources)
	t.Run("rules", caseProjectPrefixRules)
	t.Run("site", caseProjectPrefixSite)
}

func TestQuotaRefresh(t *testing.T) {
	testHome(t)
	t.Run("HiveKeyQuotaSkipped", caseHiveKeyQuotaSkipped)
	t.Run("CoralKeyQuota", caseCoralKeyQuota)
	t.Run("QuotaPerAccount", caseQuotaPerAccount)
	t.Run("CreditRecovery", caseCreditRecovery)
	t.Run("QuotaSkipsAccountDeletedDuringRefresh", caseQuotaSkipsAccountDeletedDuringRefresh)
	t.Run("HivePortalPoll", caseHivePortalPoll)
	t.Run("ClaudePortalPoll", caseClaudePortalPoll)
}

func TestRetroControls(t *testing.T) {
	testHome(t)
	t.Run("ConsoleRetroSettings", caseConsoleRetroSettings)
	t.Run("ConsoleRetroRunNow", caseConsoleRetroRunNow)
	t.Run("ConsoleRetroInbox", caseConsoleRetroInbox)
	t.Run("RetroMetricsDuplicates", caseRetroMetricsDuplicates)
}

func TestSettingsReload(t *testing.T) {
	testHome(t)
	t.Run("CompactionPercent", func(t *testing.T) {
		r, _ := settingsFile(t)
		for _, tc := range []struct {
			data string
			want int
		}{
			{`{}`, 50}, {`{"limits":{"compaction_percent":80}}`, 80},
			{`{"limits":{"compaction_percent":49}}`, 0}, {`{"limits":{"compaction_percent":96}}`, 0},
		} {
			putSettings(t, r, tc.data)
			s, version, err := r.reload(context.Background())
			if tc.want == 0 {
				if err == nil {
					t.Fatal("invalid percent published", s, err)
				}
			} else if err != nil || version == 0 || s.Limits.CompactionPercent != tc.want {
				t.Fatal("percent not passed to engine", s, err)
			}
		}
	})
	t.Run("IdleTimeout", func(t *testing.T) {
		r, _ := settingsFile(t)
		for _, tc := range []struct {
			data string
			want time.Duration
			bad  bool
		}{
			{`{}`, 30 * time.Minute, false},
			{`{"tools":{"run_idle_timeout":"45m"}}`, 45 * time.Minute, false},
			{`{"tools":{"run_idle_timeout":"0s"}}`, 45 * time.Minute, true},
		} {
			putSettings(t, r, tc.data)
			s, _, err := r.reload(context.Background())
			if tc.bad {
				if err == nil || r.current.RunIdleTimeout != tc.want {
					t.Fatalf("invalid reload: current=%v err=%v", r.current.RunIdleTimeout, err)
				}
			} else if err != nil || s.RunIdleTimeout != tc.want {
				t.Fatalf("idle timeout=%v err=%v", s.RunIdleTimeout, err)
			}
		}
	})
	t.Run("HumanWait", func(t *testing.T) {
		r, _ := settingsFile(t)
		for _, tc := range []struct {
			data string
			want time.Duration
			bad  bool
		}{
			{`{}`, 20 * time.Minute, false},
			{`{"limits":{"human_wait":"45m"}}`, 45 * time.Minute, false},
			{`{"limits":{"human_wait":"0s"}}`, 45 * time.Minute, true},
		} {
			putSettings(t, r, tc.data)
			s, _, err := r.reload(context.Background())
			if (err != nil) != tc.bad || s.Limits.HumanWait != tc.want || r.current.Limits.HumanWait != tc.want {
				t.Fatalf("human wait=%v current=%v error=%v", s.Limits.HumanWait, r.current.Limits.HumanWait, err)
			}
		}
	})
	t.Run("SettingsReloadFileVersions", caseSettingsReloadFileVersions)
	t.Run("JudgeSnapshot", caseSettingsReloadJudge)
	t.Run("SettingsReloadInvalidJSON", caseSettingsReloadInvalidJSON)
	t.Run("SettingsReloadSingleRead", caseSettingsReloadSingleRead)
	t.Run("SettingsReloadSharedFile", caseSettingsReloadSharedFile)
	t.Run("SettingsIgnoredKeysLogged", caseSettingsIgnoredKeysLogged)
}

func TestStatusOutput(t *testing.T) {
	testHome(t)
	t.Run("StatusReads", caseStatusReads)
	t.Run("statusGitCases", statusGitCases)
	t.Run("host-source", statusHostSource)
	t.Run("StatusHidesFinishedGoals", caseStatusHidesFinishedGoals)
	t.Run("StatusWithoutControlRow", caseStatusWithoutControlRow)
	t.Run("Observations", caseStatusObservations)
}

func TestTaskCommands(t *testing.T) {
	testHome(t)
	t.Run("TaskCommandsUseTransactionsWithoutFileLock", caseTaskCommandsUseTransactionsWithoutFileLock)
	t.Run("ReopenStates", caseTaskReopenStates)
	t.Run("TellCLIAndUI", caseTellCLIAndUI)
}

func TestUILifecycle(t *testing.T) {
	testHome(t)
	t.Run("shutdown", caseUIShutdown)
	t.Run("shutdown work", caseUIShutdownWork)
	t.Run("UIExitOnStateNotice", caseUIExitOnStateNotice)
	t.Run("ExternalInstalledRevision", caseExternalInstalledRevision)
	t.Run("UIExitStateDeadlineReset", caseUIExitStateDeadlineReset)
	t.Run("ConsoleEngineMenuRestart", caseConsoleEngineMenuRestart)
}

func TestUsageOutput(t *testing.T) {
	testHome(t)
	t.Run("UsageOutput", caseUsageOutput)
	t.Run("ChatUsage", caseChatUsage)
	t.Run("RetroMetricsCommand", caseRetroMetricsCommand)
	t.Run("RetroAttemptsCommand", caseRetroAttemptsCommand)
}

func caseStreamProjection(t *testing.T) {
	testHome(t)
	_, s, _, _ := writeConsole(t)
	ctx, at := context.Background(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "stream"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, turn, 0, run, at)
	designOK(t, err)
	// A connection that opens before the first preview, as every turn's does, still gets a list.
	empty, _, err := designStreamProjection(ctx, s, designStreamAddress{chat: chat, turn: turn, run: run, cursor: true})
	designOK(t, err)
	if data, err := json.Marshal(empty); err != nil || string(data) != "[]" {
		t.Fatal("empty projection", string(data), err)
	}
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
