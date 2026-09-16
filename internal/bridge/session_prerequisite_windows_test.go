//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionMissingPrerequisitePipeline(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, false, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	installPrerequisiteModel(t, f)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	waitPrerequisitePublication(t, f)
}

func waitPrerequisitePublication(t *testing.T, f *sessionFixture) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[f.bundle.Tasks[0].ID] == flow.TaskSucceeded {
			assertPrerequisitePipeline(t, f)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	items, _ := f.server.runtime.root.flow.QueryPrerequisites(ctx, "project")
	t.Logf("prerequisites: %+v", items)
	state, _ := f.server.runtime.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
	for id, n := range state.Nodes {
		detail, _ := f.server.runtime.root.flow.QueryRunDetail(ctx, "project", f.bundle.ID, n.LatestRun)
		t.Logf("node %s %+v detail=%+v", id, n, detail)
	}
	t.Fatal("missing prerequisite pipeline did not reach publication")
}

type prerequisiteTestLog struct{ t *testing.T }

func (l prerequisiteTestLog) Write(raw []byte) (int, error) {
	l.t.Log(string(raw))
	return len(raw), nil
}

func installPrerequisiteModel(t *testing.T, f *sessionFixture, invalidFirst ...bool) func() {
	t.Helper()
	var mu sync.Mutex
	calls := map[string]int{}
	analysisCalls := 0
	worker := func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var request struct{ Tools []struct{ Name string } }
		if json.Unmarshal(raw, &request) != nil {
			t.Error("bad request")
			return
		}
		if len(request.Tools) == 0 {
			mu.Lock()
			analysisCalls++
			invalid := len(invalidFirst) > 0 && invalidFirst[0] && analysisCalls == 1
			mu.Unlock()
			body := prerequisiteDesignResponse(t, f, invalid)
			fmt.Fprint(w, developmentStream(string(body), "", ""))
			return
		}
		write := false
		for _, tool := range request.Tools {
			write = write || tool.Name == "workspace_write"
		}
		if !write {
			fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed exact candidate","verdict":"pass","findings":[]}`, "", ""))
			return
		}
		phase := prerequisiteWorkerPhase(t, f)
		mu.Lock()
		calls[phase]++
		count := calls[phase]
		mu.Unlock()
		if count == 1 {
			path, content := "partial.txt", "partial B work\n"
			if phase == "C" {
				path, content = "prerequisite.txt", "answer=42\n"
			}
			if phase == "resume" {
				if !strings.Contains(string(raw), "answer=42") {
					t.Error("B did not receive C resolution")
				}
				path, content = "resolved.txt", "resolved=42\n"
			}
			args, _ := json.Marshal(map[string]string{"path": path, "content": content})
			fmt.Fprint(w, developmentStream("", "workspace_write", string(args)))
			return
		}
		if phase == "B" {
			body, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "B wrote partial work but needs a missing prerequisite", Stop: &studio.WorkStop{Reason: "missing input", Completed: []string{"partial B work"}, Remaining: []string{"finish B"}, Evidence: []string{"missing answer"}, ResumeCondition: "derived answer is accepted", NextAction: "produce the prerequisite", MissingPrerequisite: &studio.MissingPrerequisiteReport{Reason: "missing answer", Resume: "retain partial B work; use the derived answer"}}})
			fmt.Fprint(w, developmentStream(string(body), "", ""))
			return
		}
		summary := "B used the derived answer"
		if phase == "C" {
			summary = "answer=42; missing derivation resolved"
		}
		body, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: summary, Reference: "owned workspace"})
		fmt.Fprint(w, developmentStream(string(body), "", ""))
	}
	server := httptest.NewServer(projectBudgetModel(t, worker, nil))
	t.Cleanup(server.Close)
	bind := func() {
		rt := f.server.runtime
		studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), server.Client(), server.URL}})
		rt.agents = newAgentRuntime(rt.root)
	}
	bind()
	return bind
}

func prerequisiteDesignResponse(t *testing.T, f *sessionFixture, invalid bool) []byte {
	t.Helper()
	items, err := f.server.runtime.root.flow.QueryPrerequisites(context.Background(), "project")
	if err != nil || len(items) != 1 || items[0].Analysis == nil {
		t.Error("design source unavailable", err)
		return nil
	}
	n := items[0]
	state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", n.Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := f.server.runtime.agents.store.NodeRunManifest(context.Background(), "project", state.Nodes[n.Analysis.Node].LatestRun)
	if err != nil {
		t.Fatal(err)
	}
	var admission flow.GraphRevision
	if err = json.Unmarshal(manifest.Admission.Origin.NodeRun.ExecutionGraph, &admission); err != nil {
		t.Fatal(err)
	}
	design := flow.PrerequisiteDesign{Source: n.Source.Run, ExpectedRevision: admission, After: n.Source.After, Before: n.Source.Node, Reason: "the same Task needs the missing value", Work: "Produce answer=42 in prerequisite.txt", Result: "answer=42 and explanation", Role: "implementer", Input: "specification", Output: "implementation"}
	if invalid {
		design.Before = "wrong-node"
	}
	body, _ := json.Marshal(map[string]any{"contract": "repair_proposal", "summary": "insert the missing value derivation", "action": "insert_prerequisite", "prerequisite": design})
	return body
}

func prerequisiteWorkerPhase(t *testing.T, f *sessionFixture) string {
	t.Helper()
	ctx := context.Background()
	items, err := f.server.runtime.root.flow.QueryPrerequisites(ctx, "project")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || items[0].Applied == nil {
		return "B"
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", items[0].Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if state.Nodes[items[0].Applied.Node].RunState == "succeeded" {
		return "resume"
	}
	return "C"
}

func assertPrerequisitePipeline(t *testing.T, f *sessionFixture) {
	t.Helper()
	ctx := context.Background()
	owner := f.server.runtime.root.flow
	items, err := owner.QueryPrerequisites(ctx, "project")
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if !item.Released || item.Applied == nil || item.Proposal == nil {
		t.Fatal("missing checkpoints", item)
	}
	previous, err := f.server.runtime.agents.store.NodeRunManifest(ctx, "project", item.Source.Run)
	if err != nil {
		t.Fatal(err)
	}
	state, err := owner.QueryRuntime(ctx, "project", item.Source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.server.runtime.agents.store.NodeRunManifest(ctx, "project", state.Nodes[item.Source.Node].LatestRun)
	if err != nil {
		t.Fatal(err)
	}
	if previous.ID == next.ID || previous.Admission.Lane != next.Admission.Lane || previous.Admission.CrewDigest != next.Admission.CrewDigest || previous.Admission.Execution.Workspace != next.Admission.Execution.Workspace || next.Admission.Budget.PreviousRun != previous.ID {
		t.Fatal("B continuity lost", previous, next)
	}
	if reflect.DeepEqual(previous.Admission.Origin.NodeRun.Inputs, next.Admission.Origin.NodeRun.Inputs) {
		t.Fatal("C input absent")
	}
	assertPrerequisiteWorkAndPublication(t, f, next)
	t.Log("ordinary API/Flow/Studio/Maestro pipeline: B partial work -> settled block -> Conductor design -> atomic C insertion -> release -> C -> same B Lane/workspace and budget lineage -> fresh Gate/independent Review -> actual target; provider wire fixture, no live provider")
}

func assertPrerequisiteWorkAndPublication(t *testing.T, f *sessionFixture, next studio.RunManifest) {
	t.Helper()
	proof, err := f.server.runtime.agents.store.InspectRepairSource(context.Background(), "project", next.Admission.Origin.NodeRun.RunID, studio.BudgetSnapshot{})
	if err != nil {
		t.Fatal(err)
	}
	if !proof.EffectsSettled || proof.Budget.Steps < 4 || len(proof.Budget.InvocationMeters) < 4 {
		t.Fatal("lost cumulative B use", proof.Budget)
	}
	data, err := os.ReadFile(filepath.Join(next.Admission.Execution.Workspace, "partial.txt"))
	if err != nil || string(data) != "partial B work\n" {
		t.Fatal(string(data), err)
	}
	head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef)
	content := developmentGit(t, f.target.GitRepository, "show", strings.TrimSpace(head)+":resolved.txt")
	if !strings.Contains(content, "resolved=42") {
		t.Fatal("actual target lacks resumed result", content)
	}
	partial := developmentGit(t, f.target.GitRepository, "show", strings.TrimSpace(head)+":partial.txt")
	if !strings.Contains(partial, "partial B work") {
		t.Fatal("partial work not published")
	}
}
