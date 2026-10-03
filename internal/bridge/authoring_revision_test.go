package bridge

import (
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestAuthoringStableKeysCompileAndMissingReferences(t *testing.T) {
	r := studio.AuthoringRevision{Project: "project", Case: "case", Revision: 2, Digest: [32]byte{1},
		Draft: studio.AuthoringDraft{Goal: studio.AuthoringGoal{Title: "Goal"}, Tasks: []studio.AuthoringTask{
			{Key: "b", Title: "B", Content: "B body", Predecessors: []string{"a"}},
			{Key: "a", Title: "A", Content: "A body"},
		}}}
	compile := func() (flow.PublishCommand, []AuthoringFieldError) {
		return compileAuthoringRevision(r, strings.Repeat("ab", 32), "decision", "repo/main", "authority")
	}
	c, fields := compile()
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	if len(c.Bundle.Edges) != 1 || c.Bundle.Edges[0].From != c.Bundle.Tasks[1].ID || c.Bundle.Edges[0].To != c.Bundle.Tasks[0].ID {
		t.Fatalf("reordering changed dependency: %+v", c.Bundle.Edges)
	}
	r.Draft.Tasks = r.Draft.Tasks[:1]
	if _, fields := compile(); len(fields) == 0 {
		t.Fatal("deleted key silently rebound")
	}
	r.Draft.Tasks[0].Predecessors = []string{"b"}
	if _, fields := compile(); len(fields) == 0 {
		t.Fatal("self edge accepted")
	}
}
