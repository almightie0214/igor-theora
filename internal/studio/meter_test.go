package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

const reasoningModel = "gpt-5-mini-2025-08-07"

func meteredRun(t *testing.T, s *Store, c LoopCommand, b BudgetSnapshot) LoopCommand {
	t.Helper()
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	var material map[string]any
	_ = json.Unmarshal(a.Crew, &material)
	material["Route"].(map[string]any)["Model"] = reasoningModel
	raw, _ := json.Marshal(material)
	crew, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	account, err := s.Account(context.Background(), "account-a")
	if err != nil {
		t.Fatal(err)
	}
	account.Spec.Models = append(account.Spec.Models, reasoningModel)
	if _, err = s.PublishAccount(context.Background(), AccountCommand{Command: "meter-account", ID: account.ID, ExpectedRevision: account.Revision, Spec: account.Spec}); err != nil {
		t.Fatal(err)
	}
	a.Origin.NodeRun.RunID = "meter-run"
	m, err = s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = m.ID
	c.MaxOutputTokens = 128
	return c
}

func replyMeter(w http.ResponseWriter, text string, details bool, tier string) {
	usage := map[string]any{"prompt_tokens": 10, "completion_tokens": 100, "total_tokens": 110}
	if details {
		usage["prompt_tokens_details"] = map[string]int{"cached_tokens": 4}
		usage["completion_tokens_details"] = map[string]int{"reasoning_tokens": 80}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"id": "meter-reply", "object": "chat.completion", "model": reasoningModel, "service_tier": tier, "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}}, "usage": usage})
}

func meterBudget() BudgetSnapshot {
	p, _ := StandardPricing(reasoningModel)
	return BudgetSnapshot{Source: "meter-approval", Pricing: &p, CostMicros: &BudgetLimit{Value: 100000, Source: "operator", Principal: "owner", Reason: "meter fixture"}, ReasoningTokens: &BudgetLimit{Value: 128, Source: "operator", Principal: "owner", Reason: "meter fixture"}}
}

func TestMeterHTTPAccountingExhaustionAndReplay(t *testing.T) {
	s, c, port := loopFixture(t)
	b := meterBudget()
	c = meteredRun(t, s, c, b)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replyMeter(w, `{"kind":"tool","tool":{"name":"workspace.write","path":"meter","content":"evidence"}}`, true, "default")
	}))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	r, err := e.Execute(context.Background(), c)
	if err != nil || r.Outcome != "budget_exhausted" || r.Budget.Reason != "token_limit" {
		t.Fatalf("%+v %v", r, err)
	}
	// 6*250 + 4*25 + 100*2000 nano USD; reasoning is a subset, never charged twice.
	if r.Budget.CostNanoUSD != 201600 || *r.Budget.CostMicros != 202 || *r.Budget.ReasoningTokens != 80 {
		t.Fatalf("%+v", r.Budget)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	e = NewAgentExecutor(reopened, loopHTTP(reopened, server.URL), port)
	again, err := e.Execute(context.Background(), c)
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatalf("replay %+v %v", again, err)
	}
	b.ReasoningTokens = nil
	b.CostMicros = &BudgetLimit{Value: 201, Source: "operator", Principal: "owner", Reason: "revised cumulative ceiling"}
	next := budgetSuccessor(t, reopened, c, "meter-next", "new-meter-approval", b)
	r, err = e.Execute(context.Background(), next)
	if err != nil || r.Budget.Reason != "cost_limit" || r.Budget.CostNanoUSD != 201600 || len(r.Dispatches) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestMeterMissingDetailsAndTierRemainUnsettled(t *testing.T) {
	for _, details := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "unexpected-tier"}[details], func(t *testing.T) {
			s, c, port := loopFixture(t)
			b := meterBudget()
			c = meteredRun(t, s, c, b)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { replyMeter(w, reviewTerminal, details, "priority") }))
			defer server.Close()
			e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
			r, _ := e.Execute(context.Background(), c)
			if r.Outcome != "budget_exhausted" || r.Budget.Reason != "usage_unsettled" || r.Budget.CostMicros != nil || len(r.Budget.CostUnsettled) != 1 || r.Budget.Resumable {
				t.Fatalf("%+v", r)
			}
			next := budgetSuccessor(t, s, c, "missing-next", "new", b)
			if _, err := e.Execute(context.Background(), next); err == nil {
				t.Fatal("unknown cost refilled")
			}
		})
	}
}

func TestMeterOverflowAndProvenance(t *testing.T) {
	p, _ := StandardPricing(reasoningModel)
	if _, ok := pricedTokens(p, math.MaxUint64, 0, 0); ok {
		t.Fatal("overflow accepted")
	}
	p.OutputNanoUSD = 0
	if validatePricing(&p) == nil {
		t.Fatal("forged tariff accepted")
	}
	if _, err := StandardPricing("unknown-model"); err == nil {
		t.Fatal("unknown model priced")
	}
}

func TestMeterReasoningWireKeepsRolesAndOutputBound(t *testing.T) {
	input := ChatInput{Model: reasoningModel, Messages: []ChatMessage{{Role: "system", Content: "policy"}, {Role: "user", Content: "request"}}, MaxOutputTokens: 128}
	raw, err := EncodeChat(input)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []ChatMessage
		Tier     string `json:"service_tier"`
		Max      int    `json:"max_completion_tokens"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Messages[0].Role != "developer" || input.Messages[0].Role != "system" || body.Tier != "default" || body.Max != 128 {
		t.Fatal(string(raw))
	}
}

func TestMeterUnknownUncappedHistoryCannotBecomeZero(t *testing.T) {
	s, c, port := loopFixture(t)
	b := BudgetSnapshot{Source: "uncapped"}
	c = meteredRun(t, s, c, b)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { replyMeter(w, reviewTerminal, false, "default") }))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	r, err := e.Execute(context.Background(), c)
	if err != nil || r.Outcome != "completed" || len(r.Budget.CostUnsettled) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	next := budgetSuccessor(t, s, c, "new-caps", "approve-caps", meterBudget())
	r, err = e.Execute(context.Background(), next)
	if err != nil || r.Budget.Reason != "usage_unsettled" || r.Budget.ReasoningTokens != nil || r.Budget.CostMicros != nil || len(r.Dispatches) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestMeterInvalidDetailsCannotBeCharged(t *testing.T) {
	for _, value := range []int64{-1, 11} {
		input, output, total := int64(10), int64(20), int64(30)
		w := &chatWireUsage{Input: &input, Output: &output, Total: &total}
		w.PromptDetails = &struct {
			Cached *int64 `json:"cached_tokens"`
		}{&value}
		if _, err := decodeChatUsage(w); err == nil {
			t.Fatal("invalid cached subset accepted")
		}
	}
}
