package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func approvedFixture(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)

	t.Cleanup(func() {
		if err := f.e.stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Run a host command?"})), nil
	})
	return f
}
