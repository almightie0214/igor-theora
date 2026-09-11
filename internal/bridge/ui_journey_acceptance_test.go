package bridge

import (
	"context"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestUIJourneyAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("set THEORA_UI_ACCEPTANCE=1, BROWSER_PATH and TASK_TMP")
	}
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "journey", Mutations: true, Administrator: true,
		CrewCeiling: flow.ExecutionLimits{Concurrency: 2}, ProjectCeiling: flow.ExecutionLimits{Concurrency: 2}}
	s, token, err := StartLocalAPI(ctx, config, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	acceptanceBrowser(t, s, token, map[string]any{"phase": "journey"})
	list, err := s.runtime.root.flow.QueryTaskList(ctx, "project")
	if err != nil || len(list.Goals) != 1 {
		t.Fatalf("one real registered Goal: %+v %v", list, err)
	}
	b := list.Goals[0].Bundle
	if b.Objective != "핵심 사용자 흐름 검증" || len(b.Tasks) != 4 || len(b.Edges) != 3 {
		t.Fatalf("ordinary form did not preserve titles/tasks/dependencies: %+v", b)
	}
	api, bearer := acceptanceAPI(t, s)
	scope := localResult[flow.ExecutionScopeReceipt](t, api, bearer, "/api/flow/scope/query", localQuery{Project: "project"})
	if scope.Revision != 1 || len(scope.Members) != 4 {
		t.Fatalf("overlapping endpoints must produce four unique members: %+v", scope)
	}
	assertJourneyTopology(t, b, scope)
	t.Log("real form -> Flow Goal/dependencies -> two overlapping endpoints -> four-member approved scope; production assets and AX naming/reflow captured")
}

func assertJourneyTopology(t *testing.T, b flow.GoalBundle, scope flow.ExecutionScopeReceipt) {
	t.Helper()
	names := make(map[flow.TaskID]string)
	for _, task := range b.Tasks {
		names[task.ID] = task.Objective
	}
	var edges []string
	for _, edge := range b.Edges {
		if edge.Kind != flow.RequiresSuccess {
			t.Fatalf("unexpected dependency kind: %+v", edge)
		}
		edges = append(edges, names[edge.From]+" -> "+names[edge.To])
	}
	sort.Strings(edges)
	wantEdges := []string{"A 조사 -> D 통합", "B 구현 -> D 통합", "C 검증 -> D 통합"}
	if !reflect.DeepEqual(edges, wantEdges) {
		t.Fatalf("registered dependency identities: %v, want %v", edges, wantEdges)
	}
	labels := func(refs []flow.ScopeTaskRef) []string {
		var out []string
		for _, ref := range refs {
			if ref.Goal != b.ID || names[ref.Task] == "" {
				t.Fatalf("scope contains a foreign or unknown task: %+v", ref)
			}
			out = append(out, names[ref.Task])
		}
		sort.Strings(out)
		return out
	}
	if got := labels(scope.Members); !reflect.DeepEqual(got, []string{"A 조사", "B 구현", "C 검증", "D 통합"}) {
		t.Fatalf("approved member identities (including duplicates): %v", got)
	}
	if scope.Selection.Mode != flow.ScopeThroughTasks || !reflect.DeepEqual(labels(scope.Selection.Endpoints), []string{"B 구현", "D 통합"}) {
		t.Fatalf("approved endpoint selection: %+v", scope.Selection)
	}
}
