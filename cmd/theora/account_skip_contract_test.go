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
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseSkippedTargetsRecord(t *testing.T) {
	t.Run("chain quota and cooldown", checkSkipChainQuotaAndCooldown)
	t.Run("all blocked preserves noTarget", checkSkipAllBlockedNoTarget)
	t.Run("credit rejected missing and cli cooldown", checkSkipOtherReasons)
	t.Run("tried and skipped stay separate", checkSkipTriedSeparation)
	t.Run("same-provider multi-model in-request skip", checkSkipSameProviderInRequest)
	t.Run("agy pre-process slot and quota skips", checkSkipAgyPreProcess)
}

func newSkipProviders(t *testing.T, endpoint string, providers ...string) *fileProvider {
	t.Helper()
	p := newAccountProvider(t, providers[0], endpoint)
	if err := os.Remove(p.files[providers[0]+"-2"].path); err != nil {
		t.Fatal(err)
	}
	delete(p.files, providers[0]+"-2")
	switchClient(p, providers[0], endpoint, nil)
	for _, name := range providers[1:] {
		path := filepath.Join(p.dir, accountFileName(name, 1, ".json"))
		writeProviderLogin(t, path, name, name, p.now().Add(24*time.Hour), p.now())
		p.files[name] = &providerFile{path: path}
		if _, err := p.loadClient(name, p.files[name]); err != nil {
			t.Fatal(err)
		}
		switchClient(p, name, endpoint, nil)
	}
	return p
}

func skipChainRequest(targets ...codex.Target) codex.Request {
	req := switchRequest()
	req.Provider, req.Model, req.Effort = targets[0].Provider, targets[0].Model, targets[0].Effort
	req.Fallback = targets[1:]
	return req
}

func checkSkipChainQuotaAndCooldown(t *testing.T) {
	testHome(t)
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access"))
		sendCompleted(w)
	}))
	defer srv.Close()

	p := newSkipProviders(t, srv.URL, "codex", "claude", "xai")
	resetA := p.now().Add(3 * time.Hour).UTC()
	untilB := p.now().Add(time.Hour).UTC()
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "1주", UsedPercent: 100, ResetsAt: resetA})
	p.state.Accounts["claude"] = accountState{State: "exhausted", Until: untilB.Format(time.RFC3339), Reason: "model_unsupported: denied"}

	req := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
		codex.Target{Provider: "claude", Model: "claude-opus", Effort: "high"},
		codex.Target{Provider: "xai", Model: "grok-4", Effort: "low"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || resp.Model != "grok-4" || resp.Account != "xai" || len(resp.Tried) != 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	assertAccountCalls(t, calls, []string{"xai"})
	want := []codex.Skipped{
		{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "1주", ResetsAt: resetA},
		{Provider: "claude", Model: "claude-opus", Account: "claude", Reason: "cooldown", ResetsAt: untilB},
	}
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("skipped = %+v, want %+v", resp.Skipped, want)
	}
}

func checkSkipAllBlockedNoTarget(t *testing.T) {
	testHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("blocked target received request")
	}))
	defer srv.Close()

	t.Run("quota and cooldown", func(t *testing.T) {
		p := newSkipProviders(t, srv.URL, "codex", "claude")
		resetA := p.now().Add(2 * time.Hour).UTC()
		untilB := p.now().Add(time.Hour).UTC()
		full := codex.QuotaWindow{Label: "1주", UsedPercent: 100, ResetsAt: resetA}
		seedQuota(p, "codex", "", full)
		p.state.Accounts["claude"] = accountState{State: "exhausted", Until: untilB.Format(time.RFC3339), Reason: "model_unsupported: denied"}
		req := skipChainRequest(
			codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
			codex.Target{Provider: "claude", Model: "claude-opus"},
		)
		resp, err := p.Complete(contractContext(t), req)
		assertQuotaStop(t, err, "", []codex.QuotaWindow{full})
		want := []codex.Skipped{
			{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "1주", ResetsAt: resetA},
			{Provider: "claude", Model: "claude-opus", Account: "claude", Reason: "cooldown", ResetsAt: untilB},
		}
		if len(resp.Tried) != 0 || !reflect.DeepEqual(resp.Skipped, want) {
			t.Fatalf("resp=%+v want skipped %+v", resp, want)
		}
	})

	t.Run("credit and cooldown", func(t *testing.T) {
		p := newSkipProviders(t, srv.URL, "codex", "claude")
		untilB := p.now().Add(time.Hour).UTC()
		p.state.Accounts["codex"] = accountState{State: "exhausted", Reason: "credit: empty"}
		p.state.Accounts["claude"] = accountState{State: "exhausted", Until: untilB.Format(time.RFC3339), Reason: "model_unsupported: denied"}
		req := skipChainRequest(
			codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
			codex.Target{Provider: "claude", Model: "claude-opus"},
		)
		resp, err := p.Complete(contractContext(t), req)
		assertAccountExhausted(t, err, untilB)
		want := []codex.Skipped{
			{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "credit"},
			{Provider: "claude", Model: "claude-opus", Account: "claude", Reason: "cooldown", ResetsAt: untilB},
		}
		if len(resp.Tried) != 0 || !reflect.DeepEqual(resp.Skipped, want) {
			t.Fatalf("resp=%+v want skipped %+v", resp, want)
		}
	})
}

func checkSkipOtherReasons(t *testing.T) {
	testHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sendCompleted(w) }))
	defer srv.Close()

	cliRoutePATH(t, false)
	p := newSkipProviders(t, srv.URL, "codex", "claude", "xai")
	p.state.Accounts["codex"] = accountState{State: "exhausted", Reason: "credit: empty"}
	p.state.Accounts["claude"] = accountState{State: "rejected", AuthRevision: p.accountRevision("claude", "claude"), Reason: "401"}

	req := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
		codex.Target{Provider: "claude", Model: "claude-opus"},
		codex.Target{Provider: "claudecode", Model: "sonnet", Effort: "high"},
		codex.Target{Provider: "hive", Model: "deepseek"},
		codex.Target{Provider: "xai", Model: "grok-4"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || len(resp.Tried) != 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	want := []codex.Skipped{
		{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "credit"},
		{Provider: "claude", Model: "claude-opus", Account: "claude", Reason: "rejected"},
		{Provider: "claudecode", Model: "sonnet", Reason: "missing"},
		{Provider: "hive", Model: "deepseek", Reason: "missing"},
	}
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("skipped = %+v, want %+v", resp.Skipped, want)
	}

	cliRoutePATH(t, true)
	untilCLI := p.now().Add(time.Hour).UTC()
	p.recordCLICooldown(cliTargetKey("claudecode", "sonnet", "high"), cliCooldown{Until: untilCLI, Body: "unsupported"})
	req = skipChainRequest(
		codex.Target{Provider: "claudecode", Model: "sonnet", Effort: "high"},
		codex.Target{Provider: "xai", Model: "grok-4"},
	)
	resp, err = p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || len(resp.Tried) != 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	wantCLI := []codex.Skipped{{Provider: "claudecode", Model: "sonnet", Account: "claudecode", Reason: "cooldown", ResetsAt: untilCLI}}
	if !reflect.DeepEqual(resp.Skipped, wantCLI) {
		t.Fatalf("cli cooldown skipped = %+v, want %+v", resp.Skipped, wantCLI)
	}
}

func checkSkipTriedSeparation(t *testing.T) {
	testHome(t)
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "claude" {
			fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"insufficient_credits\",\"message\":\"no balance\"},\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n")
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()

	p := newSkipProviders(t, srv.URL, "codex", "claude", "xai")
	switchClient(p, "claude", srv.URL, func(r io.Reader) (codex.Response, error) {
		_, _ = io.Copy(io.Discard, r)
		return codex.Response{Status: "failed", ErrorCode: "insufficient_credits", Error: "no balance", Usage: codex.Usage{Input: 5, Output: 1, Known: codex.UsageKnown{Input: true, Output: true}}}, nil
	})
	resetA := p.now().Add(2 * time.Hour).UTC()
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: resetA})

	req := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
		codex.Target{Provider: "claude", Model: "claude-opus"},
		codex.Target{Provider: "xai", Model: "grok-4"},
	)
	first, err := p.Complete(contractContext(t), req)
	if err != nil || first.Provider != "xai" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	wantFirstSkip := []codex.Skipped{{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "5h", ResetsAt: resetA}}
	if !reflect.DeepEqual(first.Skipped, wantFirstSkip) || len(first.Tried) != 1 || first.Tried[0].Provider != "claude" {
		t.Fatalf("first tried/skipped overlap: skipped=%+v tried=%+v", first.Skipped, first.Tried)
	}

	second, err := p.Complete(contractContext(t), req)
	if err != nil || second.Provider != "xai" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	wantSecondSkip := []codex.Skipped{
		{Provider: "codex", Model: "gpt-6.1-sol", Account: "codex", Reason: "quota", Window: "5h", ResetsAt: resetA},
		{Provider: "claude", Model: "claude-opus", Account: "claude", Reason: "credit"},
	}
	if !reflect.DeepEqual(second.Skipped, wantSecondSkip) || len(second.Tried) != 0 {
		t.Fatalf("second skipped=%+v tried=%+v", second.Skipped, second.Tried)
	}
	assertAccountCalls(t, calls, []string{"claude", "xai", "xai"})
}

func checkSkipSameProviderInRequest(t *testing.T) {
	t.Run("windowless quota fallback and noTarget", checkSkipInRequestWindowlessQuota)
	t.Run("unpersisted rejection skips subsequent same-provider model", checkSkipInRequestUnpersistedRejection)
	t.Run("mid-request expired cooldown still records skip", checkSkipInRequestExpiredCooldown)
	t.Run("mid-request expired cli cooldown still records skip", checkSkipInRequestExpiredCLICooldown)
}

func checkSkipInRequestWindowlessQuota(t *testing.T) {
	testHome(t)
	var calls []string
	const body = `{"error":{"type":"usage_limit_reached"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			w.WriteHeader(429)
			fmt.Fprint(w, body)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()

	p := newSkipProviders(t, srv.URL, "codex", "xai")
	req := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
		codex.Target{Provider: "codex", Model: "gpt-5.4"},
		codex.Target{Provider: "xai", Model: "grok-4"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || resp.Model != "grok-4" {
		t.Fatalf("fallback resp=%+v err=%v", resp, err)
	}
	assertAccountCalls(t, calls, []string{"codex", "xai"})
	want := []codex.Skipped{{Provider: "codex", Model: "gpt-5.4", Account: "codex", Reason: "quota"}}
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("fallback skipped=%+v, want %+v", resp.Skipped, want)
	}

	calls = nil
	allBlocked := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
		codex.Target{Provider: "codex", Model: "gpt-5.4"},
	)
	resp, err = p.Complete(contractContext(t), allBlocked)
	assertQuotaStop(t, err, body, nil)
	assertAccountCalls(t, calls, []string{"codex"})
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("noTarget skipped=%+v, want %+v", resp.Skipped, want)
	}
}

func checkSkipInRequestUnpersistedRejection(t *testing.T) {
	testHome(t)
	var p *fileProvider
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		calls = append(calls, key)
		if key == "codex-old" {
			// Replace credentials in-flight so recordAccountOutcome does not persist rejected state.
			writeTestFile(t, p.files["codex"].path, `{"provider":"codex","api_key":"codex-new"}`)
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"message":"unauthorized"}}`)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()

	p = newSkipProviders(t, srv.URL, "codex", "xai")
	file := &providerFile{path: p.files["codex"].path}
	p.files["codex"] = file
	writeTestFile(t, file.path, `{"provider":"codex","api_key":"codex-old"}`)
	_, err := p.loadClient("codex", file)
	designOK(t, err)
	switchClient(p, "codex", srv.URL, nil)

	req := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
		codex.Target{Provider: "codex", Model: "gpt-5.4"},
		codex.Target{Provider: "xai", Model: "grok-4"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	if p.state.Accounts["codex"].State != "" {
		t.Fatalf("expected unpersisted rejected state, got %+v", p.state.Accounts["codex"])
	}
	assertAccountCalls(t, calls, []string{"codex-old", "xai-access"})
	want := []codex.Skipped{{Provider: "codex", Model: "gpt-5.4", Account: "codex", Reason: "rejected"}}
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("skipped=%+v, want %+v", resp.Skipped, want)
	}
}

func checkSkipInRequestExpiredCooldown(t *testing.T) {
	testHome(t)
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"model is not supported"}}`)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()

	p := newSkipProviders(t, srv.URL, "codex", "xai")
	base := p.now().UTC().Truncate(time.Second)
	wantUntil := base.Add(modelUnsupportedCooldown)
	p.now = func() time.Time {
		if data, err := os.ReadFile(p.statePath); err == nil && strings.Contains(string(data), "model_unsupported") {
			return base.Add(2 * time.Hour)
		}
		return base
	}
	req := skipChainRequest(
		codex.Target{Provider: "codex", Model: "gpt-6.1-sol"},
		codex.Target{Provider: "codex", Model: "gpt-5.4"},
		codex.Target{Provider: "xai", Model: "grok-4"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	assertAccountCalls(t, calls, []string{"codex", "xai"})
	want := []codex.Skipped{{Provider: "codex", Model: "gpt-5.4", Account: "codex", Reason: "cooldown", ResetsAt: wantUntil}}
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("skipped=%+v, want %+v", resp.Skipped, want)
	}
}

func checkSkipInRequestExpiredCLICooldown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sendCompleted(w) }))
	defer srv.Close()

	p, f := newAgyFixture(t)
	seedAgy(t, f, "one@example.com")
	seedAgy(t, f, "two@example.com")
	path := filepath.Join(p.dir, accountFileName("xai", 1, ".json"))
	writeProviderLogin(t, path, "xai", "xai", p.now().Add(24*time.Hour), p.now())
	p.files["xai"] = &providerFile{path: path}
	_, err := p.loadClient("xai", p.files["xai"])
	designOK(t, err)
	switchClient(p, "xai", srv.URL, nil)

	base := p.now().UTC().Truncate(time.Second)
	wantUntil := base.Add(modelUnsupportedCooldown)
	p.now = func() time.Time {
		if data, err := os.ReadFile(p.statePath); err == nil && strings.Contains(string(data), "cli_cooldowns") {
			return base.Add(2 * time.Hour)
		}
		return base
	}
	launches := 0
	p.cli["agy"] = &codex.CLIClient{Provider: "agy", StartAgent: func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		launches++
		return nil, nil, nil, &codex.ErrModelUnsupported{Status: 400, Body: "invalid model"}
	}}

	req := skipChainRequest(
		codex.Target{Provider: "agy", Model: "claude-opus", Effort: "high"},
		codex.Target{Provider: "xai", Model: "grok-4", Effort: "low"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || launches != 1 {
		t.Fatalf("resp=%+v err=%v launches=%d", resp, err, launches)
	}
	want := []codex.Skipped{{Provider: "agy", Model: "claude-opus", Account: "agy-2", Reason: "cooldown", ResetsAt: wantUntil}}
	if !reflect.DeepEqual(resp.Skipped, want) {
		t.Fatalf("skipped=%+v, want %+v", resp.Skipped, want)
	}
}

func checkSkipAgyPreProcess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sendCompleted(w) }))
	defer srv.Close()

	p, f := newAgyFixture(t)
	seedAgy(t, f, "one@example.com")
	// Add an xai fallback account on the same provider.
	path := filepath.Join(p.dir, accountFileName("xai", 1, ".json"))
	writeProviderLogin(t, path, "xai", "xai", p.now().Add(24*time.Hour), p.now())
	p.files["xai"] = &providerFile{path: path}
	_, err := p.loadClient("xai", p.files["xai"])
	designOK(t, err)
	switchClient(p, "xai", srv.URL, nil)

	// Mark agy slot held by a different account to trigger pre-request slot skip.
	state := agyState(t, f)
	state.Holders = []agyHolder{{PID: os.Getpid(), ID: "busy", Key: "agy-2"}}
	designOK(t, f.slot.save(&state))

	req := skipChainRequest(
		codex.Target{Provider: "agy", Model: "claude-opus", Effort: "high"},
		codex.Target{Provider: "xai", Model: "grok-4", Effort: "low"},
	)
	resp, err := p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || len(resp.Tried) != 0 {
		t.Fatalf("slot skip resp=%+v err=%v", resp, err)
	}
	wantSlot := []codex.Skipped{{Provider: "agy", Model: "claude-opus", Account: "agy", Reason: "slot"}}
	if !reflect.DeepEqual(resp.Skipped, wantSlot) {
		t.Fatalf("slot skipped=%+v, want %+v", resp.Skipped, wantSlot)
	}

	// Clear holder, make startAgy fail via replacement quota observation (errAgyQuotaSkip) before starting a process.
	state.Holders = nil
	designOK(t, f.slot.save(&state))
	reset := p.now().Add(2 * time.Hour).UTC()
	f.cred = agyCredential("one@example.com", "changed-token")
	f.slot.identify = func(context.Context) (string, codex.Quota, error) {
		return "one@example.com", codex.Quota{Windows: []codex.QuotaWindow{{Label: "1주 · Claude", UsedPercent: 100, ResetsAt: reset}}}, nil
	}
	p.cli["agy"] = &codex.CLIClient{Provider: "agy", StartAgent: func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		return nil, nil, nil, errors.New("agy process must not launch when quota skipped")
	}}

	resp, err = p.Complete(contractContext(t), req)
	if err != nil || resp.Provider != "xai" || len(resp.Tried) != 0 {
		t.Fatalf("agy quota skip resp=%+v err=%v", resp, err)
	}
	wantQuota := []codex.Skipped{{Provider: "agy", Model: "claude-opus", Account: "agy", Reason: "quota", Window: "1주 · Claude", ResetsAt: reset}}
	if !reflect.DeepEqual(resp.Skipped, wantQuota) {
		t.Fatalf("agy quota skipped=%+v, want %+v", resp.Skipped, wantQuota)
	}
}

func caseLogModelSkipSummary(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	ctx := contractContext(t)
	at := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)

	runID := seedRun(t, s, "implement", 1)
	events := []struct {
		kind, payload string
	}{
		{"note", `{"model_start":{"Provider":"codex","Model":"gpt-6.1-sol","Effort":"high"}}`},
		{"note", `{"provider_skipped":[{"provider":"codex","model":"gpt-6.1-sol","account":"codex","reason":"quota","window":"1주","resets_at":"2026-11-25T00:00:00Z"},{"provider":"claude","model":"claude-opus","account":"claude","reason":"cooldown","resets_at":"2026-11-24T16:00:00Z"}]}`},
		{"model_response", `{"Provider":"xai","Model":"grok-4","Account":"xai","Status":"completed","Usage":{"Input":100,"Output":10,"Known":{"Input":true,"Output":true}}}`},
		{"model_response", `{"Provider":"xai","Model":"grok-4","Account":"xai","Refresh":true,"Status":"completed","Usage":{"Input":50,"Output":1,"Known":{"Input":true,"Output":true}}}`},
		{"model_response", `{"Provider":"xai","Model":"grok-4","Account":"xai","Status":"completed","Usage":{"Input":120,"Output":12,"Known":{"Input":true,"Output":true}}}`},
	}
	for i, ev := range events {
		designOK(t, s.AppendEvent(ctx, runID, ev.kind, ev.payload, at.Add(time.Duration(i)*time.Second)))
	}

	assertSkipUsageRows(t, dir, runID, 3)

	wantLine := "model codex/gpt-6.1-sol → codex/gpt-6.1-sol@codex(quota 1주 2026-11-25T00:00:00Z), claude/claude-opus@claude(cooldown 2026-11-24T16:00:00Z) → xai/grok-4@xai"
	assertLogContains(t, dir, []string{"log", "G-1/T-1"}, wantLine+"\n", true)
	assertLogContains(t, dir, []string{"log", "G-1/T-1", "--raw"}, "model codex/gpt-6.1-sol →", false)

	// Run without model_start uses planned from provider_skipped even when the first target failed after send.
	run2 := seedRun(t, s, "review", 1)
	designOK(t, s.AppendEvent(ctx, run2, "note", `{"planned":{"provider":"codex","model":"gpt-6.1-sol"},"provider_skipped":[{"provider":"agy","model":"claude-opus","account":"agy","reason":"quota","window":"1주","resets_at":"2026-11-25T00:00:00Z"}]}`, at.Add(10*time.Second)))
	designOK(t, s.AppendEvent(ctx, run2, "model_response", `{"Provider":"hive","Model":"deepseek","Account":"hive","Status":"completed","Tried":[{"Provider":"codex","Model":"gpt-6.1-sol","Account":"codex","ErrorCode":"usage_limit_reached"}]}`, at.Add(11*time.Second)))
	assertLogContains(t, dir, []string{"log", "G-1/T-1", "--run", fmt.Sprint(run2)}, "model codex/gpt-6.1-sol → agy/claude-opus@agy(quota 1주 2026-11-25T00:00:00Z) → hive/deepseek@hive\n", true)

	// Later-turn skip after an earlier successful turn on the planned target preserves the planned target.
	run3 := seedRun(t, s, "review", 2)
	designOK(t, s.AppendEvent(ctx, run3, "model_response", `{"Provider":"codex","Model":"gpt-6.1-sol","Account":"codex","Status":"completed"}`, at.Add(20*time.Second)))
	designOK(t, s.AppendEvent(ctx, run3, "note", `{"planned":{"provider":"codex","model":"gpt-6.1-sol"},"provider_skipped":[{"provider":"agy","model":"claude-opus","account":"agy","reason":"slot"}]}`, at.Add(21*time.Second)))
	designOK(t, s.AppendEvent(ctx, run3, "model_response", `{"Provider":"hive","Model":"deepseek","Account":"hive","Status":"completed"}`, at.Add(22*time.Second)))
	assertLogContains(t, dir, []string{"log", "G-1/T-1", "--run", fmt.Sprint(run3)}, "model codex/gpt-6.1-sol → agy/claude-opus@agy(slot) → codex/gpt-6.1-sol@codex, hive/deepseek@hive\n", true)

	// Legacy note without model_start or planned still formats first skipped → -.
	run4 := seedRun(t, s, "review", 3)
	designOK(t, s.AppendEvent(ctx, run4, "note", `{"provider_skipped":[{"provider":"agy","model":"claude-opus","account":"agy","reason":"slot"}]}`, at.Add(30*time.Second)))
	assertLogContains(t, dir, []string{"log", "G-1/T-1", "--run", fmt.Sprint(run4)}, "model agy/claude-opus → agy/claude-opus@agy(slot) → -\n", true)
}

func assertSkipUsageRows(t *testing.T, dir string, runID int64, want int) {
	t.Helper()
	db, err := openProjectionSQL(dir)
	designOK(t, err)
	defer db.Close()
	var rows int
	designOK(t, db.QueryRow(`SELECT COUNT(*) FROM usage WHERE run_id=?`, runID).Scan(&rows))
	if rows != want {
		t.Fatalf("usage rows = %d, want %d", rows, want)
	}
}

func assertLogContains(t *testing.T, dir string, args []string, needle string, want bool) {
	t.Helper()
	code, out, stderr := invoke(t, dir, args...)
	if code != 0 || stderr != "" || strings.Contains(out, needle) != want {
		t.Fatalf("log %v wantContains(%q)=%t: code=%d stderr=%s\n%s", args, needle, want, code, stderr, out)
	}
}

func caseConsoleSkippedNoteSummary(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, s := projectStore(t)
	seedTask(t, s)
	runID := seedRun(t, s, "implement", 1)
	payload := `{"provider_skipped":[{"provider":"codex","model":"gpt-6.1-sol","account":"codex","reason":"quota","window":"1주","resets_at":"2026-11-25T00:00:00Z"}]}`
	designOK(t, s.AppendEvent(contractContext(t), runID, "note", payload, time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)))

	designOK(t, lang.Save(home, "ko"))
	row := consoleEvent(store.Event{Kind: "note", Payload: payload})
	if row["label"] != "provider_skipped" || row["text"] != "codex/gpt-6.1-sol@codex(quota 1주 2026-11-25T00:00:00Z)" {
		t.Fatalf("ko summary = %+v", row)
	}

	designOK(t, lang.Save(home, "en"))
	var runs []struct{ Events []consoleRow }
	designOK(t, json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/G-1/T-1")), &runs))
	if len(runs) != 1 || len(runs[0].Events) != 1 {
		t.Fatalf("unexpected log api rows: %+v", runs)
	}
	ev := runs[0].Events[0]
	if ev["label"] != "provider_skipped" || ev["text"] != "codex/gpt-6.1-sol@codex(quota 1 week 2026-11-25T00:00:00Z)" {
		t.Fatalf("en summary = %+v", ev)
	}
	logNoKorean(t, fmt.Sprint(ev["text"]))
}
