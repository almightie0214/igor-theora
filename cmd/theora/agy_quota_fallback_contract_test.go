package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func checkAgyQuotaFallback(t *testing.T) {
	t.Run("verifiedSwitchAndReset", checkAgyQuotaVerifiedSwitch)
	t.Run("recheckFailure", checkAgyQuotaRecheckFailure)
	t.Run("throttledRecheck", checkAgyQuotaThrottledRecheck)
	t.Run("identityChange", checkAgyQuotaIdentityChange)
	t.Run("holderConflict", checkAgyQuotaHolderConflict)
	t.Run("windowOutsourced", checkAgyWindowOutsourced)
}

type agyQuotaTestFixture struct {
	*agyUsageFixture
	claudeRemaining int
	resetAt         time.Time
	called          []string
	starts          int
	quotaFor        func(user, model, effort string) bool
	onPrompt        func(user, model, effort string)
}

func newAgyQuotaTestFixture(t *testing.T) *agyQuotaTestFixture {
	t.Helper()
	base := newAgyUsageFixture(t)
	q := &agyQuotaTestFixture{
		agyUsageFixture: base,
		claudeRemaining: 70,
		resetAt:         base.now.Add(2 * time.Hour),
	}
	base.f.slot.identify = func(ctx context.Context) (string, codex.Quota, error) {
		if base.mode == "timeout" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, time.Unix(0, 0))
			defer cancel()
		}
		return agyStatus(ctx, q.startStatus(t))
	}
	base.p.cli["agy"].StartAgent = q.startTurn(t)
	return q
}

func (q *agyQuotaTestFixture) startStatus(t *testing.T) agyStatusStart {
	return func(ctx context.Context, dir string, argv []string) (io.ReadCloser, func() (int, error), error) {
		q.calls++
		if q.beforeStatus != nil {
			q.beforeStatus()
		}
		email := q.f.cred.User
		if q.statusEmail != "" {
			email = q.statusEmail
		}
		log, code := "OAuth: authenticated successfully as "+email+"\n", 0
		if q.mode == "rejected" {
			log, code = "Print mode: silent auth failed\ninvalid_grant\n", 1
		} else if q.mode == "exit1" {
			code = 1
		}
		designOK(t, os.WriteFile(argv[4], []byte(log), 0600))
		reset := q.resetAt.UTC().Format(time.RFC3339)
		text := fmt.Sprintf("Gemini Models\tWeekly Limit Remaining\t%d%%\t%s\n", q.remaining, reset) +
			fmt.Sprintf("Gemini Models\tFive Hour Limit Remaining\t90%%\t%s\n", reset) +
			fmt.Sprintf("Claude and GPT models\tWeekly Limit Remaining\t%d%%\t%s\n", q.claudeRemaining, reset) +
			fmt.Sprintf("Claude and GPT models\tFive Hour Limit Remaining\t%d%%\t%s\n", q.claudeRemaining, reset)
		if q.mode == "disabled" {
			text = strings.Replace(text, fmt.Sprintf("Five Hour Limit Remaining\t%d%%\t%s", q.claudeRemaining, reset), "Five Hour Limit Remaining\tdisabled\t", 1)
		}
		if q.mode == "allDisabled" {
			text = "Gemini Models\tWeekly Limit Remaining\tdisabled\nClaude and GPT models\tFive Hour Limit Remaining\tdisabled\t\n"
		}
		if q.mode == "format" {
			text = "not a quota table"
		}
		return io.NopCloser(strings.NewReader(text)), func() (int, error) { return code, nil }, nil
	}
}

func (q *agyQuotaTestFixture) startTurn(t *testing.T) codex.StartAgent {
	return func(_ context.Context, _ string, argv, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		q.starts++
		if !slices.Equal(argv, []string{"agy", "acp", "--disable-telemetry"}) {
			t.Errorf("unexpected argv %v", argv)
		}
		user := q.f.cred.User
		in, stdin := io.Pipe()
		stdout, out := io.Pipe()
		done := make(chan error, 1)
		go func() {
			defer out.Close()
			done <- q.serveACP(user, json.NewDecoder(in), json.NewEncoder(out))
		}()
		return stdin, stdout, func() error {
			in.Close()
			out.Close()
			if err := <-done; err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, io.EOF) {
				t.Errorf("fake agy quota peer: %v", err)
			}
			return nil
		}, nil
	}
}

func (q *agyQuotaTestFixture) serveACP(user string, in *json.Decoder, out *json.Encoder) error {
	model, effort := "", "high"
	for {
		var call struct {
			ID     json.RawMessage                  `json:"id"`
			Method string                           `json:"method"`
			Params struct{ ConfigID, Value string } `json:"params"`
		}
		if err := in.Decode(&call); err != nil {
			return err
		}
		switch call.Method {
		case "initialize":
			if err := out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": consoleRow{"protocolVersion": 1}}); err != nil {
				return err
			}
		case "session/new", "session/load":
			if err := out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": consoleRow{"sessionId": "agy-quota-session"}}); err != nil {
				return err
			}
		case "session/set_config_option":
			if call.Params.ConfigID == "model" {
				model = call.Params.Value
			} else if call.Params.ConfigID == "thought_level" {
				effort = call.Params.Value
			}
			opts := []consoleRow{{"id": "model", "currentValue": model}, {"id": "thought_level", "currentValue": effort}}
			if err := out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": consoleRow{"configOptions": opts}}); err != nil {
				return err
			}
		case "session/prompt":
			q.called = append(q.called, user+"/"+model+"/"+effort)
			if q.onPrompt != nil {
				q.onPrompt(user, model, effort)
			}
			return q.replyPrompt(out, call.ID, q.quotaFor != nil && q.quotaFor(user, model, effort))
		default:
			return fmt.Errorf("unexpected method %s", call.Method)
		}
	}
}

func (q *agyQuotaTestFixture) replyPrompt(out *json.Encoder, id json.RawMessage, quota bool) error {
	chunks := []string{"ok"}
	if quota {
		chunks = []string{"⚠ Individual quota reached. ", "Please upgrade your subscription to increase your limits. Resets in 4h45m22s."}
	}
	for _, text := range chunks {
		if err := out.Encode(consoleRow{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": consoleRow{
				"sessionId": "agy-quota-session",
				"update":    consoleRow{"sessionUpdate": "agent_message_chunk", "content": consoleRow{"type": "text", "text": text}},
			},
		}); err != nil {
			return err
		}
	}
	usage := consoleRow{"inputTokens": 5020, "outputTokens": 30, "cachedReadTokens": 4050, "cachedWriteTokens": 7}
	return out.Encode(consoleRow{"jsonrpc": "2.0", "id": id, "result": consoleRow{"stopReason": "end_turn", "usage": usage}})
}

func newAgyDisabledFixture(t *testing.T) *agyQuotaTestFixture {
	t.Helper()
	q := newAgyQuotaTestFixture(t)
	seedAgy(t, q.f, "a")
	q.refresh(t)
	compareEqual(t, len(quotaRowsByKey(t, q.p.store)["agy"].Windows), 4)
	designOK(t, q.p.store.SaveQuotaError(t.Context(), "agy", "previous quota error", q.now))
	q.p.state.AgyRefreshError = "previous refresh error"
	designOK(t, q.p.saveAccountState())
	q.now = q.now.Add(time.Minute)
	q.f.cred = agyCredential("a", "renewed-a")
	q.mode, q.claudeRemaining = "disabled", 0
	return q
}

func checkAgyDisabledStored(t *testing.T, q *agyQuotaTestFixture, windows int) {
	t.Helper()
	row := quotaRowsByKey(t, q.p.store)["agy"]
	compareEqual(t, len(row.Windows), windows)
	compareEqual(t, row.Error, "")
	compareEqual(t, len(q.p.quotas["agy"].Windows), windows)
	compareEqual(t, q.p.state.AgyRefreshError, "")
	state, err := readAccountState(q.p.statePath)
	designOK(t, err)
	compareEqual(t, state.AgyRefreshError, "")
	if windows == 3 {
		labels := []string{"1주 · Gemini", "5h · Gemini", "1주 · Claude/GPT"}
		for i, w := range row.Windows {
			compareEqual(t, w.Label, labels[i])
		}
		compareEqual(t, row.Windows[2].UsedPercent, 100.0)
	}
}

func checkAgyDisabledComplete(t *testing.T) {
	for _, tc := range []struct{ adding, claudeFirst bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("adding=%t/claudeFirst=%t", tc.adding, tc.claudeFirst), func(t *testing.T) {
			q := newAgyDisabledFixture(t)
			state := agyState(t, q.f)
			state.Adding = tc.adding
			designOK(t, q.f.slot.save(&state))
			if tc.adding {
				keepAgySlotTimestamp(t, q)
			}
			req := codex.Request{Provider: "agy", Model: "gemini-4-neon", Effort: "high", RunID: "disabled",
				Fallback: []codex.Target{{Provider: "agy", Model: "claude-opus-5-5"}, {Provider: "codex", Model: "gpt-6.1-sol"}}}
			if tc.claudeFirst {
				req.Model = "claude-opus-5-5"
				req.Fallback = []codex.Target{{Provider: "agy", Model: "gemini-4-neon", Effort: "high"}}
			}
			resp, err := q.p.Complete(t.Context(), req)
			designOK(t, err)
			compareEqual(t, resp.Model, "gemini-4-neon")
			compareEqual(t, resp.Account, "agy")
			compareEqual(t, q.starts, 1)
			compareEqual(t, q.p.state.CacheKeys[req.RunID].Model, "gemini-4-neon")
			compareEqual(t, q.called, []string{"a/gemini-4-neon/high"})
			compareEqual(t, len(resp.Tried), 0)
			checkAgyDisabledStored(t, q, 3)
			compareEqual(t, q.calls, 2)
			// Start settlement must not advance the separate recheck interval.
			compareEqual(t, q.p.queried["agy"], q.now.Add(-time.Minute))
			q.called = nil
			_, err = q.p.Complete(t.Context(), req)
			designOK(t, err)
			compareEqual(t, q.starts, 2)
			compareEqual(t, q.called, []string{"a/gemini-4-neon/high"})
			compareEqual(t, q.calls, 2)
		})
	}
}

func checkAgyDisabledBlocked(t *testing.T) {
	q := newAgyDisabledFixture(t)
	req := codex.Request{Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "disabled-blocked"}
	resp, err := q.p.Complete(t.Context(), req)
	var reached *codex.ErrQuotaReached
	if !errors.As(err, &reached) || errors.Is(err, errAgyAcquire) {
		t.Fatal("newly observed quota did not block the only candidate", err)
	}
	compareEqual(t, len(reached.Quota.Windows), 1)
	compareEqual(t, reached.Quota.Windows[0].Label, "1주 · Claude/GPT")
	compareEqual(t, len(resp.Tried), 0)
	compareEqual(t, len(q.called), 0)
	compareEqual(t, q.starts, 0)
	compareEqual(t, len(agyState(t, q.f).Holders), 0)
	compareEqual(t, q.calls, 2)
	checkAgyDisabledStored(t, q, 3)
}

func checkAgySettlementStateWrite(t *testing.T) {
	for _, adding := range []bool{false, true} {
		t.Run(fmt.Sprint(adding), func(t *testing.T) {
			q := newAgyDisabledFixture(t)
			state := agyState(t, q.f)
			state.Adding = adding
			designOK(t, q.f.slot.save(&state))
			path := q.p.statePath
			q.p.statePath = t.TempDir() // Fail writes without hiding the previous publication.
			req := codex.Request{Provider: "agy", Model: "gemini-4-neon", Effort: "high", RunID: "state-write"}
			resp, err := q.p.Complete(t.Context(), req)
			designOK(t, err)
			compareEqual(t, resp.Account, "agy")
			compareEqual(t, q.p.state.AgyRefreshError, "previous refresh error")
			saved, err := readAccountState(path)
			designOK(t, err)
			compareEqual(t, saved.AgyRefreshError, "previous refresh error")
			q.p.statePath = path
			q.f.cred = agyCredential("a", "renewed-again")
			_, err = q.p.Complete(t.Context(), req)
			designOK(t, err)
			checkAgyDisabledStored(t, q, 3)
		})
	}
}

func keepAgySlotTimestamp(t *testing.T, q *agyQuotaTestFixture) {
	t.Helper()
	path := filepath.Join(q.p.dir, "agy-slot.json")
	info, err := os.Stat(path)
	designOK(t, err)
	q.p.agyStamp = info.ModTime()
	lock := q.f.slot.lock
	q.f.slot.lock = func(ctx context.Context, name string) (func() error, error) {
		unlock, err := lock(ctx, name)
		if err != nil {
			return nil, err
		}
		return func() error {
			return errors.Join(os.Chtimes(path, info.ModTime(), info.ModTime()), unlock())
		}, nil
	}
}

func checkAgyDisabledRefresh(t *testing.T) {
	for _, mode := range []string{"disabled", "allDisabled"} {
		t.Run(mode, func(t *testing.T) {
			q := newAgyDisabledFixture(t)
			q.mode = mode
			q.refresh(t)
			windows := 3
			if mode == "allDisabled" {
				windows = 0
			}
			checkAgyDisabledStored(t, q, windows)
			compareEqual(t, q.calls, 2)
			// Also cover queryStatus, without a digest change or settlement.
			q.p.state.AgyRefreshError = "previous refresh error"
			designOK(t, q.p.saveAccountState())
			q.refresh(t)
			checkAgyDisabledStored(t, q, windows)
			compareEqual(t, q.calls, 3)
		})
	}
}

func checkAgyDisabledUI(t *testing.T) {
	q := newAgyDisabledFixture(t)
	before, err := fileio.ReadFile(q.p.statePath)
	designOK(t, err)
	_, err = q.f.slot.adopt(t.Context())
	designOK(t, err)
	after, err := fileio.ReadFile(q.p.statePath)
	designOK(t, err)
	compareEqual(t, string(after), string(before))
	row := quotaRowsByKey(t, q.p.store)["agy"]
	compareEqual(t, len(row.Windows), 3)
	compareEqual(t, row.Error, "")
}

func checkAgyQuotaVerifiedSwitch(t *testing.T) {
	q := newAgyQuotaTestFixture(t)
	seedAgy(t, q.f, "a", "b")
	q.claudeRemaining = 0
	q.quotaFor = func(user, model, _ string) bool { return user == "a" && model == "claude-opus-5-5" }
	req := codex.Request{Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "quota-switch"}
	resp, err := q.p.Complete(t.Context(), req)
	designOK(t, err)
	compareEqual(t, resp.Account, "agy-2")
	compareEqual(t, resp.Status, "completed")
	compareEqual(t, q.calls, 1)
	compareEqual(t, len(resp.Tried), 1)
	wantUsage := codex.Usage{Input: 9077, CachedInput: 4050, Output: 30, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
	compareEqual(t, resp.Tried[0], codex.Tried{Provider: "agy", Model: "claude-opus-5-5", Account: "agy", Usage: wantUsage})
	compareEqual(t, q.called, []string{"a/claude-opus-5-5/high", "b/claude-opus-5-5/high"})
	if len(resp.Items) != 1 || strings.Contains(resp.Items[0].Text, "Individual quota") {
		t.Fatalf("quota notice leaked into items: %+v", resp.Items)
	}
	rows := quotaRowsByKey(t, q.p.store)
	compareEqual(t, len(rows["agy"].Windows), 4)
	compareEqual(t, rows["agy"].Windows[0].UsedPercent, 20.0)
	compareEqual(t, rows["agy"].Windows[2].UsedPercent, 100.0)
	if !rows["agy"].Windows[2].ResetsAt.Equal(q.resetAt) {
		t.Fatalf("wrong persisted reset time: %+v want %v", rows["agy"].Windows[2], q.resetAt)
	}
	state := q.p.state.Accounts["agy"]
	if state.State == "exhausted" || state.State == "rejected" {
		t.Fatalf("unexpected account state: %+v", state)
	}
	checkAgyQuotaReloadAndReset(t, q, req)
}

func checkAgyQuotaReloadAndReset(t *testing.T, q *agyQuotaTestFixture, req codex.Request) {
	t.Helper()
	geminiReq := codex.Request{Provider: "agy", Model: "gemini-4-carbon", Effort: "high", RunID: "quota-gemini"}
	resp, err := q.p.Complete(t.Context(), geminiReq)
	designOK(t, err)
	compareEqual(t, resp.Account, "agy")
	compareEqual(t, q.calls, 1)
	// Reload quotas from store and verify no retry before reset, then reselection at reset.
	q.p.quotas = make(map[string]codex.Quota)
	q.p.useStore(t.Context(), q.p.store)
	q.now = q.resetAt.Add(-time.Nanosecond)
	resp, err = q.p.Complete(t.Context(), req)
	designOK(t, err)
	compareEqual(t, resp.Account, "agy-2")
	compareEqual(t, len(resp.Tried), 0)
	compareEqual(t, q.calls, 1)
	compareEqual(t, len(q.called), 4)
	q.now, q.quotaFor = q.resetAt, nil
	resp, err = q.p.Complete(t.Context(), req)
	designOK(t, err)
	compareEqual(t, resp.Account, "agy")
	compareEqual(t, len(q.called), 5)
}

func checkAgyQuotaRecheckFailure(t *testing.T) {
	for _, mode := range []string{"exit1", "timeout", "format"} {
		t.Run(mode, func(t *testing.T) {
			q := newAgyQuotaTestFixture(t)
			seedAgy(t, q.f, "a")
			q.mode = mode
			q.quotaFor = func(_, model, _ string) bool { return model == "claude-opus-5-5" }
			req := codex.Request{
				Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "recheck-" + mode,
				Fallback: []codex.Target{
					{Provider: "agy", Model: "claude-opus-5-5", Effort: "low"},
					{Provider: "agy", Model: "gemini-4-carbon", Effort: "high"},
				},
			}
			resp, err := q.p.Complete(t.Context(), req)
			designOK(t, err)
			if resp.Account != "agy" || resp.Model != "gemini-4-carbon" || q.calls != 1 || len(resp.Tried) != 1 ||
				!slices.Equal(q.called, []string{"a/claude-opus-5-5/high", "a/gemini-4-carbon/high"}) {
				t.Fatalf("recheck failure did not skip effort and switch model: resp %+v calls %d turns %v", resp, q.calls, q.called)
			}
			rows := quotaRowsByKey(t, q.p.store)
			if len(rows["agy"].Windows) != 0 || q.p.state.Accounts["agy"].State == "exhausted" || q.p.state.Accounts["agy"].State == "rejected" {
				t.Fatalf("unverified quota persisted blocking state: %+v %+v", rows["agy"], q.p.state.Accounts["agy"])
			}
			checkAgyQuotaAllBlockedAndRestart(t, q)
		})
	}
}

func checkAgyQuotaAllBlockedAndRestart(t *testing.T, q *agyQuotaTestFixture) {
	t.Helper()
	onlyClaude := codex.Request{
		Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "all-blocked",
		Fallback: []codex.Target{{Provider: "agy", Model: "claude-opus-5-5", Effort: "low"}},
	}
	resp, err := q.p.Complete(t.Context(), onlyClaude)
	var reached *codex.ErrQuotaReached
	var rejected *codex.ErrProviderRejected
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &reached) || errors.As(err, &rejected) || errors.As(err, &exhausted) ||
		len(reached.Quota.Windows) != 0 || !strings.Contains(reached.Body, "Individual quota reached") || len(resp.Tried) != 1 {
		t.Fatalf("wrong all-blocked error: resp %+v err %v", resp, err)
	}
	// Request-local exclusion must not persist across restart.
	q.p.resetAccountState()
	q.p.quotas = make(map[string]codex.Quota)
	q.p.useStore(t.Context(), q.p.store)
	q.quotaFor = nil
	resp, err = q.p.Complete(t.Context(), onlyClaude)
	designOK(t, err)
	if resp.Account != "agy" || resp.Model != "claude-opus-5-5" || resp.Effort != "high" {
		t.Fatalf("request-local exclusion persisted after restart: %+v", resp)
	}
}

func checkAgyQuotaThrottledRecheck(t *testing.T) {
	q := newAgyQuotaTestFixture(t)
	seedAgy(t, q.f, "a")
	q.refresh(t)
	compareEqual(t, q.calls, 1)
	q.now = q.now.Add(30 * time.Second)
	q.claudeRemaining = 0
	q.quotaFor = func(_, model, _ string) bool { return model == "claude-opus-5-5" }
	req := codex.Request{
		Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "throttled",
		Fallback: []codex.Target{{Provider: "agy", Model: "gemini-4-carbon", Effort: "high"}},
	}
	resp, err := q.p.Complete(t.Context(), req)
	designOK(t, err)
	if resp.Account != "agy" || resp.Model != "gemini-4-carbon" || q.calls != 1 || len(resp.Tried) != 1 {
		t.Fatalf("sequential request within 1m re-queried or failed to switch: resp %+v calls %d", resp, q.calls)
	}
	q.now = q.now.Add(30 * time.Second)
	resp, err = q.p.Complete(t.Context(), req)
	designOK(t, err)
	if resp.Account != "agy" || resp.Model != "gemini-4-carbon" || q.calls != 2 {
		t.Fatalf("request after 1m did not re-query: resp %+v calls %d", resp, q.calls)
	}
	rows := quotaRowsByKey(t, q.p.store)
	if len(rows["agy"].Windows) != 4 || rows["agy"].Windows[2].UsedPercent != 100 {
		t.Fatalf("verified quota after 1m not stored: %+v", rows["agy"])
	}
}

func checkAgyQuotaIdentityChange(t *testing.T) {
	for _, stage := range []string{"duringStatus", "beforeAcquire"} {
		t.Run(stage, func(t *testing.T) {
			q := newAgyQuotaTestFixture(t)
			seedAgy(t, q.f, "a", "b")
			q.refresh(t)
			before := quotaRowsByKey(t, q.p.store)["agy"]
			queried := q.p.queried["agy"]
			q.now = q.now.Add(time.Minute)
			q.claudeRemaining = 0
			q.quotaFor = func(user, model, _ string) bool { return user == "a" && model == "claude-opus-5-5" }
			wantCalls := 2
			if stage == "duringStatus" {
				wantCalls = 3
				q.beforeStatus = func() {
					q.beforeStatus = nil
					q.f.cred = agyCredential("b", "external-b")
				}
			} else {
				q.onPrompt = func(user, _, _ string) {
					if user == "a" {
						q.onPrompt = nil
						q.f.cred = agyCredential("b", "external-b")
					}
				}
			}
			req := codex.Request{
				Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "identity-" + stage,
				Fallback: []codex.Target{{Provider: "agy", Model: "gemini-4-carbon", Effort: "high"}},
			}
			resp, err := q.p.Complete(t.Context(), req)
			designOK(t, err)
			rows := quotaRowsByKey(t, q.p.store)
			if !reflect.DeepEqual(rows["agy"], before) || !q.p.queried["agy"].Equal(queried) {
				t.Fatalf("identity change contaminated a's quota: got %+v want %+v", rows["agy"], before)
			}
			compareEqual(t, resp.Account, "agy")
			compareEqual(t, resp.Model, "gemini-4-carbon")
			compareEqual(t, len(rows["agy-2"].Windows), 4)
			compareEqual(t, rows["agy-2"].Windows[2].UsedPercent, 100.0)
			compareEqual(t, q.called, []string{"a/claude-opus-5-5/high", "a/gemini-4-carbon/high"})
			compareEqual(t, q.starts, 2)
			compareEqual(t, q.calls, wantCalls)
			compareEqual(t, len(resp.Tried), 1)
			compareEqual(t, resp.Tried[0].Account, "agy")
			compareEqual(t, resp.Tried[0].Model, "claude-opus-5-5")
			compareEqual(t, len(agyState(t, q.f).Holders), 0)
		})
	}
}

func checkAgyQuotaHolderConflict(t *testing.T) {
	q := newAgyQuotaTestFixture(t)
	seedAgy(t, q.f, "a")
	release := agyAcquire(t, q.f, "agy")
	defer func() { designOK(t, release()) }()
	q.claudeRemaining = 0
	q.quotaFor = func(_, model, _ string) bool { return model == "claude-opus-5-5" }
	req := codex.Request{
		Provider: "agy", Model: "claude-opus-5-5", Effort: "high", RunID: "holder-conflict",
		Fallback: []codex.Target{{Provider: "agy", Model: "gemini-4-carbon", Effort: "high"}},
	}
	resp, err := q.p.Complete(t.Context(), req)
	designOK(t, err)
	if resp.Account != "agy" || resp.Model != "gemini-4-carbon" || q.calls != 0 || len(resp.Tried) != 1 {
		t.Fatalf("holder conflict did not skip recheck and switch model: resp %+v calls %d", resp, q.calls)
	}
	if len(quotaRowsByKey(t, q.p.store)["agy"].Windows) != 0 || len(agyState(t, q.f).Holders) != 1 {
		t.Fatalf("holder conflict wrote quota or dropped holder: %+v", agyState(t, q.f))
	}
}

func checkAgyWindowOutsourced(t *testing.T) {
	t.Run("agySendsBeyondContextTokens", func(t *testing.T) {
		q := newAgyQuotaTestFixture(t)
		seedAgy(t, q.f, "a")
		req := codex.Request{
			Provider: "agy", Model: "gemini-4-carbon", Effort: "high",
			ContextTokens: 512000, NeedsWindow: 600000, RunID: "agy-window-bypass",
		}
		resp, err := q.p.Complete(t.Context(), req)
		designOK(t, err)
		compareEqual(t, resp.Status, "completed")
		compareEqual(t, resp.Provider, "agy")
		compareEqual(t, resp.Model, "gemini-4-carbon")
		compareEqual(t, resp.Account, "agy")
		compareEqual(t, q.starts, 1)
		compareEqual(t, q.called, []string{"a/gemini-4-carbon/high"})
	})
	t.Run("agyQuotaFallbackToCodexChecksWindow", func(t *testing.T) {
		q := newAgyQuotaTestFixture(t)
		seedAgy(t, q.f, "a")
		q.remaining = 0
		q.refresh(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("refused codex fallback target received the request")
			sendCompleted(w)
		}))
		defer srv.Close()
		path := filepath.Join(q.p.dir, accountFileName("codex", 1, ".json"))
		writeProviderLogin(t, path, "codex", "codex", q.now.Add(24*time.Hour), q.now)
		q.p.files["codex"] = &providerFile{path: path}
		_, err := q.p.loadClient("codex", q.p.files["codex"])
		designOK(t, err)
		switchClient(q.p, "codex", srv.URL, nil)
		req := codex.Request{
			Provider: "agy", Model: "gemini-4-carbon", Effort: "high",
			ContextTokens: 512000, NeedsWindow: 900000, RunID: "agy-quota-to-codex",
			Fallback: []codex.Target{{Provider: "codex", Model: "gpt-6.1-sol", ContextTokens: 872000}},
		}
		resp, err := q.p.Complete(t.Context(), req)
		var tooSmall *codex.ErrWindowTooSmall
		if !errors.As(err, &tooSmall) {
			t.Fatalf("expected ErrWindowTooSmall for codex fallback, got resp=%+v err=%v", resp, err)
		}
		compareEqual(t, *tooSmall, codex.ErrWindowTooSmall{Provider: "codex", Model: "gpt-6.1-sol", ContextTokens: 872000})
		compareEqual(t, q.starts, 0)
		if len(resp.Skipped) != 1 || resp.Skipped[0].Provider != "agy" || resp.Skipped[0].Reason != "quota" {
			t.Fatalf("expected agy quota skip before codex window check, got %+v", resp.Skipped)
		}
	})
}
