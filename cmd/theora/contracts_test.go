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

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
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
	t.Run("FileProviderCacheTTL", caseFileProviderCacheTTL)
	t.Run("ScopedWindowSkipsOnlyThatModel", caseScopedWindowSkipsOnlyThatModel)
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
	t.Run("ArgumentsAndVersion", caseArgumentsAndVersion)
	t.Run("RunControlFlags", caseRunControlFlags)
}

func TestComparisonViews(t *testing.T) {
	t.Run("CompareAddRegistersInterleavedPairs", caseCompareAddRegistersInterleavedPairs)
	t.Run("CompareAddRejections", caseCompareAddRejections)
	t.Run("CompareProjection", caseCompareProjection)
	t.Run("CompareLaneCost", caseCompareLaneCost)
}

func caseCompareLaneCost(t *testing.T) {
	_, s, db := consoleCompareFixture(t, "lane-cost", "source/one")
	ctx := context.Background()
	compareSQL(t, db, "UPDATE tasks SET status='done',attempt=1 WHERE goal_id='theora-compare-lane-cost' AND id='p1-a'")
	parent, err := s.StartRun(ctx, store.Run{GoalID: "theora-compare-lane-cost", TaskID: "p1-a", Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, usage := range []store.Usage{{Input: 200, CachedInput: 50, Output: 20}, {Input: 300, CachedInput: 70, Output: 30}} {
		lane, err := s.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: parent, Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(2)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, lane, "succeeded", "", "", usage, compareAt(3)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.FinishRun(ctx, parent, "succeeded", "", "", store.Usage{Input: 100, CachedInput: 40, Output: 10}, compareAt(4)); err != nil {
		t.Fatal(err)
	}
	report, err := consoleCompareReport(ctx, s, "lane-cost", compareAt(100))
	if err != nil {
		t.Fatal(err)
	}
	summary := report["summary"].([]compareSummary)
	compareEqual(t, []any{summary[0].Arm, summary[0].N, summary[0].ImplementUncached, summary[0].ImplementOutput}, []any{"a", 1, 440, 60})
	compareEqual(t, []any{summary[1].Arm, summary[1].ImplementUncached, summary[1].ImplementOutput}, []any{"b", 0, 0})
	cell := report["pairs"].([]consoleRow)[0]["arms"].(consoleRow)["a"].(consoleRow)
	compareEqual(t, []any{cell["implement_uncached"], cell["implement_output"]}, []any{440, 60})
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
	t.Run("ConsoleDesignSourceScope", caseConsoleDesignSourceScope)
	t.Run("ConsoleDesignStartPathScope", checkDesignStartPathScope)
	t.Run("ConsoleDesignCompareScope", checkDesignCompareScope)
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
	t.Run("ConsoleExecutionWriteScope", caseConsoleExecutionWriteScope)
	t.Run("ExecutionResponseWithoutSnapshot", caseExecutionResponseWithoutSnapshot)
}

func TestConsoleGraph(t *testing.T) {
	t.Run("graphBrowser", graphBrowser)
	t.Run("ConsoleSnapshotGraphTasks", caseConsoleSnapshotGraphTasks)
}

func TestConsoleInbox(t *testing.T) {
	t.Run("ConsoleInboxDismiss", caseConsoleInboxDismiss)
	t.Run("InboxShowsRunRequest", caseInboxShowsRunRequest)
	t.Run("InboxShowsDesignReady", caseInboxShowsDesignReady)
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
	t.Run("ConsoleCacheSettings", caseConsoleCacheSettings)
}

func TestEngineParent(t *testing.T) {
	t.Run("hostingGitCases", hostingGitCases)
	t.Run("ExecutionColdStart", caseExecutionColdStart)
	t.Run("ExecutionActivation", caseExecutionActivation)
	t.Run("RunParentRefusesSecondParent", caseRunParentRefusesSecondParent)
	t.Run("ParentFailureWindowAndTaskSelection", caseParentFailureWindowAndTaskSelection)
	t.Run("RunHarnessFile", caseRunHarnessFile)
}

// A selected Theora harness that is not a readable regular file stops the run;
// the log reports which file the selected source uses.
func caseRunHarnessFile(t *testing.T) {
	project := t.TempDir()
	contracts := filepath.Join(t.TempDir(), "roles")
	if err := os.MkdirAll(contracts, 0700); err != nil {
		t.Fatal(err)
	}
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
		// The mode comes from os.Stat: opening a non-regular path first would
		// either wait for a writer (a FIFO) or report the open error instead.
		{"directory", directory, "", errRunHarnessUnreadable, directory, "not a regular file", "", ""},
		{"readable file", readable, "", nil, "", "", "theora", readable},
		{"project file wins", missing, "# project harness\n", nil, "", "", "project", projectHarness},
		{"empty value", "", "", errRunHarnessMissing, "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.RemoveAll(filepath.Join(project, ".theora")); err != nil {
				t.Fatal(err)
			}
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
			if err != nil {
				t.Fatal(err)
			}
			var record struct {
				Msg         string `json:"msg"`
				Harness     string `json:"harness"`
				HarnessFile string `json:"harness_file"`
			}
			if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record.Msg != "contracts" || record.Harness != tc.wantSource || record.HarnessFile != tc.wantFile {
				t.Fatalf("contracts log = %+v; want %q %q", record, tc.wantSource, tc.wantFile)
			}
		})
	}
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
	t.Run("ConsoleWriteSourceBoundary", caseConsoleWriteSourceBoundary)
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
	t.Run("HiveKeyQuotaSkipped", caseHiveKeyQuotaSkipped)
	t.Run("CoralKeyQuota", caseCoralKeyQuota)
	t.Run("QuotaPerAccount", caseQuotaPerAccount)
	t.Run("QuotaSkipsAccountDeletedDuringRefresh", caseQuotaSkipsAccountDeletedDuringRefresh)
}

func TestRetroControls(t *testing.T) {
	t.Run("ConsoleRetroSettings", caseConsoleRetroSettings)
	t.Run("ConsoleRetroRunNow", caseConsoleRetroRunNow)
	t.Run("ConsoleRetroInbox", caseConsoleRetroInbox)
	t.Run("RetroMetricsDuplicates", caseRetroMetricsDuplicates)
}

// caseRetroMetricsDuplicates reads both tree metrics from the current project
// tree; they appear in the table and the JSON, do not follow --since, and are
// zero (but present) on a tree without Go files.
func caseRetroMetricsDuplicates(t *testing.T) {
	dir, _ := projectStore(t)
	want := map[string]string{"dup_groups": "0.00", "dup_lines": "0.00"}
	checkRetroDuplicateRows(t, dir, want)

	body := func(name, value string) string {
		return "package p\n\nfunc " + name + "(target Target) int {\n\ttotal := target.Len\n\ttarget.Append(total)\n\ttotal += len(\"" + value + "\")\n\treturn target.Done(total)\n}\n"
	}
	writeTestFile(t, filepath.Join(dir, "core", "a", "a.go"), body("one", "first"))
	writeTestFile(t, filepath.Join(dir, "core", "b", "b.go"), body("two", "second"))
	checkRetroDuplicateRows(t, dir, map[string]string{"dup_groups": "1.00", "dup_lines": "6.00"})
}

func checkRetroDuplicateRows(t *testing.T, dir string, want map[string]string) {
	for _, args := range [][]string{{"retro", "metrics", "--json"}, {"retro", "metrics", "--since", "36h", "--json"}} {
		code, out, stderr := invoke(t, dir, args...)
		var got store.Metrics
		if code != 0 || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
		for name, value := range want {
			metric, ok := got.Values[name]
			if !ok || fmt.Sprintf("%.2f", metric.Value) != value || len(metric.Runs) != 0 {
				t.Fatalf("%v %s = %+v (present %v); want %s", args, name, metric, ok, value)
			}
		}
	}
	code, out, stderr := invoke(t, dir, "retro", "metrics")
	if code != 0 {
		t.Fatalf("table: %d %s", code, stderr)
	}
	found := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && want[fields[0]] != "" {
			found[fields[0]] = fields[1]
		}
	}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("table rows %v; want %v: %s", found, want, out)
	}
}

func TestSettingsReload(t *testing.T) {
	t.Run("SettingsReloadFileVersions", caseSettingsReloadFileVersions)
	t.Run("SettingsReloadInvalidJSON", caseSettingsReloadInvalidJSON)
	t.Run("SettingsReloadSingleRead", caseSettingsReloadSingleRead)
	t.Run("SettingsReloadCacheTTL", caseSettingsReloadCacheTTL)
}

// A reload publishes the file's Claude cache time and a rejected file publishes none.
func caseSettingsReloadCacheTTL(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"cache":{"claude_ttl":"5m"}}`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var applied []string
	r := newSettingsReader(cfg, quietLogger(), func(context.Context, string) (*codex.Client, error) {
		return nil, codex.ErrNotLoggedIn
	}).withCacheTTL(func(ttl string) { applied = append(applied, ttl) })
	for _, tc := range []struct {
		name string
		data string
		// want is the applied list, or nil for a rejected file that changes nothing.
		want []string
	}{
		{"unchanged file", `{"cache":{"claude_ttl":"5m"}}`, []string{"5m"}},
		{"invalid", `{"cache":{"claude_ttl":"2h"}}`, []string{"5m"}},
		{"changed", `{"cache":{"claude_ttl":"1h"}}`, []string{"5m", "1h"}},
		{"absent key", `{}`, []string{"5m", "1h", "1h"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, path, tc.data)
			s, err := r.reload(context.Background())
			rejected := tc.data == `{"cache":{"claude_ttl":"2h"}}`
			if (err != nil) != rejected || (s == nil) != rejected {
				t.Fatalf("reload = %v, %v", s, err)
			}
			if !reflect.DeepEqual(applied, tc.want) {
				t.Fatalf("applied %v; want %v", applied, tc.want)
			}
		})
	}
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
	t.Run("TelegramSettingsDuringSend", caseTelegramSettingsDuringSend)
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
