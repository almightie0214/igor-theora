package bridge

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func developmentEffectPair(t *testing.T) (*bridgeRuntime, flow.ExecutionRequest, flow.ExecutionRequest) {
	t.Helper()
	_, _, rt := localAPIFixture(t)
	b := harnessBundle()
	b.Edges = nil
	if _, err := rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: b.Project, CommandID: "parallel", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	current, err := rt.root.flow.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	scopes := make(map[flow.WorkID]flow.ExecutionResources)
	for id := range current.Snapshot.Units {
		scopes[id] = flow.ExecutionResources{OperationKeys: []string{"repo"}}
	}
	c := flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "a", Resources: scopes}
	first, err := rt.root.flow.Claim(t.Context(), c)
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	c.CommandID = "b"
	second, err := rt.root.flow.Claim(t.Context(), c)
	if err != nil || second.Request == nil {
		t.Fatal(second, err)
	}
	return rt, *first.Request, *second.Request
}

func TestDevelopmentLiveContentionWaitsAndRunsOnce(t *testing.T) {
	rt, a, b := developmentEffectPair(t)
	if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), a, "process-owner", "repo"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var checks, calls atomic.Int32
	auth := rt.agents.bindToolEffectAuthority(b, AgentBinding{Development: &DevelopmentBinding{Stage: flow.DevelopmentImplement, GitRepository: "repo"}}, &studio.ToolEffectAuthority{Current: func(context.Context, studio.ProcessApproval) error { return nil }})
	done := make(chan error, 1)
	go func() {
		err := waitDevelopmentEffect(t.Context(), func() error {
			checks.Add(1)
			return rt.root.flow.ValidateExecutionProcessAvailable(t.Context(), b, "process-next", "repo")
		})
		if err == nil {
			err = auth.ProcessReady(t.Context(), "next")
		}
		if err == nil {
			err = rt.agents.withDevelopmentEffect(t.Context(), b, "repo", "process-next", func() (bool, error) { calls.Add(1); return true, auth.ProcessReady(t.Context(), "next") })
		}
		done <- err
	}()
	waitEffectChecks(t, &checks)
	if calls.Load() != 0 {
		t.Fatal("effect dispatched during contention")
	}
	if err := rt.root.flow.SettleExecutionOperation(t.Context(), a, "process-owner", true); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("live release did not wake")
	}
	if calls.Load() != 1 {
		t.Fatal("dispatch count", calls.Load())
	}
	if err := rt.agents.withDevelopmentEffect(t.Context(), b, "repo", "process-next", func() (bool, error) { calls.Add(1); return true, nil }); !errors.Is(err, flow.ErrOperationReplayed) {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("replay dispatched")
	}
}

func waitEffectChecks(t *testing.T, n *atomic.Int32) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for n.Load() < 2 {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("wait did not reobserve")
		}
	}
}

func TestDevelopmentEffectWaitCancellationAndProtection(t *testing.T) {
	for _, mode := range []string{"cancel", "unknown", "ended", "scope"} {
		t.Run(mode, func(t *testing.T) {
			rt, a, b := developmentEffectPair(t)
			if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), a, "process-owner", "repo"); err != nil || !ok {
				t.Fatal(ok, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var observations, calls atomic.Int32
			done := make(chan error, 1)
			go func() {
				done <- waitDevelopmentEffect(ctx, func() error {
					observations.Add(1)
					acquired, err := rt.root.flow.ReserveExecutionOperation(ctx, b, "process-waiter", "repo")
					if acquired {
						calls.Add(1)
						return nil
					}
					if err == nil {
						return flow.ErrOperationContended
					}
					return err
				})
			}()
			waitEffectChecks(t, &observations)
			var err error
			switch mode {
			case "cancel":
				cancel()
			case "unknown":
				err = rt.root.flow.SettleExecutionOperation(t.Context(), a, "process-owner", false)
			case "ended":
				_, err = rt.database.Exec(`UPDATE flow_work_progress SET state='pending' WHERE current_execution=?`, b.RunID)
			case "scope":
				_, err = rt.database.Exec(`UPDATE flow_execution_scopes SET approval=json_set(approval,'$.Active',json('false'))`)
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case err = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("wait continued after cancellation/protection")
			}
			expected := map[string]error{"cancel": context.Canceled, "unknown": nil, "ended": flow.ErrStaleRun, "scope": flow.ErrExecutionHeld}[mode]
			wantedCalls := int32(0)
			if mode == "unknown" {
				wantedCalls = 1
			}
			if !errors.Is(err, expected) || calls.Load() != wantedCalls {
				t.Fatal("wait boundary", calls.Load(), err)
			}
		})
	}
}

func TestDevelopmentEffectPanicRetainsUnjoinedWriter(t *testing.T) {
	rt, q, _ := developmentEffectPair(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("missing effect panic")
			}
		}()
		_ = rt.agents.withDevelopmentEffect(t.Context(), q, "repo", "process-panic", func() (bool, error) { panic("effect started") })
	}()
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "process-panic")
	if err != nil || source.Operation.State != "active" {
		t.Fatal(source.Operation, err)
	}
}

func TestDevelopmentIncompleteCleanupRetainsLiveWriter(t *testing.T) {
	rt, a, b := developmentEffectPair(t)
	_, err := rt.agents.withDispatch(t.Context(), a, func(ctx context.Context) (flow.SettleCommand, error) {
		err := rt.agents.withDevelopmentEffect(ctx, a, "repo", "process-incomplete", func() (bool, error) {
			return false, nativeprocess.ErrCleanupIncomplete
		})
		return flow.SettleCommand{}, err
	})
	if !errors.Is(err, nativeprocess.ErrCleanupIncomplete) {
		t.Fatal(err)
	}
	if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), b, "process-next", "repo"); ok || err != nil && !errors.Is(err, flow.ErrOperationContended) {
		t.Fatal("unjoined writer lost physical occupancy", ok, err)
	}
}

func TestNativeToolReplyCannotReleaseIncompleteCleanup(t *testing.T) {
	rt, a, b := developmentEffectPair(t)
	_, err := rt.agents.withDispatch(t.Context(), a, func(ctx context.Context) (flow.SettleCommand, error) {
		toolErr := rt.agents.withNativeToolEffect(ctx, a, "repo", "process-incomplete", func() (bool, error) {
			return false, nativeprocess.ErrCleanupIncomplete
		})
		if !errors.Is(toolErr, nativeprocess.ErrCleanupIncomplete) {
			t.Fatal("native Tool boundary lost cleanup error", toolErr)
		}
		// Studio may expose the error as a Tool reply and end its loop normally.
		// A normal loop return cannot discharge the still active native writer.
		return flow.SettleCommand{}, nil
	})
	if !errors.Is(err, flow.ErrOperationOwnerActive) {
		t.Fatal("executor release accepted incomplete Tool cleanup", err)
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), a.Project, a.RunID, "process-incomplete")
	if err != nil || source.Operation.State != "active" {
		t.Fatal("original operation was settled", source.Operation, err)
	}
	if ok, err := rt.root.flow.ReserveExecutionOperation(t.Context(), b, "process-next", "repo"); ok || err != nil && !errors.Is(err, flow.ErrOperationContended) {
		t.Fatal("incomplete Tool writer lost same-key occupancy", ok, err)
	}
}
