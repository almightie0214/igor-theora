package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func seedSubmittedAttempt(t *testing.T, f *fixture) *attemptState {
	_, a := seedRestartAttempt(t, f)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "first\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	return a
}
