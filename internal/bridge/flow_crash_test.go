package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type crashEvidence struct {
	Start   *flow.StartExecutionCommand
	Request flow.ExecutionRequest
	Receipt flow.SettleReceipt
}

func TestFlowCrashHelper(t *testing.T) {
	stage := os.Getenv("THEORA_FLOW_CRASH_STAGE")
	if stage == "" {
		return
	}
	dir := os.Getenv("THEORA_FLOW_CRASH_DIR")
	lease, err := acquireRuntimeLease(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	parts := strings.Split(stage, "/")
	probe := &crashDriver{mode: parts[1]}
	sql.Register("flow-crash-probe", probe)
	db, err := sql.Open("flow-crash-probe", sqliteDSN(filepath.Join(dir, "bridge.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := prepareOwnerStorage(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	r, err := flow.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(context.Background(), flow.RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	runCrashStage(t, r, probe, parts[0])
	t.Fatal("crash boundary was not reached")
}

func runCrashStage(t *testing.T, r flow.Root, probe *crashDriver, operation string) {
	t.Helper()
	if operation == "start" {
		runStartCrashStage(t, r, probe)
		return
	}
	if operation == "publish" {
		emitCrashEvidence(t, crashEvidence{})
		probe.armed = true
		harnessPublish(t, r)
		return
	}
	harnessPublish(t, r)
	if operation == "claim" {
		emitCrashEvidence(t, crashEvidence{})
		probe.armed = true
		harnessClaim(t, r, "claim-produce")
		return
	}
	q := harnessClaim(t, r, "claim-produce")
	if operation == "decide" {
		receipt := harnessSettle(t, r, q)
		q = harnessClaim(t, r, "claim-decide")
		emitCrashEvidence(t, crashEvidence{Request: q, Receipt: receipt})
		probe.armed = true
		probe.stop(probe.mode)
		return
	}
	emitCrashEvidence(t, crashEvidence{Request: q})
	probe.armed = true
	harnessSettle(t, r, q)
}

func emitCrashEvidence(t *testing.T, evidence crashEvidence) {
	t.Helper()
	if err := json.NewEncoder(os.Stdout).Encode(evidence); err != nil {
		t.Fatal(err)
	}
}

func killAtFlowBoundary(t *testing.T, dir, stage string) crashEvidence {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFlowCrashHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), "THEORA_FLOW_CRASH_STAGE="+stage, "THEORA_FLOW_CRASH_DIR="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	decoder := json.NewDecoder(stdout)
	var evidence crashEvidence
	if err := decoder.Decode(&evidence); err != nil {
		t.Fatal(err)
	}
	var marker string
	if err := decoder.Decode(&marker); err != nil {
		t.Fatal(err)
	}
	if marker != "boundary" {
		t.Fatal(marker)
	}
	// Verify the helper follows the same exclusive ownership procedure as Bridge.
	if rt, err := openRuntime(context.Background(), resolvedTestConfig(t, dir)); !errors.Is(err, errDataDirectoryInUse) {
		if rt != nil {
			_ = rt.Close()
		}
		t.Fatalf("helper did not retain lease: %v", err)
	}
	killErr := cmd.Process.Kill()
	err = cmd.Wait()
	waited = true
	if !crashWaitConfirmsKill(killErr, err, cmd.ProcessState) {
		t.Fatalf("helper force-kill not confirmed: Kill=%v Wait=%v ProcessState=%v", killErr, err, cmd.ProcessState)
	}
	return evidence
}

func TestFlowOwnedCrashMatrix(t *testing.T) {
	for _, stage := range []string{"publish/before", "publish/after", "claim/before", "claim/after", "settle/before", "settle/middle", "settle/after", "decide/after"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			evidence := killAtFlowBoundary(t, dir, stage)
			rt, err := openRuntime(context.Background(), resolvedTestConfig(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			verifyCrashRecovery(t, rt.root.flow, stage, evidence)
		})
	}
}

func verifyCrashRecovery(t *testing.T, r flow.Root, stage string, evidence crashEvidence) {
	t.Helper()
	ctx := context.Background()
	_, err := r.QueryBundle(ctx, "project", "goal", 0)
	if stage == "publish/before" {
		if !errors.Is(err, flow.ErrNotFound) {
			t.Fatal(err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	first := harnessPublish(t, r)
	if again := harnessPublish(t, r); first != again {
		t.Fatal("publish receipt changed")
	}
	if err := r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	startFlowFixture(t, r, "project", "crash-recovery-start")
	if stage == "decide/after" {
		verifyInterruptedBranch(t, r, evidence)
		return
	}
	if strings.HasPrefix(stage, "settle/") {
		verifyCrashResult(t, r, stage, evidence.Request)
		return
	}
	q := harnessClaim(t, r, "next")
	if q.SessionPurpose != "produce" || q.WorkflowRun == "" || q.RunID == "" {
		t.Fatalf("unexpected recovery: %+v", q)
	}
	if stage == "claim/after" {
		assertRecoveredClaimOrigin(t, r, q)
	}
}

func assertRecoveredClaimOrigin(t *testing.T, r flow.Root, q flow.ExecutionRequest) {
	t.Helper()
	original, err := r.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "claim-produce", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || !original.Replayed || original.Request == nil || original.Request.RunID == q.RunID || original.Request.WorkflowRun != q.WorkflowRun || original.Request.WorkUnit != q.WorkUnit || !reflect.DeepEqual(original.Request.Inputs, q.Inputs) {
		t.Fatal("recovery did not create a new execution while preserving the original receipt", original, q, err)
	}
}

func verifyCrashResult(t *testing.T, r flow.Root, stage string, old flow.ExecutionRequest) {
	t.Helper()
	receipt, err := r.Settle(context.Background(), fakeResult(old))
	if stage != "settle/after" {
		if !errors.Is(err, flow.ErrStaleRun) {
			t.Fatal(err)
		}
		q := harnessClaim(t, r, "replacement")
		if q.WorkUnit != old.WorkUnit || q.WorkflowRun != old.WorkflowRun || q.RunID == old.RunID || !reflect.DeepEqual(q.Inputs, old.Inputs) {
			t.Fatal(q)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	again := harnessSettle(t, r, old)
	if !reflect.DeepEqual(receipt, again) {
		t.Fatal("result replay changed")
	}
	q := harnessClaim(t, r, "next")
	if q.SessionPurpose != "decide" || q.Inputs["in"].ProducerRun != old.RunID {
		t.Fatal(q)
	}
}

func verifyInterruptedBranch(t *testing.T, r flow.Root, evidence crashEvidence) {
	t.Helper()
	if _, err := r.Settle(context.Background(), fakeResult(evidence.Request)); !errors.Is(err, flow.ErrStaleRun) {
		t.Fatal(err)
	}
	q := harnessClaim(t, r, "retry-decide")
	if q.SessionPurpose != "decide" || q.WorkflowRun != evidence.Request.WorkflowRun || q.RunID == evidence.Request.RunID || !reflect.DeepEqual(q.Inputs, evidence.Request.Inputs) {
		t.Fatal(q)
	}
	if q.Inputs["in"].ProducerRun != evidence.Receipt.RunID {
		t.Fatal("lost accepted producer")
	}
	harnessSettle(t, r, q)
	q = harnessClaim(t, r, "selected-leaf")
	if q.SessionPurpose != "left" {
		t.Fatal(q)
	}
	harnessSettle(t, r, q)
	state, err := r.QueryRuntime(t.Context(), "project", "goal")
	if err != nil || state.Snapshot.Units[harnessWorkID(t, r, "A", "right")].State != flow.WorkSkipped || state.Units[harnessWorkID(t, r, "A", "right")].LatestRun != "" {
		t.Fatal("unselected branch acquired execution or result", state.Units[harnessWorkID(t, r, "A", "right")], err)
	}
	q = harnessClaim(t, r, "dependent-task")
	if q.Task != "B" || q.SessionPurpose != "finish" {
		t.Fatal(q)
	}
	harnessSettle(t, r, q)
	noReady, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "completed"})
	if err != nil || noReady.Request != nil {
		t.Fatal(noReady, err)
	}
}
