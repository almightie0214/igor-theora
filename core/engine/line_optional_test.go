package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskWithoutLineBudgetCanChangeBudgetNamedFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"theora.budget.json"}, Allowed: []string{"theora.budget.json"}}}, nil)
	if f.e.deps.ReadLineBudget != nil || f.e.deps.MeasureLines != nil {
		t.Fatal("fixture unexpectedly enables Theora policy")
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if text := itemsText(req.Items); strings.Contains(text, "# Code size budget") {
			t.Error("Theora budget in unrelated project packet")
		}
		return writeSubmit("theora.budget.json", "project-owned data\n"), nil
	})
	f.done()
	if body := f.fileAt(f.publishedHead(), "theora.budget.json"); body != "project-owned data\n" {
		t.Fatal("unrelated project file was not merged", body)
	}
}
