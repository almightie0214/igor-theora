package bridge

import (
	"context"
	"os"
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
	t.Log("real form -> Flow Goal/dependencies -> two overlapping endpoints -> four-member approved scope; production assets and AX naming/reflow captured")
}
