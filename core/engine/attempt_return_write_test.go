package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAttemptReturnWriteCancel(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.InternalError, `{}`)
	designOK(t, os.WriteFile(filepath.Join(f.dir, ".theora", "decisions"), []byte("not a directory"), 0600))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "human")), nil
	})
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	observed, done := make(chan error, 1), make(chan error, 1)
	f.e.afterAdviceResult = func(err error) { observed <- err; cancel() }
	go func() { _, err := f.e.attemptAdvice(ctx, a, source); done <- err }()
	actual := awaitSignal(t, f.waitCtx, observed)
	if actual == nil || errors.Is(actual, context.Canceled) {
		t.Fatal("fixture did not reach a real publication error", actual)
	}
	err := awaitSignal(t, f.waitCtx, done)
	if !errors.Is(err, actual) {
		t.Fatal("parent cancellation replaced human publication error", err, actual)
	}
	out := f.e.choiceOutcome(ctx, err)
	if !errors.Is(out.err, actual) {
		t.Fatal("collection lost publication error", out)
	}
	children := laneRows(t, f, source)
	if len(children) != 1 || children[0].Failure != graph.InternalError || children[0].Status != "failed" {
		t.Fatal("actual failure was recorded as interruption", children)
	}
}
