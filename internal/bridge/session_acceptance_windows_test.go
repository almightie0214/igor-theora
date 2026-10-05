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
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionFixture struct {
	server        *LocalAPIServer
	token         string
	config        Config
	session       DevelopmentSessionConfig
	bundle        flow.GoalBundle
	target        studio.IntegrationGitTarget
	release       chan struct{}
	blocked       chan struct{}
	once          sync.Once
	findings      atomic.Int32
	hardViolation atomic.Bool
}

func newSessionFixture(t *testing.T, configure ...func(*sessionFixture)) *sessionFixture {
	t.Helper()
	rt, b := developmentRuntimeFixture(t)
	config := resolvedTestConfig(t, filepath.Dir(rt.lease.file.Name()))
	f := &sessionFixture{config: config, release: make(chan struct{}), blocked: make(chan struct{}, 2)}
	repo, _, target := developmentRepository(t)
	f.target = target
	f.bundle = sessionBundle()
	f.session = DevelopmentSessionConfig{API: LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "session"}}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range f.bundle.Tasks {
		source := filepath.Join(t.TempDir(), "source")
		developmentGit(t, repo, "clone", "--no-local", repo, source)
		root, scratch := t.TempDir(), t.TempDir()
		c := DevelopmentTaskConfig{Goal: f.bundle.ID, Task: task.ID, Stages: map[flow.DevelopmentStage]AgentBinding{}, GoExecutable: goPath, InputNode: flow.WorkID(string(task.ID) + "-input"), InputExecutor: "input", Specification: "write a unique source record for " + string(task.ID), TriageExecutor: "operator-triage"}
		for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish, flow.DevelopmentFix} {
			next := b
			next.Execution.Scratch = scratch
			next.Development = &DevelopmentBinding{Stage: stage, GitRepository: source, IntegrationGitTarget: target, WorktreeRoot: root}
			if stage == flow.DevelopmentReview {
				next.Crew.Agent, next.Crew.Tools = crew.AgentID(crew.RoleReviewer), []crew.ToolID{"workspace.read"}
			}
			if stage == flow.DevelopmentFix {
				next.Crew.Agent = crew.AgentID(crew.RoleFixer)
			}
			c.Stages[stage] = next
		}
		f.session.Tasks = append(f.session.Tasks, c)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	for _, setup := range configure {
		setup(f)
	}
	f.server, f.token, err = StartDevelopmentSession(context.Background(), config, f.session)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.once.Do(func() { close(f.release) }); f.server.Close() })
	model := httptest.NewServer(http.HandlerFunc(f.model))
	t.Cleanup(func() { f.once.Do(func() { close(f.release) }); model.Close() })
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	return f
}

func sessionBundle() flow.GoalBundle {
	b := developmentBundle()
	b.Tasks = nil
	for _, id := range []string{"A", "B", "C", "D", "E"} {
		task := developmentBundle().Tasks[0]
		task.ID, task.Key, task.Objective = flow.TaskID(id), flow.TaskKey(id), "TASK_"+id+" write a unique source record"
		task.Workflow.Development.ReviewTriage = &flow.DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *task.Workflow.Units[0].Policy}
		for i := range task.Workflow.Units {
			task.Workflow.Units[i].ID = flow.WorkID(id + "-" + string(task.Workflow.Units[i].ID))
			task.Workflow.Units[i].Key = flow.WorkKey(id + "-" + string(task.Workflow.Units[i].Key))
		}
		for i := range task.Workflow.Requirements {
			task.Workflow.Requirements[i].From = flow.WorkID(id + "-" + string(task.Workflow.Requirements[i].From))
			task.Workflow.Requirements[i].To = flow.WorkID(id + "-" + string(task.Workflow.Requirements[i].To))
		}
		for i := range task.Workflow.Development.Units {
			task.Workflow.Development.Units[i].ID = flow.WorkID(id + "-" + string(task.Workflow.Development.Units[i].ID))
		}
		task.Workflow.Required = []flow.WorkID{flow.WorkID(id + "-" + string(flow.DevelopmentPublish))}
		b.Tasks = append(b.Tasks, task)
	}
	b.Edges = []flow.TaskEdge{{From: "A", To: "D", Kind: flow.RequiresSuccess}}
	return b
}

func parseSessionModelRequest(raw []byte) (write, done bool, dispositions []studio.FindingDisposition, round uint32) {
	var request struct {
		Tools []struct{ Name string }
		Input []struct {
			Type    string
			Role    string
			Content []struct{ Text string }
		}
	}
	_ = json.Unmarshal(raw, &request)
	for _, tool := range request.Tools {
		write = write || tool.Name == "workspace_write"
	}
	for _, item := range request.Input {
		done = done || item.Type == "function_call_output"
		for _, content := range item.Content {
			if item.Role != "user" {
				continue
			}
			inputs := fixtureTaskInputs(content.Text)
			var assignment studio.FixAssignmentMaterial
			if json.Unmarshal([]byte(inputs["assignment"].Text), &assignment) != nil || assignment.Conflict != nil {
				continue
			}
			var review struct{ Findings []struct{ ID string } }
			if json.Unmarshal(assignment.Review, &review) != nil {
				continue
			}
			done, round, dispositions = false, assignment.Round, nil
			// Only a supplied Review finding set calls for dispositions. Initial
			// implementation and conflict repair have no such source findings.
			for _, finding := range review.Findings {
				dispositions = append(dispositions, studio.FindingDisposition{Finding: finding.ID, Status: "applied", Evidence: "verified the source and applied the requested repair"})
			}
		}
	}
	return write, done, dispositions, round
}

func fixtureTaskInputs(text string) map[string]struct{ Text string } {
	var message struct {
		Inputs   map[string]struct{ Text string }
		Evidence json.RawMessage
	}
	if json.Unmarshal([]byte(text), &message) != nil {
		return nil
	}
	if len(message.Evidence) != 0 {
		var delta struct {
			Inputs map[string]struct{ Text string }
		}
		if json.Unmarshal(message.Evidence, &delta) == nil {
			return delta.Inputs
		}
	}
	return message.Inputs
}

func (f *sessionFixture) model(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	write, done, dispositions, round := parseSessionModelRequest(raw)
	if write && !done {
		if strings.Contains(string(raw), "TASK_B") {
			select {
			case f.blocked <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				return
			case <-f.release:
			}
		}
		path, content := r.Header.Get("session-id")+".txt", "implemented\n"
		if round != 0 {
			path = fmt.Sprintf("%s-fix-%d.txt", r.Header.Get("session-id"), round)
			content = fmt.Sprintf("verified correction round %d\n", round)
		}
		if f.hardViolation.Load() {
			path = "violation.go"
			content = "package fixture\nfunc violation(x int)int {\n" + strings.Repeat("if x>0 {x--}\n", 20) + "return x\n}\n"
		}
		arguments, _ := json.Marshal(map[string]string{"path": path, "content": content})
		fmt.Fprint(w, developmentStream("", "workspace_write", string(arguments)))
		return
	}
	output := `{"contract":"findings_and_verdict","summary":"reviewed exact packet","verdict":"pass","findings":[]}`
	if write {
		path := r.Header.Get("session-id") + ".txt"
		if round != 0 {
			path = fmt.Sprintf("%s-fix-%d.txt", r.Header.Get("session-id"), round)
		}
		if f.hardViolation.Load() {
			path = "violation.go"
		}
		submission := studio.LoopOutput{Contract: "implementation_result", Summary: "source written", SubmittedPaths: []string{path}, Dispositions: dispositions}
		if sessionFixtureOutputContract(raw) == "revised_artifact" {
			submission.Contract = "revised_artifact"
		}
		value, _ := json.Marshal(submission)
		output = string(value)
	} else if f.findings.Load() > 0 {
		f.findings.Add(-1)
		finding, _ := json.Marshal(flow.ReviewFinding{ID: "finding", Severity: "P2", Path: "source.txt", StartLine: 1, EndLine: 1, Summary: "add repair record", Detail: "fixture confirmed finding"})
		value, _ := json.Marshal(studio.LoopOutput{Contract: "findings_and_verdict", Summary: "changes needed", Verdict: "fail", Findings: []string{string(finding)}})
		output = string(value)
	}
	fmt.Fprint(w, developmentStream(output, "", ""))
}

// Read the selected Role's protected settings, not a contract name mentioned
// inside quoted inputs, assignments or the conversation being continued.
func sessionFixtureOutputContract(raw []byte) string {
	var request struct{ Instructions string }
	if json.Unmarshal(raw, &request) != nil {
		return ""
	}
	for _, line := range strings.Split(request.Instructions, "\n") {
		var settings struct {
			Crew struct{ Role struct{ Output string } }
		}
		if json.Unmarshal([]byte(line), &settings) == nil && settings.Crew.Role.Output != "" {
			return settings.Crew.Role.Output
		}
	}
	return ""
}

func (f *sessionFixture) api(t *testing.T, route string, payload, out any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest("POST", f.server.Origin+route, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Origin", f.server.Origin)
	r.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 {
		t.Fatalf("%s status %d: %s", route, response.StatusCode, data)
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		t.Fatalf("decode %s", data)
	}
}

func (f *sessionFixture) start(t *testing.T) {
	if os.Getenv("THEORA_SESSION_BROWSER") == "1" {
		f.browser(t, "configure", map[string]any{"publish": flow.PublishCommand{Project: "project", CommandID: "native-publish", Bundle: f.bundle}})
		return
	}
	f.api(t, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "session-publish", Bundle: f.bundle}, nil)
	command := sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "session-scope")
	startSessionExecution(t, f.server, command)
}

func TestSessionProductionRefill(t *testing.T) {
	f := newSessionFixture(t)
	f.start(t)
	deadline := time.Now().Add(5 * time.Minute)
	approved := map[string]bool{}
	early := false
	last := ""
	for time.Now().Before(deadline) {
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: "goal"}, &state)
		var gates []sessionGate
		f.api(t, "/api/development/gates", localQuery{Project: "project"}, &gates)
		for _, gate := range gates {
			if !approved[gate.Run] {
				approved[gate.Run] = true
			}
		}
		if state.Tasks["A"] == flow.TaskSucceeded && !early {
			select {
			case <-f.blocked:
			default:
				t.Fatal("B never overlapped A")
			}
			if state.Tasks["B"] == flow.TaskSucceeded {
				t.Fatal("sibling barrier")
			}
			early = true
			f.once.Do(func() { close(f.release) })
		}
		if state.Tasks["D"] == flow.TaskSucceeded && state.Tasks["B"] == flow.TaskSucceeded && state.Tasks["C"] == flow.TaskSucceeded {
			if !early || state.Snapshot.Units["E-input"].HasHistory {
				t.Fatal("scope/refill violation")
			}
			t.Logf("A integrated before blocked B; D automatic; E unstarted; gates=%d", len(approved))
			return
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		trace, _ := json.Marshal(struct {
			Tasks   map[flow.TaskID]flow.TaskState
			Units   map[flow.WorkID]flow.WorkRuntimeEvidence
			Session sessionObservation
		}{state.Tasks, state.Units, observation})
		if string(trace) != last {
			t.Log(string(trace))
			last = string(trace)
		}
		if observation.LastError != "" {
			t.Fatalf("session error: %+v", observation)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("session completion timeout")
}
