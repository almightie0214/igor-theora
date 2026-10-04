//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type developmentWire struct {
	bootstrap *productionWireFixture
	client    *http.Client
	url       string
}

func (w developmentWire) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return w.bootstrap.RoundTrip(r)
	}
	next, err := http.NewRequestWithContext(r.Context(), r.Method, w.url, r.Body)
	if err != nil {
		return nil, err
	}
	next.Header = r.Header.Clone()
	return w.client.Do(next)
}

func developmentStream(text, tool, arguments string) string {
	return developmentStreamIDs(text, tool, arguments, "item", "write-source")
}

func developmentStreamID(text, tool, arguments, id string) string {
	return developmentStreamIDs(text, tool, arguments, "item", id)
}

func developmentStreamIDs(text, tool, arguments, itemID, callID string) string {
	item := map[string]any{"id": itemID, "type": "message", "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": text}}}
	added := map[string]any{"id": itemID, "type": "message"}
	if tool != "" {
		item = map[string]any{"id": itemID, "type": "function_call", "status": "completed", "call_id": callID, "name": tool, "arguments": arguments}
		added = map[string]any{"id": itemID, "type": "function_call", "call_id": callID, "name": tool, "arguments": ""}
	}
	events := []any{map[string]any{"type": "response.created", "response": map[string]any{"id": "response", "status": "in_progress"}}, map[string]any{"type": "response.output_item.added", "output_index": 0, "item": added}, map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item}, map[string]any{"type": "response.completed", "response": map[string]any{"id": "response", "status": "completed", "output": []any{item}, "usage": map[string]int{"input_tokens": 3, "output_tokens": 7}}}}
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func developmentGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=", "-c", "user.name=fixture", "-c", "user.email=fixture@localhost"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func developmentRepository(t *testing.T) (string, string, studio.IntegrationGitTarget) {
	t.Helper()
	repo := t.TempDir()
	developmentGit(t, repo, "init", "-q", "-b", "main")
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"cmd/structurecheck", "internal/structurecheck"} {
		err = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || strings.HasSuffix(path, "_test.go") || !strings.HasSuffix(path, ".go") {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			target := filepath.Join(repo, relative)
			if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, raw, 0600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"go.mod": "module github.com/almightie0214/igor-theora\n\ngo 1.26\n", "source.txt": "base\n"} {
		if err = os.WriteFile(filepath.Join(repo, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	developmentGit(t, repo, "add", "-A")
	developmentGit(t, repo, "commit", "-qm", "base")
	base := developmentGit(t, repo, "rev-parse", "HEAD")
	targetRepo := filepath.Join(t.TempDir(), "target.git")
	developmentGit(t, repo, "clone", "--bare", "--no-local", repo, targetRepo)
	target, err := studio.PinIntegrationGitTarget(context.Background(), "target", targetRepo, "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	return repo, base, target
}

func developmentBundle() flow.GoalBundle {
	b := flow.GoalBundle{Project: "project", ID: "goal", Key: "goal", Objective: "develop and publish exact reviewed candidate", Graph: flow.GraphRevision{ID: "tasks", Revision: 1}}
	g := flow.WorkflowSpecification{Development: &flow.DevelopmentWorkflowTemplate{IntegrationGitTargetKey: "target"}}
	policy := &flow.RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: flow.ExhaustedPark}
	input := flow.WorkUnit{ID: "input", Key: "input", ExecutorKey: "input", Policy: policy, Outcomes: []string{"done"}}
	for _, p := range []struct{ name, kind string }{{"specification", "task_specification"}, {"workspace", "workspace_receipt"}, {"target", "integration_target"}} {
		input.Outputs = append(input.Outputs, flow.Port{Name: p.name, Type: "flow.development." + p.kind})
	}
	g.Units = append(g.Units, input)
	producers := map[string]flow.WorkID{"specification": "input", "workspace": "input", "target": "input"}
	stages := []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish}
	outcomes := []string{"submitted", "finalized", "clean", "gate_passed", "pass"}
	for i, stage := range stages {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.WorkUnit{ID: flow.WorkID(stage), Key: flow.WorkKey(stage), ExecutorKey: "test-script", Policy: policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, outcome := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(outcome))
		}
		for _, p := range n.Inputs {
			g.Requirements = append(g.Requirements, flow.WorkDependency{From: producers[p.Name], To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
		for _, p := range n.Outputs {
			producers[p.Name] = n.ID
		}
		if i > 0 {
			g.Requirements = append(g.Requirements, flow.WorkDependency{From: flow.WorkID(stages[i-1]), To: n.ID, Kind: flow.OnOutcome, Outcome: outcomes[i-1]})
		}
		g.Units = append(g.Units, n)
		g.Development.Units = append(g.Development.Units, flow.DevelopmentWorkBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: stage, ExecutorKey: n.ExecutorKey, Policy: *policy})
	}
	g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: flow.DevelopmentFix, ExecutorKey: "test-script", Policy: *policy})
	g.Required = []flow.WorkID{flow.WorkID(flow.DevelopmentPublish)}
	b.Tasks = []flow.Task{{ID: "task", Key: "task", Objective: "write source.txt and preserve all checker files", Workflow: g}}
	return b
}

func developmentRuntimeFixture(t *testing.T, inventory ...string) (*bridgeRuntime, AgentBinding) {
	rt, binding, _, _, _ := developmentRuntime(t, nil, nil, 0, inventory...)
	return rt, binding
}

func developmentRuntimeWithReview(t *testing.T, review func() string, general ...bool) (*bridgeRuntime, AgentBinding) {
	rt, binding, _, _, _ := developmentRuntime(t, review, general, 0)
	return rt, binding
}

func developmentPagingRuntimeFixture(t *testing.T) (*bridgeRuntime, AgentBinding, func(string)) {
	rt, binding, wire, account, reviewSource := developmentRuntime(t, nil, nil, 5)
	prepareReviewer := func(source string) {
		*reviewSource = source
		wire.autoCompact = 0
		if _, err := rt.agents.store.ObserveCodex(t.Context(), account); err != nil {
			t.Fatal(err)
		}
	}
	return rt, binding, prepareReviewer
}

func developmentModelHandler(t *testing.T, review func() string, general []bool, pagingWrites int, reviewSource *string, inventory ...string) http.HandlerFunc {
	var pagingMu sync.Mutex
	pagingSteps := map[bool]int{}
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var request struct {
			Tools []struct{ Name string }
			Input []struct{ Type string }
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Error(err)
			http.Error(w, "bad request", 400)
			return
		}
		if len(general) > 0 && general[0] && serveGeneralDevelopment(t, w, raw) {
			return
		}
		write, results := developmentRequestState(request.Tools, request.Input)
		if developmentPagingResponse(t, w, raw, write, pagingWrites, *reviewSource, pagingSteps, &pagingMu) {
			return
		}
		if write && results == 0 {
			arguments, _ := json.Marshal(map[string]string{"path": "nested/parents/" + r.Header.Get("session-id") + ".txt", "content": "implemented\n"})
			fmt.Fprint(w, developmentStream("", "workspace_write", string(arguments)))
			return
		}
		output := `{"contract":"findings_and_verdict","summary":"reviewed exact packet","verdict":"pass","findings":[]}`
		if write {
			output = `{"contract":"implementation_result","summary":"source written","claims":[{"claim":"the requested source record was written","evidence_refs":[]}],"unverified":["live provider behavior"]}`
			if strings.Contains(string(raw), `revised_artifact`) {
				output = `{"contract":"revised_artifact","summary":"source written","dispositions":[{"finding":"f","status":"applied","evidence":"verified the source and applied the requested repair"}]}`
			} else if strings.Contains(string(raw), "missing evidence") {
				output = `{"contract":"implementation_result","summary":"source written","dispositions":[{"finding":"f","status":"applied","evidence":"verified the source and applied the requested repair"}]}`
			}
		} else if review != nil {
			output = review()
		}
		if write {
			paths := []string{"nested/parents/" + r.Header.Get("session-id") + ".txt"}
			paths = append(paths, inventory...)

			if pagingWrites > 0 {
				paths = nil
				for i := 1; i <= pagingWrites; i++ {
					paths = append(paths, fmt.Sprintf("paging/segment-%d.txt", i))
				}
			}
			var result map[string]any
			_ = json.Unmarshal([]byte(output), &result)
			result["submitted_paths"] = paths
			encoded, _ := json.Marshal(result)
			output = string(encoded)
		}
		fmt.Fprint(w, developmentStream(output, "", ""))
	}
}

func developmentRequestState(tools []struct{ Name string }, input []struct{ Type string }) (bool, int) {
	write, results := false, 0
	for _, tool := range tools {
		write = write || tool.Name == "workspace_write"
	}
	for _, item := range input {
		if item.Type == "function_call_output" {
			results++
		}
	}
	return write, results
}

func developmentPagingResponse(t *testing.T, w http.ResponseWriter, raw []byte, write bool, writes int, reviewSource string, steps map[bool]int, mu *sync.Mutex) bool {
	if writes == 0 {
		return false
	}
	mu.Lock()
	step := steps[write]
	mu.Unlock()
	if write && step < writes {
		id := "write-source"
		if step > 0 {
			id = fmt.Sprintf("write-source-%d", step+1)
		}
		content := strings.Repeat(fmt.Sprintf("paging segment %d ", step+1), 500)
		arguments, _ := json.Marshal(map[string]string{"path": fmt.Sprintf("paging/segment-%d.txt", step+1), "content": content})
		mu.Lock()
		steps[write]++
		mu.Unlock()
		fmt.Fprint(w, developmentStreamID("", "workspace_write", string(arguments), id))
		return true
	}
	if write || step > 1 {
		return false
	}
	if step == 0 {
		if !strings.Contains(string(raw), "the requested source record was written") || !strings.Contains(string(raw), "live provider behavior") {
			t.Error("Reviewer request omitted bounded Implementer claims or limitations")
		}
		fmt.Fprint(w, developmentStreamID("", "workspace_read", `{"path":"paging/segment-5.txt"}`, "review-candidate"))
	} else {
		source := developmentVisibleProjectSource(raw, reviewSource)
		if source == "" {
			t.Error("Reviewer request omitted a model-visible Project source handle")
			return false
		}
		arguments, _ := json.Marshal(map[string]any{"source": source, "offset": 0, "limit": 32})
		fmt.Fprint(w, developmentStreamID("", "source_read", string(arguments), "review-source"))
	}
	mu.Lock()
	steps[write]++
	mu.Unlock()
	return true
}

func developmentVisibleProjectSource(raw []byte, expected string) string {
	if expected == "" {
		return ""
	}
	text := string(raw)
	for _, marker := range []string{`\"source\":\"`, `"source":"`} {
		if strings.Contains(text, marker+expected) {
			return expected
		}
	}
	return ""
}

func developmentRuntime(t *testing.T, review func() string, general []bool, pagingWrites int, inventory ...string) (*bridgeRuntime, AgentBinding, *productionWireFixture, studio.AccountID, *string) {
	t.Helper()
	rt, err := openRuntime(context.Background(), resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	wire := newProductionWireFixture(t)
	if pagingWrites > 0 {
		wire.autoCompact = 20000
	}
	reviewSource := new(string)
	server := httptest.NewServer(developmentModelHandler(t, review, general, pagingWrites, reviewSource, inventory...))
	t.Cleanup(server.Close)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{wire, server.Client(), server.URL}})
	account, catalog := fixtureOperatorAccount(t, rt, "development")
	b := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{account}, []studio.CodexObservations{catalog})
	current, err := rt.root.crew.Query(context.Background(), b.Crew.Project, b.Crew.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for i := range current.Registry.Agents {
		if current.Registry.Agents[i].ID == crew.AgentID(crew.RoleReviewer) {
			tools := []crew.ToolID{"context.search", "source.read", "workspace.read"}
			current.Registry.Agents[i].Tools.ToolCatalog = tools
			current.Registry.Agents[i].Tools.Authority = crew.ToolAuthority{Agent: tools}
			current.Registry.Agents[i].Tools.Scopes = crew.ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}
			continue
		}
		tools := []crew.ToolID{"workspace.read", "workspace.write"}
		if len(general) > 0 && general[0] {
			tools = append(tools, "workspace.patch", "process.run")
		}
		current.Registry.Agents[i].Tools.ToolCatalog = tools
		current.Registry.Agents[i].Tools.Authority = crew.ToolAuthority{Agent: tools}
		current.Registry.Agents[i].Tools.Scopes = crew.ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}
	}
	revision, err := rt.root.crew.Publish(context.Background(), crew.PublishCommand{Project: current.Project, Command: "development-tools", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes})
	if err != nil {
		t.Fatal(err)
	}
	b.Crew.Revision, b.Crew.ConfigDigest = revision.Revision, revision.Digest
	b.Crew.Agent, b.Crew.Tools = crew.AgentID(crew.RoleImplementer), []crew.ToolID{"workspace.read", "workspace.write"}
	if len(general) > 0 && general[0] {
		b.Crew.Tools = append(b.Crew.Tools, "workspace.patch", "process.run")
	}
	rt.agents = newAgentRuntime(rt.root)
	return rt, b, wire, account.ID, reviewSource
}
