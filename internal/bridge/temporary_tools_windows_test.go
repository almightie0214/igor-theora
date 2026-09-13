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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectTemporaryToolPipeline(t *testing.T) {
	f := newProductPipelineFixture(t, false, nil, func(c *LocalAPIConfig) { c.TemporaryTools = []crew.ToolID{"workspace.patch"} })
	config := setTemporaryProjectCeiling(t, f)
	ready, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	var turns atomic.Int32
	model := httptest.NewServer(projectBudgetModel(t, temporaryPipelineModel(t, f, ready, release, &turns), nil))
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }); model.Close() })
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root, f.server.runtime.agents.store)
	bundle := registerBudgetTask(t, f)
	select {
	case <-ready:
	case <-time.After(20 * time.Second):
		t.Fatal("worker not reached")
	}
	m := temporaryImplementationManifest(t, f)
	var material crew.SnapshotMaterial
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(material.Tools, crew.ToolID("workspace.patch")) {
		t.Fatal("patch was already granted")
	}
	d := localToolDelegation{Project: "project", Run: m.Admission.Origin.NodeRun.RunID, Command: "task-patch", Tool: "workspace.patch", Reason: "allow patch inside this assigned work only", ExpiresAt: time.Now().Add(time.Hour)}
	var delegated crew.TemporaryResult
	f.api(t, "/api/crew/tools/delegate", d, &delegated)
	releaseOnce.Do(func() { close(release) })
	for deadline := time.Now().Add(8 * time.Second); turns.Load() < 4 && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	if turns.Load() < 4 {
		var reason []byte
		_ = f.server.runtime.database.QueryRow(`SELECT reason FROM studio_loops WHERE run_id=?`, m.ID).Scan(&reason)
		t.Fatalf("worker stopped at turn %d: %s", turns.Load(), reason)
	}
	waitProductCompletion(t, f, bundle)
	if turns.Load() != 4 {
		t.Fatal("unexpected worker invocation count", turns.Load())
	}
	assertTemporaryPipelineEffect(t, f, m)
	assertTemporaryPipelineUsage(t, f, m)
	assertTemporaryPipelineClosed(t, f, m, config)
}

func assertTemporaryPipelineUsage(t *testing.T, f *sessionFixture, m studio.RunManifest) {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result studio.LoopResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.Budget == nil || len(result.Dispatches) != 4 || result.Progress.ToolCalls != 3 {
		t.Fatal("work consumption reset", result)
	}
	workers := *result.Budget
	workers.InvocationMeters = nil
	for _, meter := range result.Budget.InvocationMeters {
		if meter.Purpose != "token_supervision" {
			workers.InvocationMeters = append(workers.InvocationMeters, meter)
		}
	}
	input := workers.InvocationMeterTotal("input")
	output := workers.InvocationMeterTotal("output")
	if input.Known != 12 || output.Known != 28 {
		t.Fatal("cumulative provider usage reset", input, output)
	}
	t.Logf("same Run consumption: input=%+v output=%+v, four model invocations and three Tool calls retained", input, output)
}

func setTemporaryProjectCeiling(t *testing.T, f *sessionFixture) crew.ConfigRevision {
	t.Helper()
	ctx := context.Background()
	root := f.server.runtime.root
	config, err := root.crew.QueryCurrent(ctx, "project")
	if err != nil {
		t.Fatal(err)
	}
	for i := range config.Registry.Agents {
		p := &config.Registry.Agents[i].Tools
		if config.Registry.Agents[i].Role != crew.RoleImplementer {
			continue
		}
		p.ToolCatalog = append(p.ToolCatalog, "workspace.patch")
		p.Scopes.Project = append(p.Scopes.Project, "workspace.patch")
		p.Scopes.RoomVisibility = append(p.Scopes.RoomVisibility, "workspace.patch")
		p.Scopes.Origin = append(p.Scopes.Origin, "workspace.patch")
		p.Scopes.ActiveCapabilities = append(p.Scopes.ActiveCapabilities, "workspace.patch")
	}
	config, err = root.crew.Publish(ctx, crew.PublishCommand{Project: config.Project, Command: "patch-ceiling", ExpectedRevision: config.Revision, SchemaVersion: config.SchemaVersion, Registry: config.Registry, Contracts: config.Contracts, Routes: config.Routes})
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func assertTemporaryPipelineEffect(t *testing.T, f *sessionFixture, m studio.RunManifest) {
	t.Helper()
	ctx := context.Background()
	after, err := f.server.runtime.agents.store.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, after) {
		t.Fatal("original admission rewritten", err)
	}
	admissions, err := f.server.runtime.agents.store.TemporaryToolAdmissions(ctx, m)
	if err != nil || len(admissions) != 1 || admissions[0].Decision.Tool != "workspace.patch" {
		t.Fatal(admissions, err)
	}
	raw, err := os.ReadFile(filepath.Join(m.Admission.Execution.Workspace, "source.txt"))
	if err != nil || string(raw) != "temporary patch\n" {
		t.Fatal(string(raw), err)
	}
	t.Logf("ordinary Task -> Crew delegated/requested workspace.patch -> new Studio Tool admission -> native patch -> same Run/Lane/workspace/context/budget -> Gate/Review/local publication; manifest=%x; temporary admission=%s; fixture provider, real file effect", m.Digest, admissions[0].Decision.Grant)
}

func assertTemporaryPipelineClosed(t *testing.T, f *sessionFixture, m studio.RunManifest, config crew.ConfigRevision) {
	t.Helper()
	ctx := context.Background()
	var states []crew.TemporaryToolState
	f.api(t, "/api/crew/tools/query", localQuery{Project: "project"}, &states)
	if len(states) != 2 {
		t.Fatal(states)
	}
	for _, s := range states {
		if s.State != "ended" {
			t.Fatal("completed work retained authority", s)
		}
	}
	tools, err := f.server.runtime.agents.store.NativeTools(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name == "workspace.patch" {
			t.Fatal("completed work exposes patch")
		}
	}
	current, err := f.server.runtime.root.crew.QueryCurrent(ctx, "project")
	if err != nil || current.Digest != config.Digest {
		t.Fatal("permanent policy changed", err)
	}
}

func temporaryImplementationManifest(t *testing.T, f *sessionFixture) studio.RunManifest {
	t.Helper()
	q, err := f.server.runtime.agents.store.QueryExecution(context.Background(), "project", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range q.Runs {
		m, err := f.server.runtime.agents.store.Manifest(context.Background(), run.Lane, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		var material crew.SnapshotMaterial
		if json.Unmarshal(m.Admission.Crew, &material) == nil && material.Role.ID == crew.RoleImplementer {
			return m
		}
	}
	t.Fatal("no assigned implementation Run")
	return studio.RunManifest{}
}

func temporaryPipelineModel(t *testing.T, f *sessionFixture, ready chan struct{}, release chan struct{}, turns *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var debug struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(raw, &debug)
		t.Logf("worker tools: %+v", debug.Tools)
		if !bytes.Contains(raw, []byte(`"tool_request"`)) {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			f.model(w, r)
			return
		}
		step := turns.Add(1)
		var request struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(raw, &request)
		patch := false
		for _, tool := range request.Tools {
			patch = patch || tool.Name == "workspace_patch"
		}
		if (step == 1 && patch) || (step > 1 && !patch) {
			t.Error("incorrect temporary exposure", step, patch)
		}
		text, tool, args := "", "", ""
		switch step {
		case 1:
			close(ready)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			tool, args = "tool_request", `{"tool":"workspace.patch","reason":"update the existing source in my assigned Task","impact":"one file in the assigned worktree"}`
		case 2:
			if !bytes.Contains(raw, []byte(`Applied`)) {
				t.Error("no application receipt in continuing context")
			}
			tool, args = "workspace_read", `{"path":"source.txt"}`
		case 3:
			tool, args = "workspace_patch", `{"files":[{"path":"source.txt","operation":"update","hunks":[{"old":"base\n","new":"temporary patch\n"}]}]}`
		case 4:
			text = `{"contract":"implementation_result","summary":"patched source using the temporary Tool","reference":"source.txt"}`
		default:
			t.Error("unexpected worker turn", step)
		}
		fmt.Fprint(w, strings.ReplaceAll(developmentStream(text, tool, args), "write-source", fmt.Sprintf("temp-%d", step)))
	}
}
