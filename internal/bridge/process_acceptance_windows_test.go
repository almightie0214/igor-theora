//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"golang.org/x/sys/windows"
)

func TestProductGateReceiptSurvivesRealBridgeCrash(t *testing.T) {
	f := productPipelineFixture(t)
	old, gateBytes := interruptedProductGateReceipt(t, f)
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	var originalIntents int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&originalIntents); err != nil {
		t.Fatal(err)
	}
	setProductRecoveryPause(t, f, true, "pause-for-process-fault")
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	fixtureURL := startProductProcessWire(t, f)

	apiPath := filepath.Join(t.TempDir(), "api.json")
	configuration, err := json.Marshal(f.session.API)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apiPath, configuration, 0600); err != nil {
		t.Fatal(err)
	}
	host := startProductProcessSupervisor(t, f.config.DataDir, apiPath, fixtureURL)
	first := host.bridgeSession(t, 1)
	assertProcessGateRun(t, first.origin, f.bundle.ID, old.Source.Request.RunID)
	host.killBridge(t, first.handle)
	second := host.bridgeSession(t, 2)
	assertProcessGateRun(t, second.origin, f.bundle.ID, old.Source.Request.RunID)
	assertProcessPaused(t, second.origin)
	host.killMaestro(t, second.handle)
	assertRetainedProcessGate(t, f.config.DataDir, old, originalIntents)
	host = startProductProcessSupervisor(t, f.config.DataDir, apiPath, fixtureURL)
	third := host.bridgeSession(t, 1)
	assertProcessGateRun(t, third.origin, f.bundle.ID, old.Source.Request.RunID)
	control := assertProcessPaused(t, third.origin)
	processCommand(t, third.origin, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "continue-after-process-fault", ExpectedRevision: control.Control.Revision, ExpectedScopeRevision: control.ScopeRevision, Reason: "continue-after-process-fault"}, nil)
	processCommand(t, third.origin, "/api/development/wake", localQuery{Project: "project"}, nil)
	waitProcessProductCompletion(t, third.origin, f.bundle, old.Source.Request.RunID)
	host.killMaestro(t, third.handle)

	reopenProductGateFixture(t, f)
	awaitProductGateTakeoverClaim(t, f, old)
	assertProductGateTakeover(t, f, old, gateBytes)
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
}

func startProductProcessWire(t *testing.T, f *sessionFixture) string {
	t.Helper()
	model := httptest.NewServer(projectBudgetModel(t, f.model, nil))
	t.Cleanup(model.Close)
	wire := developmentWire{newProductionWireFixture(t), model.Client(), model.URL}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target, err := url.Parse(r.Header.Get("X-Theora-Fixture-Target"))
		if err != nil || target.Scheme != "https" {
			http.Error(w, "invalid fixture target", http.StatusBadRequest)
			return
		}
		original := r.Clone(r.Context())
		original.URL = target
		original.RequestURI = ""
		original.Header.Del("X-Theora-Fixture-Target")
		response, err := wire.RoundTrip(original)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		for key, values := range response.Header {
			w.Header()[key] = values
		}
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	}))
	t.Cleanup(fixture.Close)
	return fixture.URL
}

func assertRetainedProcessGate(t *testing.T, dataDir string, old productGateRun, originalIntents int) {
	t.Helper()
	database, err := openDatabase(t.Context(), filepath.Join(dataDir, "bridge.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var retained struct {
		state, claimToken           string
		claim, result, resultDigest []byte
		epoch                       int64
	}
	err = database.QueryRow(`SELECT o.state,o.claim,r.result,r.result_digest,r.epoch,r.claim_token FROM flow_execution_operations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id WHERE o.project=? AND o.run_id=? AND o.operation_id='gate'`, old.Source.Request.Project, old.Source.Request.RunID).Scan(&retained.state, &retained.claim, &retained.result, &retained.resultDigest, &retained.epoch, &retained.claimToken)
	var retainedRequest flow.ExecutionRequest
	if err != nil || json.Unmarshal(retained.claim, &retainedRequest) != nil || retained.state == "settled" || len(retained.result) != 0 || len(retained.resultDigest) != 0 && !bytes.Equal(retained.resultDigest, old.Source.ResultDigest[:]) || !reflect.DeepEqual(retainedRequest, old.Source.Request) || retained.epoch != old.Source.CurrentEpoch || retained.claimToken != old.Source.CurrentClaimToken {
		t.Fatal("process restart changed paused Gate operation or claim", retained, err)
	}
	var pausedIntents int
	if err := database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&pausedIntents); err != nil || pausedIntents != originalIntents {
		t.Fatal("process restart sent another model request", originalIntents, pausedIntents, err)
	}
	for _, name := range []string{"gate_receipt_fault", "gate_result_fault"} {
		if _, err := database.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
}

func assertProcessPaused(t *testing.T, origin string) flow.ExecutionControlQuery {
	t.Helper()
	var control flow.ExecutionControlQuery
	processCommand(t, origin, "/api/flow/control/query", localQuery{Project: "project"}, &control)
	if !control.Control.Paused {
		t.Fatal("process restart lost persisted execution pause", control)
	}
	return control
}

func interruptedProductGateReceipt(t *testing.T, f *sessionFixture) (productGateRun, []byte) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TRIGGER gate_receipt_fault BEFORE UPDATE OF state ON flow_execution_operations WHEN OLD.operation_id='gate' AND NEW.state='settled' BEGIN SELECT RAISE(ABORT,'lost Gate owner acknowledgement'); END`,
		`CREATE TRIGGER gate_result_fault BEFORE INSERT ON flow_work_results WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.operation_id='gate' AND o.state!='settled') BEGIN SELECT RAISE(ABORT,'crash before Gate Flow result'); END`,
	} {
		if _, err := f.server.runtime.database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	registerGateRecoveryTask(t, f)
	old := waitProductGateReceipt(t, f)
	if old.Source.RunState == "succeeded" || old.Observed.Receipt.Outcome != studio.StructuralGatePass || len(old.Source.Result) != 0 {
		t.Fatal("original Gate Run did not retain its passing owner receipt", old)
	}
	gateBytes, err := os.ReadFile(old.Observed.Reference.Path)
	if err != nil {
		t.Fatal(err)
	}
	return old, gateBytes
}

type productProcessSupervisor struct {
	command *exec.Cmd
	result  chan error
	log     *os.File
	live    windows.Handle
}

type productBridgeSession struct {
	origin string
	handle windows.Handle
}

func startProductProcessSupervisor(t *testing.T, dataDir, apiPath, fixtureURL string) *productProcessSupervisor {
	t.Helper()
	root := t.TempDir()
	build := func(name, source string) string {
		t.Helper()
		path := filepath.Join(root, name+".exe")
		if output, err := exec.Command("go", "build", "-o", path, source).CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", name, err, output)
		}
		return path
	}
	bridge := filepath.Join(root, "bridge.exe")
	if output, err := exec.Command("go", "build", "-tags", "theora_fixture", "-o", bridge, "../../cmd/bridge").CombinedOutput(); err != nil {
		t.Fatalf("build fixture Bridge: %v\n%s", err, output)
	}
	maestro := build("maestro", "../../cmd/maestro")
	log, err := os.Create(filepath.Join(root, "process.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	host := &productProcessSupervisor{log: log, result: make(chan error, 1)}
	host.command = exec.Command(maestro, "--bridge-bin", bridge, "--data-dir", dataDir,
		"--api-config", apiPath, "--port", "0", "--local-no-auth")
	host.command.Env = append(os.Environ(), "THEORA_CODEX_FIXTURE_URL="+fixtureURL, "HTTPS_PROXY=http://127.0.0.1:1")
	host.command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	host.command.Stderr = log
	if err := host.command.Start(); err != nil {
		log.Close()
		t.Fatal(err)
	}
	go func() { defer close(host.result); host.result <- host.command.Wait() }()
	t.Cleanup(func() {
		_ = host.command.Process.Kill()
		<-host.result
		if host.live != 0 {
			_ = windows.TerminateProcess(host.live, 1)
			_, _ = windows.WaitForSingleObject(host.live, 10000)
			_ = windows.CloseHandle(host.live)
		}
		_ = log.Close()
	})
	return host
}

func (h *productProcessSupervisor) bridgeSession(t *testing.T, generation float64) productBridgeSession {
	t.Helper()
	spawn := h.waitEvent(t, "bridge_spawned", generation, "")
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(spawn["pid"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	h.live = handle
	listen := h.waitEvent(t, "bridge_api_listening", 0, spawn["spawn_id"].(string))
	h.waitEvent(t, "bridge_ready", generation, "")
	origin, ok := listen["origin"].(string)
	if !ok || origin == "" {
		t.Fatal("Bridge API origin missing", listen)
	}
	return productBridgeSession{origin: origin, handle: handle}
}

func (h *productProcessSupervisor) waitEvent(t *testing.T, event string, generation float64, spawnID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(h.log.Name())
		if err != nil {
			t.Fatal(err)
		}
		if end := bytes.LastIndexByte(data, '\n'); end >= 0 {
			for _, line := range bytes.Split(data[:end], []byte{'\n'}) {
				var record map[string]any
				if json.Unmarshal(line, &record) == nil && record["event"] == event &&
					(generation == 0 || record["generation"] == generation) &&
					(spawnID == "" || record["spawn_id"] == spawnID) {
					return record
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, _ := os.ReadFile(h.log.Name())
	t.Fatalf("%s generation %.0f unavailable: %s", event, generation, data)
	return nil
}

func (h *productProcessSupervisor) killBridge(t *testing.T, handle windows.Handle) {
	t.Helper()
	if err := windows.TerminateProcess(handle, 1); err != nil {
		t.Fatal(err)
	}
	waitProductProcess(t, handle)
	_ = windows.CloseHandle(handle)
	h.live = 0
}

func (h *productProcessSupervisor) killMaestro(t *testing.T, handle windows.Handle) {
	t.Helper()
	if err := h.command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err := <-h.result
	if err == nil {
		t.Fatal("abrupt Maestro exit reported clean")
	}
	waitProductProcess(t, handle)
	_ = windows.CloseHandle(handle)
	h.live = 0
}

func waitProductProcess(t *testing.T, handle windows.Handle) {
	t.Helper()
	status, err := windows.WaitForSingleObject(handle, 10000)
	if err != nil || status != windows.WAIT_OBJECT_0 {
		_ = windows.TerminateProcess(handle, 1)
		t.Fatalf("owned Bridge did not terminate: %d %v", status, err)
	}
}

func assertProcessGateRun(t *testing.T, origin string, goal flow.GoalID, run string) {
	t.Helper()
	state := queryProcessRuntime(t, origin, goal)
	for _, binding := range state.Snapshot.Bundle.Tasks[0].Workflow.Development.Units {
		if binding.Stage == flow.DevelopmentGate && !binding.Retired {
			if state.Units[binding.ID].LatestRun != run || state.Tasks[state.Snapshot.Bundle.Tasks[0].ID] == flow.TaskSucceeded {
				t.Fatal("real process replaced or completed pending Gate Run", state.Units[binding.ID])
			}
			return
		}
	}
	t.Fatal("pending Gate node missing after real process reopen")
}

func processCommand(t *testing.T, origin, path string, command, out any) {
	t.Helper()
	input, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, origin+path, bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", origin)
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != 200 {
		t.Fatalf("owner %s: HTTP %d %v %s", path, response.StatusCode, err, raw)
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		t.Fatalf("decode owner %s: %s", path, raw)
	}
}

func queryProcessRuntime(t *testing.T, origin string, goal flow.GoalID) flow.RuntimeQuery {
	t.Helper()
	var state flow.RuntimeQuery
	processCommand(t, origin, "/api/flow/runtime/query", localQuery{Project: "project", Goal: goal}, &state)
	return state
}

func waitProcessProductCompletion(t *testing.T, origin string, bundle flow.GoalBundle, gateRun string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	var last flow.RuntimeQuery
	for time.Now().Before(deadline) {
		state := queryProcessRuntime(t, origin, bundle.ID)
		last = state
		stages := processStageEvidence(t, state, gateRun)
		if state.Tasks[bundle.Tasks[0].ID] == flow.TaskSucceeded && stages[flow.DevelopmentGate] && stages[flow.DevelopmentReview] && stages[flow.DevelopmentPublish] {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	var session sessionObservation
	processCommand(t, origin, "/api/development/query", localQuery{Project: "project"}, &session)
	t.Fatalf("restarted supervised Bridge did not settle Gate, Review and publication: task=%s nodes=%+v session=%+v", last.Tasks[bundle.Tasks[0].ID], last.Units, session)
}

func processStageEvidence(t *testing.T, state flow.RuntimeQuery, gateRun string) map[flow.DevelopmentStage]bool {
	t.Helper()
	stages := map[flow.DevelopmentStage]bool{}
	for _, binding := range state.Snapshot.Bundle.Tasks[0].Workflow.Development.Units {
		if binding.Retired {
			continue
		}
		run := state.Units[binding.ID]
		if binding.Stage == flow.DevelopmentGate && run.LatestRun != gateRun {
			t.Fatal("process replaced retained Gate Run", run)
		}
		if binding.Stage == flow.DevelopmentGate || binding.Stage == flow.DevelopmentReview {
			stages[binding.Stage] = run.RunState == "succeeded"
		}
		if binding.Stage == flow.DevelopmentPublish && run.RunState == "suspended" {
			for _, reason := range run.Reasons {
				if reason.Code == "ref_confirmed" {
					stages[binding.Stage] = true
				}
			}
		}
	}
	return stages
}
