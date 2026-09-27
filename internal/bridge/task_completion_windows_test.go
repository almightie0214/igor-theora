//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Seed the preserved no-admission boundary through Flow commands, then exercise
// Start and actual execution through the ordinary product server and scheduler.
func TestTaskCompletionProductFreshAfterFailedInvestigation(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	source, analysis := seedCompletionFailure(t, f)
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: source.Project, Goal: source.Goal, Task: source.Task}
	if _, err := f.server.runtime.root.flow.StopExecution(t.Context(), f.server.handler.flowCaller(), flow.StopExecutionCommand{Target: target, CommandID: "fixture-hold", Reason: "await the operator Start"}); err != nil {
		t.Fatal(err)
	}
	restartCompletionFixture(t, f)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	command := sessionStartCommand(t, f.server, target, "one-completion-start")
	receipt := startSessionExecution(t, f.server, command)
	if len(receipt.Paths) != 1 {
		t.Fatal("Start lost the Task completion obligation", receipt)
	}
	awaitFreshCompletionManifest(t, f, source, analysis)
	waitProductCompletion(t, f, f.bundle)
}

func restartCompletionFixture(t *testing.T, f *sessionFixture) {
	t.Helper()
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.server, f.token, err = StartLocalAPI(context.Background(), f.config, f.session.API)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(projectBudgetModel(t, f.model, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func awaitFreshCompletionManifest(t *testing.T, f *sessionFixture, source, analysis flow.ExecutionRequest) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		lineage, err := f.server.runtime.root.flow.QueryTaskCompletionLineage(t.Context(), source.Project, source.Goal, source.Task)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range lineage.Runs {
			if run.Stage != flow.DevelopmentImplement || run.Node == source.Node {
				continue
			}
			manifest, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), string(source.Project), run.Run)
			if err == nil && manifest.Admission.Recovery != nil {
				assertCompletionHistory(t, f, source, analysis)
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("accepted Start never reached a fresh Studio admission", f.server.development.observe())
}

func assertCompletionHistory(t *testing.T, f *sessionFixture, requests ...flow.ExecutionRequest) {
	t.Helper()
	for _, prior := range requests {
		detail, err := f.server.runtime.root.flow.QueryRunDetail(t.Context(), prior.Project, prior.Goal, prior.RunID)
		if err != nil || detail.EffectState != "settled" || detail.Class == "success" {
			t.Fatal("fresh work rewrote original outcome", detail, err)
		}
	}
}
