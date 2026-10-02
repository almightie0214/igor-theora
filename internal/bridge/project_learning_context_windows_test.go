//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

const (
	learningFact = "CERULEAN-409"
	workA        = "LEARNING-A source.txt protocol sentinel CERULEAN-409"
	workB        = "LEARNING-B source.txt protocol apply sentinel"
	workC        = "LEARNING-C unrelated typography baseline"
)

type learningWireCapture struct {
	mu                   sync.Mutex
	requests             map[string][][]byte
	observation          string
	candidateObservation string
	activeTask           string
}

func TestProjectLearningContextPath(t *testing.T) {
	rt, binding := developmentRuntimeFixture(t)
	wire := installLearningWire(t, rt)
	repository, base, target := developmentRepository(t)
	bundle := learningDevelopmentBundle(t)
	publishDevelopmentBundleFixture(t, rt, target, bundle)

	wire.setActiveTask("a")
	candidate := runLearningTask(t, rt, binding, repository, target, "task-a", "learning-a")
	knowledge, err := rt.root.flow.QueryProjectKnowledge(t.Context(), "project", "", 10)
	if err != nil || len(knowledge) != 1 || knowledge[0].State != "published" || !bytes.Contains(knowledge[0].Candidate, []byte(learningFact)) {
		pending, pendingErr := rt.root.flow.PendingKnowledgeReconciliations(t.Context(), "project")
		var candidates int
		_ = rt.database.QueryRow(`SELECT count(*) FROM studio_learning_candidates`).Scan(&candidates)
		t.Fatalf("work A did not publish one reviewed lesson: knowledge=%+v pending=%+v candidates=%d errors=%v/%v", knowledge, pending, candidates, err, pendingErr)
	}
	settleLearningInput(t, rt, target, "task-b", "learning-b-input")
	wire.setActiveTask("b")
	runLearningTask(t, rt, binding, repository, target, "task-b", "learning-b")
	assertLearningDelivery(t, rt, wire)
	revokeLearningEvidence(t, rt)

	settleLearningInput(t, rt, target, "task-c", "learning-c-input")
	wire.setActiveTask("c")
	runLearningImplement(t, rt, binding, repository, target, "task-c", "learning-c")
	assertUnrelatedRequest(t, wire)
	assertLearningPublication(t, rt, repository, base, target, candidate)
}

func revokeLearningEvidence(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	var raw []byte
	if err := rt.database.QueryRow(`SELECT receipt FROM studio_learning_candidates LIMIT 1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var candidate studio.LearningCandidateReceipt
	if err := json.Unmarshal(raw, &candidate); err != nil || len(candidate.Evidence) == 0 {
		t.Fatal("missing candidate evidence", err)
	}
	var source, lineage string
	var revision, projection []byte
	if err := rt.database.QueryRow(`SELECT o.source,s.lineage,s.revision,s.projection FROM studio_retrieval_observations o JOIN studio_project_sources s ON s.source_id=o.source WHERE o.observation_id=?`, candidate.Evidence[0].Reference).Scan(&source, &lineage, &revision, &projection); err != nil || len(revision) != sha256.Size {
		t.Fatal("missing candidate source", source, err)
	}
	if bytes.Contains(projection, []byte(learningFact)) || bytes.Contains(projection, []byte("specification")) {
		t.Fatalf("claim material escaped into learning scope: %s", projection)
	}
	var digest [32]byte
	copy(digest[:], revision)
	if _, err := rt.agents.store.ProjectSource(t.Context(), studio.ProjectSourceCommand{Project: "project", Command: "revoke-learning-evidence", Kind: "work", Lineage: lineage, Revision: digest}); err != nil {
		t.Fatal(err)
	}
	if err := rt.agents.syncProjectKnowledge(t.Context(), "project"); err != nil {
		t.Fatal(err)
	}
	knowledge, err := rt.root.flow.QueryProjectKnowledge(t.Context(), "project", "", 10)
	if err != nil || len(knowledge) != 1 || knowledge[0].State != "revoked" {
		t.Fatalf("withdrawn evidence remained published: %+v %v", knowledge, err)
	}
}

func learningDevelopmentBundle(t *testing.T) flow.GoalBundle {
	t.Helper()
	bundle := developmentBundle()
	base := bundle.Tasks[0]
	bundle.Tasks = []flow.Task{
		learningTask(t, base, "task-a", workA),
		learningTask(t, base, "task-b", workB),
		learningTask(t, base, "task-c", workC),
	}
	bundle.Edges = []flow.TaskEdge{{From: "task-a", To: "task-b", Kind: flow.RequiresSuccess}, {From: "task-b", To: "task-c", Kind: flow.RequiresSuccess}}
	return bundle
}

func learningTask(t *testing.T, base flow.Task, id flow.TaskID, objective string) flow.Task {
	t.Helper()
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	var task flow.Task
	if err = json.Unmarshal(raw, &task); err != nil {
		t.Fatal(err)
	}
	task.ID, task.Key, task.Objective = id, flow.TaskKey(id), objective
	nodes := make(map[flow.WorkID]flow.WorkID, len(task.Workflow.Units))
	for i := range task.Workflow.Units {
		old := task.Workflow.Units[i].ID
		nodes[old] = flow.WorkID(string(id) + "-" + string(old))
		task.Workflow.Units[i].ID = nodes[old]
		task.Workflow.Units[i].Key = flow.WorkKey(string(id) + "-" + string(task.Workflow.Units[i].Key))
	}
	for i := range task.Workflow.Requirements {
		task.Workflow.Requirements[i].From = nodes[task.Workflow.Requirements[i].From]
		task.Workflow.Requirements[i].To = nodes[task.Workflow.Requirements[i].To]
	}
	for i := range task.Workflow.Required {
		task.Workflow.Required[i] = nodes[task.Workflow.Required[i]]
	}
	for i := range task.Workflow.Development.Units {
		task.Workflow.Development.Units[i].ID = nodes[task.Workflow.Development.Units[i].ID]
	}
	return task
}

func runLearningTask(t *testing.T, rt *bridgeRuntime, binding AgentBinding, repository string, target studio.IntegrationGitTarget, task flow.TaskID, command string) studio.CandidateArtifact {
	t.Helper()
	binding = runLearningImplement(t, rt, binding, repository, target, task, command+"-implement")
	candidate := reviewDevelopmentFixture(t, rt, binding, command)
	binding.Development.Stage = flow.DevelopmentPublish
	request := developmentClaim(t, rt, command+"-publish", developmentResources(currentDevelopmentBundle(t, rt), binding.Development.WorktreeRoot, repository, target.RepositoryRefKey))
	if request.Task != task {
		t.Fatalf("publish selected %s, want %s", request.Task, task)
	}
	executeDevelopmentFixture(t, rt, request, binding)
	return candidate
}

func runLearningImplement(t *testing.T, rt *bridgeRuntime, binding AgentBinding, repository string, target studio.IntegrationGitTarget, task flow.TaskID, command string) AgentBinding {
	t.Helper()
	binding.Crew.Agent, binding.Crew.Tools = crew.AgentID(crew.RoleImplementer), []crew.ToolID{"workspace.read", "workspace.write"}
	binding.Development = &DevelopmentBinding{GitRepository: repository, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	request := developmentClaim(t, rt, command, developmentResources(currentDevelopmentBundle(t, rt), binding.Development.WorktreeRoot, repository, target.RepositoryRefKey))
	if request.Task != task || fixtureDevelopmentStage(currentDevelopmentBundle(t, rt).Tasks[taskIndex(currentDevelopmentBundle(t, rt), task)].Workflow, request.WorkUnit) != flow.DevelopmentImplement {
		t.Fatalf("implement selected %s/%s, want %s/%s", request.Task, request.WorkUnit, task, flow.DevelopmentImplement)
	}
	executeDevelopmentFixture(t, rt, request, binding)
	return binding
}

func settleLearningInput(t *testing.T, rt *bridgeRuntime, target studio.IntegrationGitTarget, task flow.TaskID, command string) {
	t.Helper()
	bundle := currentDevelopmentBundle(t, rt)
	request := developmentClaim(t, rt, command, developmentResources(bundle, t.TempDir(), target.GitRepository, target.RepositoryRefKey))
	if request.Task != task || request.ExecutorKey != "input" {
		t.Fatalf("input selected %s/%s, want %s/input", request.Task, request.WorkUnit, task)
	}
	result := fakeResult(request)
	var input flow.WorkUnit
	for _, node := range bundle.Tasks[taskIndex(bundle, task)].Workflow.Units {
		if node.ExecutorKey == "input" {
			input = node
			break
		}
	}
	for _, port := range input.Outputs {
		value := port.Name
		if port.Name == "target" {
			value = target.RepositoryRefKey
		}
		raw, _ := json.Marshal(value)
		result.Outputs = append(result.Outputs, flow.ArtifactOutput{Port: port.Name, Type: port.Type, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err := rt.root.flow.Settle(t.Context(), result); err != nil {
		t.Fatalf("settle learning input %s/%s: %v outputs=%+v", request.Task, request.WorkUnit, err, result.Outputs)
	}
}

func taskIndex(bundle flow.GoalBundle, task flow.TaskID) int {
	for i := range bundle.Tasks {
		if bundle.Tasks[i].ID == task {
			return i
		}
	}
	return -1
}

func installLearningWire(t *testing.T, rt *bridgeRuntime) *learningWireCapture {
	t.Helper()
	capture := &learningWireCapture{requests: make(map[string][][]byte)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		task := learningRequestTask(raw)
		write, done := learningRequestState(raw)
		if write {
			capture.mu.Lock()
			task = capture.activeTask
			capture.mu.Unlock()
		}
		if write && task != "" {
			capture.mu.Lock()
			capture.requests[task] = append(capture.requests[task], bytes.Clone(raw))
			capture.mu.Unlock()
		}
		if !write {
			fmt.Fprint(w, developmentStream(learningReviewOutput(raw), "", ""))
			return
		}
		if !done {
			arguments, _ := json.Marshal(map[string]string{"path": "nested/parents/" + r.Header.Get("session-id") + ".txt", "content": "implemented\n"})
			fmt.Fprint(w, developmentStream("", "workspace_write", string(arguments)))
			return
		}
		binding, found := learningRetrievalBinding(raw)
		if task == "a" && found {
			capture.mu.Lock()
			capture.candidateObservation = binding.Observation
			capture.mu.Unlock()
		}
		output := `{"contract":"implementation_result","summary":"source written"}`
		switch task {
		case "a":
			capture.mu.Lock()
			evidence := capture.candidateObservation
			capture.mu.Unlock()
			if evidence == "" {
				t.Error("work A provider requests lacked owner evidence")
				break
			}
			outputBytes, _ := json.Marshal(map[string]any{"contract": "implementation_result", "summary": "source written", "learning_candidates": []map[string]any{{"lesson": "source.txt protocol sentinel is " + learningFact, "when": "working on the source.txt protocol", "action": "apply sentinel " + learningFact, "limits": "only this repository protocol", "evidence_refs": []string{evidence}, "counterevidence_refs": []string{}}}})
			output = string(outputBytes)
		case "b":
			if !found || !bytes.Contains(raw, []byte(learningFact)) {
				t.Error("work B provider request lacked published lesson")
				break
			}
			capture.mu.Lock()
			capture.observation = binding.Observation
			capture.mu.Unlock()
			outputBytes, _ := json.Marshal(map[string]any{"contract": "implementation_result", "summary": "applied " + learningFact, "learning_use_refs": []string{binding.Observation}})
			output = string(outputBytes)
		}
		var submission map[string]any
		_ = json.Unmarshal([]byte(output), &submission)
		submission["submitted_paths"] = []string{"nested/parents/" + r.Header.Get("session-id") + ".txt"}
		encoded, _ := json.Marshal(submission)
		fmt.Fprint(w, developmentStream(string(encoded), "", ""))
	}))
	t.Cleanup(server.Close)
	bootstrap := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{bootstrap, server.Client(), server.URL}})
	rt.agents.codex = studio.NewCodexExecutor(rt.agents.store)
	return capture
}

func (c *learningWireCapture) setActiveTask(task string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.activeTask = task
}

func learningRequestTask(raw []byte) string {
	for task, marker := range map[string]string{"a": workA, "b": workB, "c": workC} {
		if bytes.Contains(raw, []byte(marker)) {
			return task
		}
	}
	return ""
}

func learningRequestState(raw []byte) (write, done bool) {
	var request struct {
		Tools []struct{ Name string }
		Input []struct{ Type string }
	}
	_ = json.Unmarshal(raw, &request)
	for _, tool := range request.Tools {
		write = write || tool.Name == "workspace_write"
	}
	for _, item := range request.Input {
		done = done || item.Type == "function_call_output"
	}
	return write, done
}

func learningReviewOutput(raw []byte) string {
	var value any
	_ = json.Unmarshal(raw, &value)
	var packet studio.ReviewerPacket
	for _, text := range jsonStrings(value) {
		if json.Unmarshal([]byte(text), &packet) == nil && len(packet.LearningCandidates) > 0 {
			candidate := packet.LearningCandidates[0]
			output, _ := json.Marshal(map[string]any{"contract": "findings_and_verdict", "summary": "reviewed exact packet and lesson", "verdict": "pass", "findings": []string{}, "learning_decisions": []studio.LearningReviewDecision{{ID: candidate.Receipt.ID, CandidateDigest: candidate.Receipt.Digest, EvidenceDigest: candidate.EvidenceDigest, Decision: "accept"}}})
			return string(output)
		}
	}
	return `{"contract":"findings_and_verdict","summary":"reviewed exact packet","verdict":"pass","findings":[]}`
}

func jsonStrings(value any) []string {
	var out []string
	var walk func(any)
	walk = func(value any) {
		switch value := value.(type) {
		case string:
			out = append(out, value)
		case []any:
			for _, child := range value {
				walk(child)
			}
		case map[string]any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(value)
	return out
}

func learningRetrievalBinding(raw []byte) (studio.InvocationRetrievalBinding, bool) {
	var value any
	_ = json.Unmarshal(raw, &value)
	for _, text := range jsonStrings(value) {
		start := strings.Index(text, "<project-retrieval>\n")
		end := strings.Index(text, "\n</project-retrieval>")
		if start < 0 || end <= start {
			continue
		}
		var envelope struct {
			Binding studio.InvocationRetrievalBinding `json:"binding"`
		}
		start += len("<project-retrieval>\n")
		if json.Unmarshal([]byte(text[start:end]), &envelope) == nil && envelope.Binding.Observation != "" {
			return envelope.Binding, true
		}
	}
	return studio.InvocationRetrievalBinding{}, false
}

func assertLearningDelivery(t *testing.T, rt *bridgeRuntime, capture *learningWireCapture) {
	t.Helper()
	capture.mu.Lock()
	requests := append([][]byte(nil), capture.requests["b"]...)
	observation := capture.observation
	capture.mu.Unlock()
	if len(requests) < 2 {
		t.Fatalf("work B did not make first and follow-up provider requests: %d", len(requests))
	}
	for i, request := range requests[:2] {
		if !bytes.Contains(request, []byte(learningFact)) {
			t.Fatalf("work B request %d omitted the unique learned fact", i)
		}
	}
	binding, found := learningBindingForObservation(requests, observation)
	if !found {
		t.Fatalf("work B did not receive the published Project projection: %+v %q", binding, observation)
	}
	var run, invocation string
	var start, end int
	if err := rt.database.QueryRow(`SELECT run_id,invocation,range_start,range_end FROM studio_retrieval_observations WHERE observation_id=? AND event_kind='included'`, observation).Scan(&run, &invocation, &start, &end); err != nil {
		t.Fatal(err)
	}
	var included, used, linked int
	if err := rt.database.QueryRow(`SELECT
		count(*) FILTER (WHERE event_kind='included'),
		count(*) FILTER (WHERE event_kind='reported_used'),
		count(*) FILTER (WHERE event_kind='outcome_linked')
		FROM studio_retrieval_observations WHERE run_id=? AND invocation=? AND source=? AND range_start=? AND range_end=?`, run, invocation, binding.Source, start, end).Scan(&included, &used, &linked); err != nil || included != 1 || used != 1 || linked != 1 {
		t.Fatalf("delivery observations duplicated or missing: included=%d used=%d linked=%d err=%v", included, used, linked, err)
	}
	var receipt []byte
	if err := rt.database.QueryRow(`SELECT receipt FROM studio_learning_use_reports WHERE source_agent_run=?`, run).Scan(&receipt); err != nil || !bytes.Contains(receipt, []byte(observation)) {
		t.Fatalf("work B did not report the exact included range: %s %v", receipt, err)
	}
}

func learningBindingForObservation(requests [][]byte, observation string) (studio.InvocationRetrievalBinding, bool) {
	for _, request := range requests {
		binding, found := learningRetrievalBinding(request)
		if found && binding.Observation == observation {
			return binding, true
		}
	}
	return studio.InvocationRetrievalBinding{}, false
}

func assertUnrelatedRequest(t *testing.T, capture *learningWireCapture) {
	t.Helper()
	capture.mu.Lock()
	requests := append([][]byte(nil), capture.requests["c"]...)
	capture.mu.Unlock()
	if len(requests) == 0 {
		t.Fatal("unrelated work C made no provider request")
	}
	for i, request := range requests {
		if bytes.Contains(request, []byte(learningFact)) || bytes.Contains(request, []byte(workA)) || bytes.Contains(request, []byte(workB)) {
			t.Fatalf("unrelated work C request %d received project learning: %s", i, request)
		}
	}
}

func assertLearningPublication(t *testing.T, rt *bridgeRuntime, repository, base string, target studio.IntegrationGitTarget, candidate studio.CandidateArtifact) {
	t.Helper()
	var knowledge int
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_project_knowledge WHERE project='project'`).Scan(&knowledge); err != nil || knowledge != 1 {
		t.Fatal("publication/revocation replay duplicated the lesson", knowledge, err)
	}
	if developmentGit(t, target.GitRepository, "merge-base", "--is-ancestor", candidate.Commit, target.BranchRef) != "" || developmentGit(t, repository, "rev-parse", "HEAD") != base {
		t.Fatal("reviewed A candidate was not preserved in the published target lineage")
	}
}
