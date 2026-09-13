//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentFileConfirmationResumesWaitingRun(t *testing.T) {
	rt, b := developmentRuntimeWithReview(t, nil, true)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveFileRecoveryFixture(t, w, r) }))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	repo, _, target := developmentRepository(t)
	bundle := developmentBundle()
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	d := &DevelopmentBinding{Repository: repo, Target: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement, Assignment: "triage"}
	b.Development = d
	q := developmentClaim(t, rt, "file-confirm-resume", developmentResources(bundle, d.WorktreeRoot, repo, target.Key))
	if _, err := rt.database.Exec(`CREATE TRIGGER lose_file_result BEFORE UPDATE ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'lost publication'); END`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	done := startFileRecoveryExecution(ctx, t, rt, q, b)
	command := waitFileRecoveryCommand(ctx, t, rt, q)
	if _, err := rt.database.Exec(`DROP TRIGGER lose_file_result`); err != nil {
		t.Fatal(err)
	}
	api, token, err := rt.newLocalAPI(LocalAPIConfig{Project: "project", Principal: "fixture", AuthorityRevision: "file-recovery", Mutations: true}, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	confirmed := localResult[studio.ToolResult](t, api, token, "/api/run/file-tool/confirm", command)
	if confirmed.Status != studio.ToolFailed {
		t.Fatal(confirmed)
	}
	select {
	case result := <-done:
		if result.err != nil || len(result.receipt.Artifacts) == 0 {
			t.Fatal("same Run did not complete", result.err)
		}
	case <-ctx.Done():
		t.Fatal("confirmation did not resume the waiting native executor", ctx.Err())
	}
	detail, err := rt.root.flow.QueryRunDetail(ctx, "project", "goal", q.RunID)
	if err != nil || detail.Run.State != "succeeded" {
		t.Fatal("original Flow Run did not settle", err, detail)
	}
	preserved := localResult[studio.FileToolRecovery](t, api, token, "/api/run/file-tool/query", command)
	if preserved.OriginalDigest != command.OriginalDigest || preserved.Original.Status != studio.ToolEffectUnknown {
		t.Fatal("original receipt replaced")
	}
	t.Logf("original waiting Flow Run %s resumed by owner confirmation and completed; AgentRun %s; original receipt %x preserved", q.RunID, command.Agent, command.OriginalDigest)
}

type fileRecoveryExecution struct {
	receipt flow.SettleReceipt
	err     error
}

func startFileRecoveryExecution(ctx context.Context, t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) <-chan fileRecoveryExecution {
	t.Helper()
	done := make(chan fileRecoveryExecution, 1)
	go func() {
		r, err := withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
			return rt.agents.executeClaim(ctx, q, b, settlement)
		})
		done <- fileRecoveryExecution{r, err}
	}()
	return done
}

func waitFileRecoveryCommand(ctx context.Context, t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) localFileToolRecovery {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("file executor did not reach its durable waiting boundary", ctx.Err())
		case <-ticker.C:
		}
		m, err := rt.agents.store.NodeRunManifest(ctx, string(q.Project), q.RunID)
		if err != nil {
			continue
		}
		var call, state string
		err = rt.database.QueryRow(`SELECT c.call_id,l.state FROM studio_tool_calls c JOIN studio_loops l USING(run_id) JOIN studio_file_returns r USING(run_id,call_id) WHERE c.run_id=?`, m.ID).Scan(&call, &state)
		if err != nil || state != "waiting" {
			continue
		}
		evidence, err := rt.agents.store.FileToolRecovery(ctx, m.Admission.Lane, m.ID, call)
		if err != nil {
			t.Fatal(err)
		}
		if evidence.Original.Status != studio.ToolEffectUnknown || !evidence.ExecutorReturned {
			t.Fatal("not a lost publication wait", evidence)
		}
		return localFileToolRecovery{localRunQuery: localRunQuery{Project: q.Project, Goal: q.Goal, Run: q.RunID, Agent: m.ID, Limit: 10}, Call: call, OriginalDigest: evidence.OriginalDigest}
	}
}

func serveFileRecoveryFixture(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	var request struct {
		Input []struct{ Type, Output string }
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error(err)
		return
	}
	results := []string{}
	for _, item := range request.Input {
		if item.Type == "function_call_output" {
			results = append(results, item.Output)
		}
	}
	if len(results) == 0 {
		fmt.Fprint(w, developmentStream("", "workspace_write", `{"path":"source.txt","content":"must not overwrite existing"}`))
		return
	}
	if len(results) == 1 {
		var result struct{ Status string }
		if err := json.Unmarshal([]byte(results[0]), &result); err != nil || result.Status != "failed" {
			t.Error("confirmed failure missing", results[0], err)
		}
		fmt.Fprint(w, developmentStream("", "workspace_patch", `{"files":[{"path":"source.txt","operation":"update","hunks":[{"old":"base","new":"resumed"}]}]}`))
		return
	}
	fmt.Fprint(w, developmentStream(`{"contract":"implementation_result","summary":"same Run resumed after confirmation","reference":"submission"}`, "", ""))
}
