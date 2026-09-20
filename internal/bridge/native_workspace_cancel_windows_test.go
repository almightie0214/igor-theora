//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The native fault is a real Git builtin held open on stdin after the existing
// BindProcess callback has completed workspace allocation and ProcessTools
// approval. It does not replace the operational Git binary or seed owner facts.
func TestNativeWorkspaceCancellationRequiresExplicitTaskWake(t *testing.T) {
	f := newWorkspaceCancelFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var nativeErr error
	binding := nativeWorkspaceFailureBinding(t, f, func(ctx context.Context, path string) error {
		nativeErr = nativeWorkspaceCancelGit(t, ctx, path, cancel)
		return fmt.Errorf("native Git BindProcess fault: %w", nativeErr)
	})
	first, err := f.rt.agents.DispatchNext(ctx, f.claim("native-cancel-after-workspace"), binding)
	if !errors.Is(err, nativeErr) || first.RunID == "" || len(f.claims) != 1 {
		t.Fatalf("native pre-model failure did not settle: receipt=%+v claims=%d err=%v", first, len(f.claims), err)
	}
	if ctx.Err() != context.Canceled || errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled parent with only the wrapped native ExitError: context=%v err=%v", ctx.Err(), err)
	}
	original := nativeWorkspaceCancelSource(t, f, first.RunID, "cancelled")
	workspace := f.workspaces[0]
	files := workspaceCancelFiles(t, workspace)
	f.assertStopped(t, original, files)
	f.reopen(t)
	f.assertStopped(t, original, files)
	f.plainWake(t, "native-plain-wake-after-reopen", original, files)
	f.pause(t, true, "native-pause-without-resume")
	f.plainWake(t, "native-plain-wake-while-paused", original, files)
	f.pause(t, false, "native-unpause-without-resume")
	f.plainWake(t, "native-plain-wake-after-unpause", original, files)

	current, err := f.rt.root.flow.QueryExecutionControl(t.Context(), f.api.flowCaller(), original.Request.Project)
	if err != nil {
		t.Fatal(err)
	}
	bundle := currentDevelopmentBundle(t, f.rt)
	command := sessionWakeCommand{Project: bundle.Project, Goal: bundle.ID, Task: bundle.Tasks[0].ID,
		CommandID: "explicit-native-workspace-resume", ResumeStopped: true, ExpectedRevision: bundle.Tasks[0].Graph.Revision,
		ExpectedScopeRevision: current.ScopeRevision, ExpectedControlRevision: current.Control.Revision}
	wake := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", command)
	if len(wake.Sources) != 1 || wake.Sources[0].Run != first.RunID || wake.Sources[0].ResultDigest != original.ResultDigest {
		t.Fatal("explicit Task wake lost its actual native cancellation source", wake)
	}
	completed, err := f.rt.agents.DispatchNext(t.Context(), f.claim("explicit-native-resume-dispatch"), f.processBinding(t, nil))
	if err != nil {
		t.Fatal("ordinary explicit resume failed", err)
	}
	f.assertResumed(t, original, workspace, files, completed)
	t.Logf("native-canceled Run %s retained its result, allocation/files/index and zero model admissions across real owner close/reopen, plain wake and unpause; explicit Task wake completed new Run %s with one model admission, two provider turns, one Tool and one submission Artifact", first.RunID, completed.RunID)
}

func nativeWorkspaceFailureBinding(t *testing.T, f *workspaceCancelFixture, fail func(context.Context, string) error) AgentBinding {
	t.Helper()
	b := f.processBinding(t, nil)
	bind := b.BindProcess
	b.BindProcess = func(ctx context.Context, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ToolEffectAuthority, error) {
		approved, authority, err := bind(ctx, w, scope, req)
		if err != nil {
			return approved, authority, err
		}
		return approved, authority, fail(ctx, w.Path)
	}
	return b
}

func nativeWorkspaceCancelGit(t *testing.T, ctx context.Context, path string, cancel context.CancelFunc) error {
	t.Helper()
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()
	command := exec.CommandContext(ctx, "git", "hash-object", "--stdin")
	command.Dir, command.Stdin = path, input
	// Retain CommandContext's real Process.Kill. Close the controlled input only
	// after the kill so EOF cannot let Git exit successfully before cancellation.
	// Wait joins the child, context watcher and stdin copier before this returns.
	kill := command.Cancel
	killed := make(chan error, 1)
	command.Cancel = func() error {
		err := kill()
		_ = writer.Close()
		killed <- err
		return err
	}
	if err := command.Start(); err != nil {
		t.Fatal("start real native Git stdin fault", err)
	}
	cancel()
	err := command.Wait()
	select {
	case killErr := <-killed:
		if killErr != nil {
			t.Fatal("CommandContext did not kill the owned Git child", killErr)
		}
	default:
		t.Fatal("native Git returned without the controlled context cancellation", err)
	}
	var exited *exec.ExitError
	if !errors.As(err, &exited) || errors.Is(err, context.Canceled) {
		t.Fatalf("expected actual native ExitError without a context.Canceled chain: %T %v", err, err)
	}
	if command.ProcessState == nil || command.ProcessState.ExitCode() == 0 {
		t.Fatal("native Git child was not reaped with a failed exit status")
	}
	t.Logf("real git hash-object --stdin: child %d started, killed by CommandContext and reaped; exit=%d error=%T errors.Is(context.Canceled)=%t context=%v", command.Process.Pid, command.ProcessState.ExitCode(), err, errors.Is(err, context.Canceled), ctx.Err())
	return err
}

func nativeWorkspaceCancelSource(t *testing.T, f *workspaceCancelFixture, run, reason string) flow.ExecutionOperationSource {
	t.Helper()
	original := f.source(t, run)
	var stopped flow.SettleCommand
	if err := json.Unmarshal(original.Result, &stopped); err != nil {
		t.Fatal(err)
	}
	if stopped.Class != "effect_unknown" || stopped.EffectState != "unknown" || original.Operation.State != "settled" {
		t.Fatalf("pre-model failure lost its authentic result or completed workspace operation: %+v operation=%+v", stopped, original.Operation)
	}
	if stopped.Reason != reason {
		t.Errorf("pre-model stop reason=%q, want %q", stopped.Reason, reason)
	}
	return original
}

func TestNativeWorkspaceCancellationReasonRejectsOtherFailures(t *testing.T) {
	for _, name := range []string{"deadline", "wrapped-deadline", "error-text"} {
		t.Run(name, func(t *testing.T) {
			f := newWorkspaceCancelFixture(t)
			ctx := t.Context()
			if name == "deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
			}
			binding := nativeWorkspaceFailureBinding(t, f, func(execution context.Context, _ string) error {
				switch name {
				case "deadline":
					<-execution.Done()
					return fmt.Errorf("native admission deadline: %w", execution.Err())
				case "wrapped-deadline":
					return fmt.Errorf("native admission deadline: %w", context.DeadlineExceeded)
				default:
					return errors.New("git failed: context canceled")
				}
			})
			result, err := f.rt.agents.DispatchNext(ctx, f.claim("noncancelled-"+name), binding)
			if err == nil || result.RunID == "" || len(f.claims) != 1 {
				t.Fatalf("did not reach approved pre-model failure: %+v claims=%d err=%v", result, len(f.claims), err)
			}
			if name == "deadline" && ctx.Err() != context.DeadlineExceeded {
				t.Fatal("original context did not reach its actual deadline", ctx.Err())
			}
			original := nativeWorkspaceCancelSource(t, f, result.RunID, "")
			f.assertStopped(t, original, workspaceCancelFiles(t, f.workspaces[0]))
			t.Logf("%s retained unknown result without cancelled reason: context=%v err=%v", name, ctx.Err(), err)
		})
	}
}
