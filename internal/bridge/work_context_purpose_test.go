package bridge

import (
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestLongFlowPurposePreparesSelectsAndReplaysExactSession(t *testing.T) {
	rt, err := openRuntime(t.Context(), resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	b := harnessBundle()
	identity := flow.WorkID(strings.Repeat(strings.Repeat("a", 64)+"/", 4) + "intake-" + strings.Repeat("b", 64) + "-task-1-review")
	b.Tasks[0].Workflow.Units[0].ID = identity
	b.Tasks[0].Workflow.Units[0].SessionPurpose = "review:" + string(identity)
	b.Tasks[0].Workflow.Units[0].ContextKey = ""
	b.Tasks[0].Workflow.Requirements[0].From = identity
	if _, err = rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	q := harnessClaim(t, rt.root.flow, "long-purpose")
	material, err := rt.root.flow.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		t.Fatal(err)
	}
	if err = rt.agents.prepareWorkSelection(t.Context(), q, &request); err != nil {
		t.Fatal("Flow-issued purpose failed ordinary preparation/selection", err)
	}
	selected, err := rt.root.flow.WorkContextAdmission(t.Context(), q)
	if err != nil || selected.Purpose != q.SessionPurpose || selected.Session != request.SelectedSession || q.ContextKey != q.SessionPurpose {
		t.Fatal("Flow changed exact owner identity or selection", selected, err)
	}
	prepared, err := rt.agents.store.QueryWorkSessionPreparation(t.Context(), string(q.Project), request.SessionPreparation)
	if err != nil || prepared.Purpose != q.SessionPurpose || prepared.Session != selected.Session {
		t.Fatal("Studio changed purpose or selected another Session", prepared, err)
	}
	replayed := request
	if err = rt.agents.prepareWorkSelection(t.Context(), q, &replayed); err != nil || !reflect.DeepEqual(replayed, request) {
		t.Fatal("lost selection response changed exact admission binding", err)
	}
}
