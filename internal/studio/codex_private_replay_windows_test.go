package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func privateReplayFixture(t *testing.T) (*Store, CodexDispatchCommand, LoopResult) {
	t.Helper()
	s, c, port := configuredProductionRoute(t, false, func(a *AdmissionCommand, r *admittedRoute) {
	})
	ctx := context.Background()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, strings.ReplaceAll(reasoningSummaryStream(t, true), "workspace.read", "workspace_read"))
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		assertPrivateReplayWire(t, raw)
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	result, err := agent.ExecuteCodex(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "private-probe", WindowSteps: 10}}, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 {
		t.Fatalf("private actor outcome=%s calls=%d err=%v", result.Outcome, calls, err)
	}
	second, err := s.DispatchEvidence(ctx, c.Lane, c.Run, result.Dispatches[1])
	if err != nil {
		t.Fatal(err)
	}
	c.Request, c.Selection = second.OAuth.Request, second.Reservation.Binding.CommandID
	first, err := s.DispatchEvidence(ctx, c.Lane, c.Run, result.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	c.Mappings = first.OAuth.Mappings
	c.Prepared, err = s.Account(ctx, AccountID(second.Reservation.Binding.Route.Account))
	if err != nil {
		t.Fatal(err)
	}
	return s, c, result
}

func assertPrivateReplayWire(t *testing.T, raw []byte) {
	t.Helper()
	var body struct {
		Input []struct{ Type, ID, Encrypted, Output string }
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Error(err)
	}
	text := string(raw)
	if !strings.Contains(text, "synthetic-private") || !strings.Contains(text, "production read fixture") {
		t.Error("missing exact private/Tool result")
	}
	privateAt, resultAt := strings.Index(text, `"id":"p"`), strings.Index(text, `"type":"function_call_output"`)
	if privateAt < 0 || resultAt < privateAt {
		t.Error("private item moved after Tool result")
	}
}

func TestCodexPrivatePolicyActorToolToFinal(t *testing.T) {
	s, c, result := privateReplayFixture(t)
	if result.Output == nil || result.Output.Verdict != "pass" || result.Budget.Steps != 2 {
		t.Fatal("role/meter result")
	}
	second, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, result.Dispatches[1])
	if err != nil {
		t.Fatal(err)
	}
	if second.Context.PrivateContext != "unknown" || second.Context.EstimateScope != "encoded_envelope_only" {
		t.Fatal("private context contribution invented")
	}
	if len(result.Budget.SettlementUnsettled) != 0 || len(result.Budget.UnsettledEffects) != 0 {
		t.Fatal("settlement incomplete")
	}
	resolved, err := s.resolvePrivateReplay(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer clearPrivateReplay(resolved)
	first, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, result.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	original, err := codexContinuationMaterial(first.OAuth, c.Request.Scope)
	if err != nil {
		t.Fatal(err)
	}
	defer clearPrivateReplay(original)
	if !reflect.DeepEqual(resolved, original) {
		t.Fatal("private source bytes changed")
	}
}

func TestCodexPrivateReplayAfterContextUpdate(t *testing.T) {
	s, c, port := configuredProductionRoute(t, false, func(*AdmissionCommand, *admittedRoute) {})
	update := emptyActiveWorkUpdate(initialActiveWorkRevision)
	update.Decisions = []ActiveWorkChange{{Operation: "add", ID: "replay", Value: "retain exact replay"}}
	updateRaw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, nativeCallStream("context_update", "update-context", string(updateRaw)))
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if text := string(raw); !strings.Contains(text, `"call_id":"update-context"`) || !strings.Contains(text, `"type":"function_call_output"`) {
			t.Error("context.update result missing from private replay")
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "context-update-private-replay", WindowSteps: 10}}
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 {
		t.Fatalf("context.update private replay outcome=%s calls=%d err=%v", result.Outcome, calls, err)
	}
	var updates, ordinaryReceipts int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_active_work_updates WHERE run_id=?`, c.Run).Scan(&updates); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=? AND call_id='update-context'`, c.Run).Scan(&ordinaryReceipts); err != nil || updates != 1 || ordinaryReceipts != 0 {
		t.Fatal("runtime control used the wrong durable owner", err, updates, ordinaryReceipts)
	}
	if replay, replayErr := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor); replayErr != nil || !reflect.DeepEqual(replay, result) || calls != 2 {
		t.Fatal("exact loop replay changed context.update history", replayErr, calls)
	}
}

func TestCodexPrivateProjectionBinding(t *testing.T) {
	t.Run("request must equal current Context View", func(t *testing.T) {
		s, command, _ := productionRouteFixture(t)
		var successor ContextView
		if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
			current, err := loadContextView(t.Context(), tx, command.Run, command.ContextView)
			if err != nil {
				return err
			}
			successor = current
			successor.ID, successor.Previous = "", current.ID
			if err = saveContextView(t.Context(), tx, &successor); err != nil {
				return err
			}
			_, err = tx.ExecContext(t.Context(), `UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, successor.ID, command.Run)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		command.ContextView = successor.ID
		if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
			return validateCodexContextRequest(t.Context(), tx, command)
		}); err != nil {
			t.Fatal("owner projection rejected", err)
		}
		command.Request.Content = append(command.Request.Content, InvocationContent{ID: "caller-history", Kind: "text", Role: "assistant", Text: "fabricated"})
		if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
			return validateCodexContextRequest(t.Context(), tx, command)
		}); !errors.Is(err, ErrConflict) {
			t.Fatal("unbound appended history accepted", err)
		}
	})

	t.Run("private replay follows retained public sources", func(t *testing.T) {
		s, command, result := privateReplayFixture(t)
		first, err := s.DispatchEvidence(t.Context(), command.Lane, command.Run, result.Dispatches[0])
		if err != nil {
			t.Fatal(err)
		}
		retired := command
		retired.Request.Content = slices.DeleteFunc(slices.Clone(command.Request.Content), func(item InvocationContent) bool {
			return claimsPrivateSource(item, first.OAuth.Request.ID)
		})
		retired.Request.Private = nil
		retired.Mappings = nil
		refs, err := s.projectPrivateReplay(t.Context(), retired)
		if err != nil || len(refs) != 0 || len(retainedNativeMappings(retired.Request.Content, command.Mappings)) != 0 {
			t.Fatal("retired continuation projection retained private state", refs, err)
		}
		material, err := s.resolvePrivateReplay(t.Context(), retired)
		defer clearPrivateReplay(material)
		if err != nil || len(material) != 0 {
			t.Fatal("retired source restored private material", len(material), err)
		}

		staleRef := retired
		staleRef.Request.Private = slices.Clone(command.Request.Private)
		if material, err = s.resolvePrivateReplay(t.Context(), staleRef); err == nil || len(material) != 0 {
			clearPrivateReplay(material)
			t.Fatal("retired private ref accepted")
		}
		staleMapping := retired
		staleMapping.Mappings = slices.Clone(command.Mappings)
		if material, err = s.resolvePrivateReplay(t.Context(), staleMapping); err == nil || len(material) != 0 {
			clearPrivateReplay(material)
			t.Fatal("retired native mapping accepted")
		}
	})
}

func TestCodexPrivateResolutionRejectsForeignProvenance(t *testing.T) {
	s, c, _ := privateReplayFixture(t)
	for _, mode := range []string{"principal", "model", "protocol", "run", "ref", "omit", "body", "public-order", "tool-result"} {
		t.Run(mode, func(t *testing.T) {
			raw, _ := json.Marshal(c)
			var bad CodexDispatchCommand
			if err := json.Unmarshal(raw, &bad); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "principal":
				bad.Request.Scope.Principal = "foreign"
			case "model":
				bad.Request.Scope.Model = "foreign"
			case "protocol":
				bad.Request.Scope.Protocol = "unsupported"
			case "run":
				bad.Run = "foreign"
			case "ref":
				bad.Request.Private[0].Reference = "foreign"
			case "omit":
				bad.Request.Private = nil
			case "body":
				bad.Private = []CodexPrivateMaterial{{ExactBody: []byte(`{}`)}}
			case "public-order":
				n := len(bad.Request.Content)
				bad.Request.Content[n-2], bad.Request.Content[n-3] = bad.Request.Content[n-3], bad.Request.Content[n-2]
			case "tool-result":
				bad.Request.Content[len(bad.Request.Content)-1].Result.Output = "forged"
			}
			if out, err := s.resolvePrivateReplay(context.Background(), bad); err == nil || len(out) != 0 {
				t.Fatal("foreign private provenance accepted")
			}
		})
	}
}

func TestCodexPrivatePolicyPreservesUnknownAndExplicitBudget(t *testing.T) {
	r, _, _ := exactPrivateFixture()
	limit := &BudgetLimit{Value: 1000000}
	for _, b := range []BudgetSummary{{Unsettled: []string{"unknown"}}, {UnsettledEffects: []string{"unknown"}}, {SettlementUnsettled: []string{"unknown"}}, {Limits: BudgetSnapshot{InputTokens: limit}}, {Limits: BudgetSnapshot{OutputTokens: limit}}, {Limits: BudgetSnapshot{ReasoningTokens: limit}}, {Limits: BudgetSnapshot{CostMicros: limit}}} {
		if b.InvocationBudgetStop(r) == "" {
			t.Fatal("private policy erased unknown/hard cap")
		}
	}
}

func TestCodexPrivateResolverPreservesUnknownBudgetFence(t *testing.T) {
	s, c, _ := privateReplayFixture(t)
	ctx := context.Background()
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"effect", "settlement", "usage"} {
		var budget BudgetSummary
		if err := json.Unmarshal(raw, &budget); err != nil {
			t.Fatal(err)
		}
		switch field {
		case "effect":
			budget.UnsettledEffects = []string{"unknown"}
		case "settlement":
			budget.SettlementUnsettled = []string{"unknown"}
		case "usage":
			budget.Unsettled = []string{"unknown"}
		}
		if err := s.transaction(ctx, func(tx *sql.Tx) error { return saveBudget(ctx, tx, c.Run, &budget) }); err != nil {
			t.Fatal(err)
		}
		if out, err := s.resolvePrivateReplay(ctx, c); err == nil || len(out) != 0 {
			t.Fatal("unknown budget released private input", field)
		}
	}
}

func TestCodexPrivateResolverRejectsAnotherAccountAndRun(t *testing.T) {
	s, c, _ := privateReplayFixture(t)
	ctx := context.Background()
	other, _ := observedAccount(t, s, "other")
	if other.ID == c.Prepared.ID {
		t.Fatal("different account fixture")
	}
	bad := c
	bad.Prepared = other
	if material, err := s.resolvePrivateReplay(ctx, bad); err == nil || len(material) != 0 {
		t.Fatal("foreign account private accepted")
	}
	manifest, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	crew, err := CaptureCrewMaterial(manifest.Admission.Crew, manifest.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	origin := manifest.Admission.Origin
	node := *origin.NodeRun
	node.RunID = "other-real-node-run"
	origin.NodeRun = &node
	run, err := s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: origin, Crew: crew, Execution: manifest.Admission.Execution, ContextView: manifest.Admission.ContextView, Budget: manifest.Admission.Budget})
	if err != nil {
		t.Fatal(err)
	}
	bad = c
	bad.Run = run.ID
	if material, err := s.resolvePrivateReplay(ctx, bad); err == nil || len(material) != 0 {
		t.Fatal("foreign admitted Run private accepted")
	}
}
