package main

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	t.Run("RefreshPinnedAccount", caseRefreshPinnedAccount)
	t.Run("RefreshOtherProviders", caseRefreshOtherProviders)
	t.Run("RefreshSkipped", caseRefreshSkipped)
	t.Run("RefreshOutcomes", caseRefreshOutcomes)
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

func cacheRefreshProvider(t *testing.T, handler http.HandlerFunc) (*fileProvider, codex.Request, *[]codex.Request) {
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	p := newAccountProvider(t, "claude", srv.URL)
	var sent []codex.Request
	for _, file := range p.files {
		if file.auth == nil {
			continue
		}
		opts := providerOptions("claude", file.auth)
		opts.URL, opts.QuotaURL, opts.TokenURL, opts.Now = srv.URL+"/model", srv.URL+"/quota", srv.URL+"/token", p.now
		encode := opts.Encode
		opts.Encode = func(req codex.Request) ([]byte, error) {
			sent = append(sent, req)
			return encode(req)
		}
		file.current = codex.NewClient(file.auth, opts)
	}
	req := cacheTTLRequest("claude")
	req.Effort, req.ServiceTier, req.Refresh, req.CacheTTL = "low", "default", true, "5m"
	req.Fallback = []codex.Target{{Provider: "claude", Model: "other-model", Effort: "high"}}
	return p, req, &sent
}

func cacheRefreshReply(w http.ResponseWriter, stop string) {
	fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"refresh\",\"usage\":{\"input_tokens\":2}}}\n\n")
	fmt.Fprintf(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":%q},\"usage\":{\"output_tokens\":1}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", stop)
}

func caseRefreshPinnedAccount(t *testing.T) {
	var calls []string
	p, req, sent := cacheRefreshProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Header.Get("Authorization"))
		cacheRefreshReply(w, "max_tokens")
	})
	writeProviderOrder(t, p, `{"claude":["claude-2","claude"]}`, p.now())
	req.Refresh = false
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || !reflect.DeepEqual([]string{resp.Account, resp.Effort, resp.ServiceTier, resp.CacheTTL}, []string{"claude-2", "low", "default", "5m"}) {
		t.Fatal(resp, err)
	}
	before := readFileString(t, p.statePath)
	writeProviderOrder(t, p, `{"claude":["claude","claude-2"]}`, p.now().Add(time.Second))
	req.Refresh = true
	req.Items = append(req.Items, codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","id":"rs_codex","encrypted_content":"private"}`)})
	resp, err = p.Complete(contractContext(t), req)
	if err != nil || !reflect.DeepEqual([]any{resp.Account, resp.Model, resp.Effort, resp.ServiceTier, resp.CacheTTL, resp.Refresh, len(resp.Tried)}, []any{"claude-2", req.Model, req.Effort, req.ServiceTier, req.CacheTTL, true, 0}) {
		t.Fatal(resp, err)
	}
	if len(calls) != 2 || calls[0] != calls[1] || len(*sent) != 2 {
		t.Fatal("refresh did not use the last account", calls, *sent)
	}
	got := (*sent)[1]
	if !reflect.DeepEqual([]any{got.Model, got.Effort, got.ServiceTier, got.CacheTTL, len(got.Items)}, []any{req.Model, req.Effort, req.ServiceTier, "5m", len(req.Items) - 1}) {
		t.Fatal("refresh changed request values or skipped reasoning filtering", got)
	}
	if readFileString(t, p.statePath) != before {
		t.Fatal("refresh changed the saved account record")
	}
}

func caseRefreshSkipped(t *testing.T) {
	for _, name := range []string{"missing", "rejected", "exhausted", "provider", "model", "quota"} {
		t.Run(name, func(t *testing.T) {
			p, req, sent := cacheRefreshProvider(t, func(w http.ResponseWriter, r *http.Request) { t.Error("skipped refresh reached HTTP") })
			p.state.CacheKeys[req.CacheKey] = accountCache{Account: "claude-2", Model: req.Model, At: p.now()}
			switch name {
			case "missing":
				delete(p.state.CacheKeys, req.CacheKey)
				req.Provider, req.Model = "", ""
			case "rejected", "exhausted":
				p.state.Accounts["claude-2"] = accountState{State: name}
			case "provider":
				p.state.CacheKeys[req.CacheKey] = accountCache{Account: "codex", Model: req.Model}
			case "model":
				req.Model = "different"
			case "quota":
				p.quotas["claude-2"] = codex.Quota{Windows: []codex.QuotaWindow{{Label: "5h", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)}}}
			}
			p.saveAccountState()
			before := readFileString(t, p.statePath)
			resp, err := p.Complete(contractContext(t), req)
			if !errors.Is(err, codex.ErrRefreshSkipped) || len(*sent) != 0 || len(resp.Tried) != 0 || readFileString(t, p.statePath) != before {
				t.Fatal(resp, err, *sent)
			}
		})
	}
}

func caseRefreshOutcomes(t *testing.T) {
	for _, name := range []string{"success", "failed", "unsupported", "quota"} {
		wantError := name != "success" && name != "failed"
		t.Run(name, func(t *testing.T) {
			calls := 0
			p, req, _ := cacheRefreshProvider(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/model" {
					t.Error("refresh queried quota or tokens", r.URL.Path)
				}
				w.Header().Set("anthropic-ratelimit-unified-5h-utilization", "0.42")
				w.Header().Set("anthropic-ratelimit-unified-5h-reset", "1893459600")
				switch name {
				case "unsupported":
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":{"message":"model is not supported"}}`)
				case "quota":
					w.Header().Set("anthropic-ratelimit-unified-5h-utilization", "1")
					w.WriteHeader(429)
					fmt.Fprint(w, `{"error":{"type":"rate_limit_error","message":"usage limit"}}`)
				case "failed":
					cacheRefreshReply(w, "refusal")
				default:
					cacheRefreshReply(w, "max_tokens")
				}
			})
			_, s := projectStore(t)
			p.useStore(contractContext(t), s)
			p.state.CacheKeys[req.CacheKey] = accountCache{Account: "claude-2", Model: req.Model, Accounts: map[string]string{}, At: p.now()}
			req.Items = append(req.Items, codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"thought","signature":"signed"}`)})
			p.state.Accounts["claude"] = accountState{State: "active"}
			p.saveAccountState()
			before := readFileString(t, p.statePath)
			resp, err := p.Complete(contractContext(t), req)
			if (err != nil) != wantError || name == "failed" && resp.Status != "failed" {
				t.Fatal(resp, err)
			}
			if calls != 1 || len(resp.Tried) != 0 || readFileString(t, p.statePath) != before || p.state.Accounts["claude-2"].State != "" {
				t.Fatal("refresh changed account selection or state", calls, resp, p.state)
			}
			if name == "unsupported" {
				return
			}
			rows, readErr := s.Quotas(contractContext(t))
			want := 42.0
			if name == "quota" {
				want = 100
			}
			if readErr != nil || len(rows) != 1 || rows[0].Provider != "claude-2" || len(rows[0].Windows) != 1 || rows[0].Windows[0].UsedPercent != want {
				t.Fatal("refresh quota headers were not saved", rows, readErr)
			}
		})
	}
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
	designOK(t, err)
	for _, usage := range []store.Usage{{Input: 200, CachedInput: 50, Output: 20}, {Input: 300, CachedInput: 70, Output: 30}} {
		lane, err := s.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: parent, Attempt: 1, Round: 1, Stage: "implement", StartedAt: compareAt(2)})
		designOK(t, err)
		designOK(t, s.FinishRun(ctx, lane, "succeeded", "", "", usage, compareAt(3)))
	}
	designOK(t, s.FinishRun(ctx, parent, "succeeded", "", "", store.Usage{Input: 100, CachedInput: 40, Output: 10}, compareAt(4)))
	report, err := consoleCompareReport(ctx, s, "lane-cost", compareAt(100))
	designOK(t, err)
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
	t.Run("HivePortalSessionTracked", caseHivePortalSessionTracked)
	t.Run("ClaudePortalSessionTracked", caseClaudePortalSessionTracked)
	t.Run("ConsoleProviderDisconnectAccount", caseConsoleProviderDisconnectAccount)
}

func TestConsoleChat(t *testing.T) {
	t.Run("ConsoleAssistantAPI", caseConsoleAssistantAPI)
	t.Run("ChatActions", caseConsoleChatActions)
	t.Run("choice scope serialization", checkConsoleChatChoiceScope)
	t.Run("Telegram scope serialization", checkConsoleChatTelegramScope)
	t.Run("label warning", checkConsoleChatLabelError)
	t.Run("shared default labels", checkConsoleChatSharedDefaults)
	t.Run("ChatDOM", func(t *testing.T) {
		runConsoleBrowser(t, consoleModuleDir(t, "console_chat_test.mjs", "rows_dom.mjs", "console_dom_fixture.mjs"), "console_chat_test.mjs")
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
	t.Run("ConsoleDesignChoiceFiles", caseConsoleDesignChoiceFiles)
	t.Run("ConsoleDesignSourceScope", caseConsoleDesignSourceScope)
	t.Run("ConsoleDesignAllProjects", caseConsoleDesignAllProjects)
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
	t.Run("ConsoleEngineSignals", caseConsoleEngineSignals)
	t.Run("ConsoleEngineObservation", caseConsoleEngineObservation)
	t.Run("ConsoleComparison", caseConsoleComparison)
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
	t.Run("ConsoleRetroStart", caseConsoleRetroStart)
	t.Run("ConsoleInboxDismiss", caseConsoleInboxDismiss)
	t.Run("InboxShowsRunRequest", caseInboxShowsRunRequest)
	t.Run("InboxShowsDesignReady", caseInboxShowsDesignReady)
	t.Run("ConsoleInboxDropsResolvedMaestro", caseConsoleInboxDropsResolvedMaestro)
}

func TestConsoleLog(t *testing.T) {
	t.Run("ConsoleLogSummaries", caseConsoleLogSummaries)
	t.Run("ConsoleLogEventDetail", caseConsoleLogEventDetail)
	t.Run("ConsoleLogFoldsMergedGate", caseConsoleLogFoldsMergedGate)
	t.Run("RefreshProjection", caseConsoleRefreshProjection)
}

func caseConsoleRefreshProjection(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := contractContext(t)
	for _, tc := range []struct{ kind, payload string }{
		{"model_request", `{"Refresh":true,"Model":"m","Keep":3,"Append":[]}`},
		{"model_response", `{"Refresh":true,"Provider":"claude","Model":"m","Account":"claude","Usage":{"Input":100,"CachedInput":99,"Output":1},"Items":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"discarded"}]}]}`},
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
	designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t")), &runs))
	if len(runs) != 1 || len(runs[0].Events) != 2 {
		t.Fatal(runs)
	}
	for _, event := range runs[0].Events {
		if event["refresh"] != true || event["label"] != "캐시 갱신" {
			t.Fatal("log API lost Refresh", event)
		}
	}
	if got := runs[0].Events[1]; !reflect.DeepEqual([]any{got["text"], got["usage"], got["usage_title"]}, []any{"", "100 · 출력 1", "입력 100 · 캐시 읽기 99 · 출력 1"}) {
		t.Fatal("refresh response should show only usage", got)
	}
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
	t.Run("ScreenProjectEngine", caseScreenProjectEngine)
	t.Run("ScreenEngineFailure", caseScreenEngineFailure)
	t.Run("ScreenRemovedKeys", caseScreenRemovedKeys)
	t.Run("ScreenSharedProviderAccounts", caseScreenSharedProviderAccounts)
}

func caseScreenSharedProviderAccounts(t *testing.T) {
	dir, s := projectStore(t)
	shared := t.TempDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{}`)
	writeTestFile(t, filepath.Join(shared, "codex-auth.json"), `{"access_token":"shared-token","refresh_token":"shared-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	writeTestFile(t, projectConfigPath(dir), sharedOwnSettings(t, shared))
	if _, err := os.Lstat(filepath.Join(dir, ".theora", "config", "codex-auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the fixture wrote the project's own account", err)
	}
	data, err := consoleSnapshot(context.Background(), s, dir)
	designOK(t, err)
	connected := map[string]bool{}
	for _, row := range data.Providers {
		connected[row["id"].(string)] = row["connected"].(bool)
	}
	if !connected["codex"] {
		t.Fatal("the shared account did not mark the provider connected", data.Providers)
	}
	if connected["claude"] || connected["xai"] {
		t.Fatal("a provider with no account was marked connected", data.Providers)
	}
}

func TestConsoleSettings(t *testing.T) {
	t.Run("settingsBrowser", settingsBrowser)
	t.Run("ConsoleRolesSaveAndConflict", caseConsoleRolesSaveAndConflict)
	t.Run("SaveLimitsKeepsOtherKeys", caseSaveLimitsKeepsOtherKeys)
	t.Run("ConsoleCacheSettings", caseConsoleCacheSettings)
	t.Run("CacheModelRows", caseCacheModelRows)
	t.Run("CacheEffects", caseCacheEffects)
	t.Run("ConsoleSharedSettingsWrite", caseConsoleSharedSettingsWrite)
}

func caseCacheModelRows(t *testing.T) {
	_, s, _, h := cacheConsole(t)
	ref := seedTask(t, s)
	ctx := contractContext(t)
	oldAt := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	newAt := oldAt.Add(24 * time.Hour)
	for _, sample := range []struct {
		at      time.Time
		payload string
	}{
		{oldAt, `{"Provider":"claude","Model":"old","Cache":{"Result":"prefix","TTL":"1h"}}`},
		{newAt, `{"Provider":"claude","Model":"new","Cache":{"Add":{"input":0,"cached":0,"write":0}}}`},
	} {
		id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: sample.at})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, id, "model_response", sample.payload, sample.at))
		report := cacheReadReport(t, h, "")
		if sample.at.Equal(oldAt) {
			if report["since"] != nil || len(report["rows"].([]any)) != 0 {
				t.Fatal("cost-free rows entered model statistics", report)
			}
			continue
		}
		rows := report["rows"].([]any)
		if report["since"] != newAt.Format(time.RFC3339) || len(rows) != 1 {
			t.Fatal("old rows affected model statistics", report)
		}
		row := rows[0].(map[string]any)
		if row["provider"] != "claude" || row["model"] != "new" || !reflect.DeepEqual(row["counts"], map[string]any{"input": float64(0), "cached": float64(0), "write": float64(0)}) {
			t.Fatal("unjudged cost row was not passed through", row)
		}
	}
}

func caseConsoleSharedSettingsWrite(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	shared := t.TempDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{"limits":{"max_attempts":7},"cache":{"keep_alive":{"claude":false}}}`)
	writeTestFile(t, projectConfigPath(dir), sharedOwnSettings(t, shared))
	ownBefore := readFileString(t, projectConfigPath(dir))
	c.wakeEngine = func(project, address string) {
		if project != c.home {
			t.Error("wake went to another project", project)
		}
	}
	settings, err := consoleSettings(dir)
	designOK(t, err)
	sharedBytes, err := os.ReadFile(filepath.Join(shared, "theora.json"))
	designOK(t, err)
	if settings["revision"] != fmt.Sprintf("%x", sha256.Sum256(sharedBytes)) || settings["limits"].(consoleRow)["max_parallel_tasks"] != 2 {
		t.Fatal(settings)
	}
	for _, save := range []struct{ path, body string }{
		{"/settings/limits", `{"max_parallel_tasks":4,"compaction_percent":80}`},
		{"/settings/cache", `{"keep_alive":{"claude":true,"xai":true}}`},
	} {
		if r := consolePost(h, save.path, save.body); r.Code != 200 {
			t.Fatal(save.path, r.Code, r.Body)
		}
	}
	cfg, err := config.Load(projectConfigPath(dir))
	if err != nil || cfg.Limits.MaxParallelTasks != 4 || !cfg.Cache.Enabled("claude") || !cfg.Cache.Enabled("xai") || cfg.Limits.MaxAttempts != 7 {
		t.Fatal("shared file did not take the saves", cfg, err)
	}
	if readFileString(t, projectConfigPath(dir)) != ownBefore {
		t.Fatal("the console project's own file changed")
	}
}

func sharedOwnSettings(t *testing.T, shared string) string {
	data, err := json.Marshal(map[string]any{"project": map[string]string{
		"branch":           "main",
		"role_contracts":   config.DefaultRoles(shared),
		"harness_contract": config.DefaultHarness(),
		"settings":         shared,
	}})
	designOK(t, err)
	return string(data)
}

func caseProjectAddSharedSettings(t *testing.T) {
	projectHome(t)
	shared := t.TempDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{"limits":{"max_attempts":7}}`)
	owner := t.TempDir()
	writeTestFile(t, projectConfigPath(owner), sharedOwnSettings(t, shared))

	sharedDir, out := addFrom(t, owner)
	checkSharedAddSettings(t, sharedDir, shared, out)

	// A cwd that holds no settings is not a Theora project.
	plain, out := addFrom(t, t.TempDir())
	whole, err := config.Load(projectConfigPath(plain))
	if err != nil || whole.Project.Settings != "" || whole.Limits.MaxParallelTasks == 0 || whole.Roles.Implementer.Provider == "" {
		t.Fatal("basic add lost the default settings", whole, err)
	}
	if strings.Contains(readFileString(t, projectConfigPath(plain)), `"settings"`) {
		t.Fatal("basic add wrote the shared-settings key", out)
	}
	checkProjectDatabase(t, sharedDir)
	checkProjectDatabase(t, plain)
	if registry, err := projectRegistryRead(); err != nil || len(registry.Projects) != 2 {
		t.Fatal(registry, err)
	}
}

func checkSharedAddSettings(t *testing.T, dir, shared, out string) {
	own := readFileString(t, projectConfigPath(dir))
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(own), &fields); err != nil {
		t.Fatal(err, own, out)
	}
	if len(fields) != 1 || fields["project"] == nil {
		t.Fatal("shared add did not write project alone", own)
	}
	cfg, err := config.Load(projectConfigPath(dir))
	if err != nil || cfg.Project.Settings != shared || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	if len(cfg.Unknown) != 0 || cfg.Limits.MaxAttempts != 7 {
		t.Fatal("shared settings were not read", cfg)
	}
}

func addFrom(t *testing.T, cwd string) (string, string) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, cwd, &out, projectStubInspect(t, dir, &projectStub{}), stalledClone())
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	return dir, out.String()
}

func TestEngineParent(t *testing.T) {
	t.Run("hostingGitCases", hostingGitCases)
	t.Run("ExecutionColdStart", caseExecutionColdStart)
	t.Run("ExecutionActivation", caseExecutionActivation)
	t.Run("ReplacementStartup", caseReplacementStartup)
	t.Run("ReplacementAdmission", caseReplacementAdmission)
	t.Run("ReplacementWire", caseReplacementWire)
	t.Run("RunParentRefusesSecondParent", caseRunParentRefusesSecondParent)
	t.Run("ParentFailureWindowAndTaskSelection", caseParentFailureWindowAndTaskSelection)
	t.Run("RunHarnessFile", caseRunHarnessFile)
}

func caseRunHarnessFile(t *testing.T) {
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
		{"project file wins", missing, "# project harness\n", nil, "", "", "project", projectHarness},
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
				Msg         string `json:"msg"`
				Harness     string `json:"harness"`
				HarnessFile string `json:"harness_file"`
			}
			designOK(t, json.Unmarshal(logs.Bytes(), &record))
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
	t.Run("GoalPriority", caseExecutionPriorityRequests)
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
	t.Run("GoalShowPrintsCard", caseGoalShowPrintsCard)
	t.Run("GoalShowReadOnly", caseGoalShowReadOnly)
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
	t.Run("ConsoleInspectSite", caseConsoleInspectSite)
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

func TestProjectPrefix(t *testing.T) {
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
	t.Run("HiveKeyQuotaSkipped", caseHiveKeyQuotaSkipped)
	t.Run("CoralKeyQuota", caseCoralKeyQuota)
	t.Run("QuotaPerAccount", caseQuotaPerAccount)
	t.Run("QuotaSkipsAccountDeletedDuringRefresh", caseQuotaSkipsAccountDeletedDuringRefresh)
	t.Run("HivePortalPoll", caseHivePortalPoll)
	t.Run("ClaudePortalPoll", caseClaudePortalPoll)
}

func TestRetroControls(t *testing.T) {
	t.Run("ConsoleRetroSettings", caseConsoleRetroSettings)
	t.Run("ConsoleRetroRunNow", caseConsoleRetroRunNow)
	t.Run("ConsoleRetroInbox", caseConsoleRetroInbox)
	t.Run("RetroMetricsDuplicates", caseRetroMetricsDuplicates)
}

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
			s, err := r.reload(context.Background())
			if tc.want == 0 {
				if err == nil || s != nil {
					t.Fatal("invalid percent published", s, err)
				}
			} else if err != nil || s == nil || s.Limits.CompactionPercent != tc.want {
				t.Fatal("percent not passed to engine", s, err)
			}
		}
	})
	t.Run("SettingsReloadFileVersions", caseSettingsReloadFileVersions)
	t.Run("SettingsReloadInvalidJSON", caseSettingsReloadInvalidJSON)
	t.Run("SettingsReloadSingleRead", caseSettingsReloadSingleRead)
	t.Run("SettingsReloadKeepAlive", caseSettingsReloadKeepAlive)
	t.Run("SettingsReloadSharedFile", caseSettingsReloadSharedFile)
}

func caseSettingsReloadKeepAlive(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"cache":{"keep_alive":{"claude":false}}}`)
	cfg, err := config.Load(path)
	designOK(t, err)
	p := newFileProvider(t.TempDir(), quietLogger())
	r := newSettingsReader(cfg, quietLogger(), func(context.Context, string) (*codex.Client, error) {
		return nil, codex.ErrNotLoggedIn
	}).withKeepAlive(p.setKeepAlive)
	for _, tc := range []struct {
		name        string
		data        string
		claude, xai bool
	}{
		{"unchanged file", `{"cache":{"keep_alive":{"claude":false}}}`, false, false},
		{"invalid", `{"cache":{"keep_alive":{"xai":null}}}`, false, false},
		{"changed", `{"cache":{"keep_alive":{"claude":false,"xai":true}}}`, false, true},
		{"absent key", `{}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, path, tc.data)
			s, err := r.reload(context.Background())
			rejected := tc.name == "invalid"
			if (err != nil) != rejected || (s == nil) != rejected {
				t.Fatalf("reload = %v, %v", s, err)
			}
			if p.keepAlive("claude") != tc.claude || p.keepAlive("xai") != tc.xai {
				t.Fatalf("keep alive claude=%v xai=%v", p.keepAlive("claude"), p.keepAlive("xai"))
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
	t.Run("TelegramAssistantSharedSettings", caseTelegramAssistantSharedSettings)
}

func TestTelegramNotices(t *testing.T) {
	t.Run("TelegramGoalPrefix", caseTelegramGoalPrefix)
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

// An "always" reply must land where every turn's config.Load reads it, not in the project's own file.
func caseTelegramAssistantSharedSettings(t *testing.T) {
	b, s, api := newTelegramTest(t)
	shared := t.TempDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{"assistant":{"mode":"sandbox","rules":[],"detect_threshold":0.8}}`)
	writeTestFile(t, projectConfigPath(b.project), sharedOwnSettings(t, shared))
	ownBefore := readFileString(t, projectConfigPath(b.project))
	telegramBind(t, b, s)
	ctx, at := context.Background(), time.Now()
	chat, _, run := assistantConsoleAsk(t, s, at)
	if room, _, err := s.DesignChat(ctx, chat); err != nil || room.Kind != "" {
		t.Fatal(room, err)
	}
	designOK(t, b.notify(ctx, s))
	if len(api.sends) == 0 {
		t.Fatal(api.sends)
	}
	card := api.sends[0]["text"].(string)
	if !strings.Contains(card, "항상") {
		t.Fatal(card)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 10, Chat: telegramChat{ID: 42}, Text: "항상", Reply: &telegramMessage{ID: 1, Text: card}}})
	if decision, err := s.AssistantDecision(ctx, run, 1); err != nil || decision != "always" {
		t.Fatal(decision, err, api.sends)
	}
	cfg, err := config.Load(projectConfigPath(b.project))
	designOK(t, err)
	if cfg.Assistant == nil || len(cfg.Assistant.Rules) != 1 || cfg.Assistant.Rules[0].Target[0] != "echo" {
		t.Fatal("the rule did not reach the shared settings", cfg.Assistant)
	}
	if len(cfg.Unknown) != 0 {
		t.Fatal("the rule landed on the own file and was dropped", cfg.Unknown)
	}
	if readFileString(t, projectConfigPath(b.project)) != ownBefore {
		t.Fatal("the telegram reply rewrote the project's own settings")
	}
}
