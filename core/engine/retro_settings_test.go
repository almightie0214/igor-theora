package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestRetroSettingsNextTick(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	f.e.deps.Retro.Every = "off"
	next := f.e.settings()
	next.Retro.Every = "1d"
	f.e.deps.Reload = func(context.Context) (*Settings, error) { return &next, nil }
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("retro/retro", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if req.Model != "retro" {
			t.Errorf("active run model changed to %s", req.Model)
		}
		if n == 0 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{{Title: "bad"}}})), nil
		}
		if !strings.Contains(req.Items[len(req.Items)-1].Output, "tool_error:") {
			t.Error("bad submission did not continue")
		}
		return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{}})), nil
	})
	f.tick()
	if f.e.retro == nil {
		t.Fatalf("reload did not start retro: %s", f.log.String())
	}
	awaitSignal(t, entered)
	next.Retro.Every = "off"
	next.Roles.Retro = Role{}
	f.tick()
	if f.e.settings().Retro.Every != "off" || f.e.retro == nil {
		t.Fatal("hot reload lost active run")
	}
	close(release)
	waitRetro(t, f)
	if runs := retroRuns(t, f); len(runs) != 1 || runs[0].Status != "succeeded" || f.provider.count("retro/retro") != 2 {
		t.Fatalf("run snapshot %+v requests %d", runs, f.provider.count("retro/retro"))
	}
}
