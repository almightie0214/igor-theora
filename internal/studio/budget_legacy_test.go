package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBudgetLegacyAdmissionReplayKeepsIdentity(t *testing.T) {
	for _, version := range []string{"a830d52", "original-base", "current"} {
		t.Run(version, func(t *testing.T) {
			_, s := openJournal(t, filepath.Join(t.TempDir(), "legacy.sqlite"))
			c := manifestFixture(t, s)
			a, err := admissionSnapshot(c)
			if err != nil {
				t.Fatal(err)
			}
			m := RunManifest{ID: "legacy-run"}
			raw, _ := json.Marshal(a)
			if version != "current" {
				raw = bytes.Replace(raw, []byte(`"Pricing":null,`), nil, 1)
			}
			if version == "original-base" {
				raw = bytes.Replace(raw, []byte(`"PreviousRun":"",`), nil, 1)
			}
			if _, err = s.db.Exec(`INSERT INTO studio_runs(run_id,project,node_run,lane,admission) VALUES(?,?,?,?,?)`, m.ID, c.Lane.Room.Project, c.Origin.NodeRun.RunID, c.Lane.ID, raw); err != nil {
				t.Fatal(err)
			}
			reopened, err := OpenStore(context.Background(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			again, err := reopened.Admit(context.Background(), c)
			if err != nil || again.ID != m.ID || again.Digest != sha256.Sum256(raw) {
				t.Fatalf("legacy replay %+v %v", again, err)
			}
			c.Budget.MaxSteps = &BudgetLimit{Value: 1, Source: "changed", Principal: "owner", Reason: "not replay"}
			if _, err = s.Admit(context.Background(), c); err == nil {
				t.Fatal("changed legacy admission accepted")
			}
		})
	}
}

func TestBudgetLegacyCheckpointOriginSurvivesSuccessors(t *testing.T) {
	s, c, port := loopFixture(t)
	b := BudgetSnapshot{Source: "request", MaxSteps: &BudgetLimit{Value: 1, Source: "request", Principal: "owner", Reason: "probe"}}
	c = budgetRun(t, s, c, b)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replyLoop(w, `{"kind":"tool","tool":{"name":"workspace.write","path":"legacy-checkpoint","content":"material"}}`)
	}))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	first, err := e.Execute(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	first.Budget.CheckpointRun = ""
	raw, _ := json.Marshal(first.Budget)
	if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET summary=? WHERE head=?`, raw, c.Run); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(first)
	if _, err = s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, c.Run); err != nil {
		t.Fatal(err)
	}
	next := budgetSuccessor(t, s, c, "legacy-checkpoint-next", "", b)
	r, err := e.Execute(context.Background(), next)
	if err != nil || r.Budget.CheckpointRun != c.Run || !reflect.DeepEqual(r.Budget.Checkpoint, first.Budget.Checkpoint) {
		t.Fatalf("legacy origin %+v %v", r.Budget, err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := reopened.ProgressCheckpoint(context.Background(), c.Lane, r.Budget.CheckpointRun, r.Budget.Checkpoint.Step)
	if err != nil || checkpoint != first.Budget.Checkpoint {
		t.Fatal("summary cannot retrieve inherited checkpoint", err)
	}
	b.MaxSteps = &BudgetLimit{Value: 2, Source: "request", Principal: "owner", Reason: "extension"}
	third := budgetSuccessor(t, reopened, c, "legacy-third", "extension", b)
	claimed, fresh, err := reopened.beginLoop(context.Background(), third)
	if err != nil || !fresh || claimed.Budget.CheckpointRun != c.Run {
		t.Fatalf("third %+v %v", claimed, err)
	}
}

func TestBudgetLegacyUnknownCostStaysUnknownAfterKnownResponse(t *testing.T) {
	s, c, port := loopFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "legacy-cost", "object": "chat.completion", "model": "gpt-4.1-2025-04-14", "service_tier": "default", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": reviewTerminal}}}, "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 10, "total_tokens": 20, "prompt_tokens_details": map[string]int{"cached_tokens": 0}, "completion_tokens_details": map[string]int{"reasoning_tokens": 0}}})
	}))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	r, err := e.Execute(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	// a830d52 persisted null cost, but had no per-dimension uncertainty list.
	r.Budget.ReasoningTokens = nil
	r.Budget.ReasoningUnsettled = nil
	r.Budget.CostUnsettled = nil
	r.Budget.CostMicros = nil
	r.Budget.CostNanoUSD = 0
	raw, _ := json.Marshal(r.Budget)
	if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET summary=? WHERE head=?`, raw, c.Run); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(r)
	if _, err = s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, c.Run); err != nil {
		t.Fatal(err)
	}
	b := r.Budget.Limits
	p, _ := StandardPricing("gpt-4.1-2025-04-14")
	b.Pricing = &p
	next := budgetSuccessor(t, s, c, "priced-after-legacy", "pricing-approval", b)
	r, err = e.Execute(context.Background(), next)
	if err != nil || r.Outcome != "completed" || r.Budget.CostMicros != nil || len(r.Budget.CostUnsettled) == 0 {
		t.Fatalf("legacy uncertainty lost %+v %v", r.Budget, err)
	}
	reopened, reopenErr := OpenStore(context.Background(), s.db)
	if reopenErr != nil {
		t.Fatal(reopenErr)
	}
	e = NewAgentExecutor(reopened, loopHTTP(reopened, server.URL), port)
	replay, replayErr := e.Execute(context.Background(), next)
	if replayErr != nil || !reflect.DeepEqual(r, replay) {
		t.Fatalf("legacy replay %+v %v", replay, replayErr)
	}
	b.CostMicros = &BudgetLimit{Value: 100000, Source: "new", Principal: "owner", Reason: "cap after unknown"}
	last := budgetSuccessor(t, s, next, "capped-after-legacy", "new-cap", b)
	r, err = e.Execute(context.Background(), last)
	if err != nil || r.Budget.Reason != "usage_unsettled" || len(r.Dispatches) != 0 {
		t.Fatalf("legacy cap bypass %+v %v", r, err)
	}
}
