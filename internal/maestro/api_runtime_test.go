package maestro

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridge"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type apiSession struct{ Origin, Project, Bearer string }

func TestRealBridgeAPIRegistrationSurvivesCrash(t *testing.T) {
	binary := buildRealBridge(t)
	api := supervisedProjectFixture(t)
	path := filepath.Join(t.TempDir(), "api.json")
	raw, _ := json.Marshal(api)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	children := make(chan *childRecord, 2)
	result := make(chan error, 1)
	dependencies := defaultSupervisorDependencies()
	dependencies.start = func(c Config, generation uint64, id string) (*childRecord, error) {
		child, err := startChild(c, generation, id)
		if err == nil {
			children <- child
		}
		return child, err
	}
	c := Config{BridgeBin: binary, DataDir: t.TempDir(), API: &APIConfig{Path: path, Session: writer}}
	go func() {
		result <- runSupervisor(ctx, c, testLogger(output), NewStderrSink(output), defaultSupervisorSettings(), dependencies)
	}()
	finished := false
	t.Cleanup(func() {
		cancel()
		if !finished {
			_ = awaitRunResult(t, result)
		}
	})
	decoder := json.NewDecoder(reader)
	first := awaitRealChild(t, children)
	session := awaitAPISession(t, decoder)
	waitForGenerationEvent(t, output, 1, "bridge_heartbeat")
	registerSupervisedTask(t, session)
	awaitProcessAdmissionFailure(t, session)
	var approved flow.ExecutionScopeReceipt
	postAPI(t, session, "/api/flow/scope/query", map[string]any{"Project": "project"}, &approved, 200)
	before := querySupervisedTasks(t, session)
	if err := first.process.Kill(); err != nil {
		t.Fatal(err)
	}
	second := awaitRealChild(t, children)
	next := awaitAPISession(t, decoder)
	waitForGenerationEvent(t, output, 2, "bridge_ready")
	if session.Bearer == next.Bearer {
		t.Fatal("restart reused bearer")
	}
	after := querySupervisedTasks(t, next)
	if before.Goals[0].Bundle.ID != after.Goals[0].Bundle.ID {
		t.Fatal("registered Task was replaced")
	}
	var scope flow.ExecutionScopeReceipt
	postAPI(t, next, "/api/flow/scope/query", map[string]any{"Project": "project"}, &scope, 200)
	if !reflect.DeepEqual(scope, approved) || scope.Revision == 0 {
		t.Fatal("scope approval did not survive", scope, approved)
	}
	old := next
	old.Bearer = session.Bearer
	postAPI(t, old, "/api/flow/tasks/query", map[string]any{"Project": "project"}, nil, 401)
	cancel()
	if err := awaitRunResult(t, result); err != nil {
		t.Fatal(err)
	}
	finished = true
	assertRealGenerations(t, first, second, output)
	if bytes.Contains(output.Bytes(), []byte(session.Bearer)) || bytes.Contains(output.Bytes(), []byte(next.Bearer)) {
		t.Fatal("session credential leaked into logs")
	}
	closed, err := http.Post(next.Origin+"/api/local-session", "application/json", strings.NewReader("{}"))
	if err == nil {
		closed.Body.Close()
		t.Fatal("API remained open after stop")
	}
	config, err := bridge.ResolveConfig(c.DataDir, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	reopened, _, err := bridge.StartLocalAPI(context.Background(), config, bridge.LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "probe"})
	if err != nil {
		t.Fatal("runtime lease retained", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	t.Log("real supervised Bridge: private handoff, ordinary registration/scope approval, configured development loop, crash/restart preserves Task and scope, fresh bearer, graceful shutdown and lease release; no model invocation")
}

func awaitAPISession(t *testing.T, decoder *json.Decoder) apiSession {
	t.Helper()
	type answer struct {
		session apiSession
		err     error
	}
	done := make(chan answer, 1)
	go func() { var a answer; a.err = decoder.Decode(&a.session); done <- a }()
	select {
	case a := <-done:
		if a.err != nil || a.session.Origin == "" || a.session.Bearer == "" {
			t.Fatal("private session unavailable", a.err)
		}
		return a.session
	case <-time.After(15 * time.Second):
		t.Fatal("private session deadline")
		return apiSession{}
	}
}

func postAPI(t *testing.T, session apiSession, route string, body, result any, status int) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, session.Origin+route, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", session.Origin)
	request.Header.Set("Authorization", "Bearer "+session.Bearer)
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(route, err)
	}
	defer response.Body.Close()
	raw, err = io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != status {
		t.Fatalf("%s: %d %s", route, response.StatusCode, raw)
	}
	if result != nil && json.Unmarshal(raw, result) != nil {
		t.Fatalf("%s: invalid response %s", route, raw)
	}
}

func registerSupervisedTask(t *testing.T, session apiSession) {
	t.Helper()
	draft := bridge.GoalDraft{Project: "project", RegistrationKey: strings.Repeat("a1", 32), Title: "Supervised registration", Template: "development", Tasks: []bridge.GoalDraftTask{{Title: "Minimal task", Content: "No live account is configured; preserve this registration across restart."}}}
	postAPI(t, session, "/api/authoring/publish", draft, nil, 200)
	var preview flow.ExecutionStartPreview
	postAPI(t, session, "/api/execution/control/preview", map[string]any{"Project": "project", "Kind": flow.TargetProject, "Mode": flow.StartExact}, &preview, 200)
	postAPI(t, session, "/api/execution/control/start", map[string]any{"Project": "project", "Kind": flow.TargetProject, "CommandID": "approval", "Mode": preview.Mode, "ExpectedHoldGeneration": preview.HoldGeneration, "ExpectedScopeRevision": preview.ScopeRevision, "ExpectedGraphs": preview.Graphs, "PreviewDigest": preview.Digest, "Reason": "formal supervised start"}, nil, 200)
	var observation struct {
		Active                            int
		Reason, LastError, AdmissionError string
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		postAPI(t, session, "/api/development/query", map[string]any{"Project": "project"}, &observation, 200)
		if observation.AdmissionError != "" || observation.LastError != "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("configured development loop did not observe missing Crew/account configuration: %+v", observation)
}

func querySupervisedTasks(t *testing.T, session apiSession) flow.TaskListProjection {
	t.Helper()
	var out flow.TaskListProjection
	postAPI(t, session, "/api/flow/tasks/query", map[string]any{"Project": "project"}, &out, 200)
	if len(out.Goals) != 1 || len(out.Goals[0].Bundle.Tasks) != 1 {
		t.Fatal("ordinary registration unavailable")
	}
	return out
}

func supervisedProjectFixture(t *testing.T) bridge.LocalAPIConfig {
	t.Helper()
	repo, target := t.TempDir(), t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git(repo, "init", "-b", "main")
	for _, role := range crew.DefaultRoles() {
		path := filepath.Join(repo, "roles", string(role.ID), "agent.md")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# "+string(role.ID)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(repo, "add", "roles")
	git(repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "initial")
	git(target, "init", "--bare")
	git(repo, "push", target, "main")
	pin, err := studio.PinIntegrationGitTarget(context.Background(), "target", target, "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	roleRepository, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return bridge.LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "probe",
		Development: &bridge.ProjectDevelopmentConfig{GitRepository: repo, RoleContractRepository: roleRepository, WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(), IntegrationGitTarget: pin, GoExecutable: goPath}}
}

func awaitProcessAdmissionFailure(t *testing.T, session apiSession) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var observation struct{ AdmissionError, LastError string }
		postAPI(t, session, "/api/development/query", map[string]any{"Project": "project"}, &observation, 200)
		if observation.AdmissionError != "" || observation.LastError != "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("fixture did not reach the model admission boundary")
}
