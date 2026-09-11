package bridge

import (
	"context"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestUIRunReaderAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("opt-in native browser acceptance")
	}
	limits := flow.ExecutionLimits{Concurrency: 2}
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "test", Mutations: true, CrewCeiling: limits, ProjectCeiling: limits}
	s, token, err := StartLocalAPI(context.Background(), resolvedTestConfig(t, t.TempDir()), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	harnessPublish(t, s.runtime.root.flow)
	request := harnessClaim(t, s.runtime.root.flow, "reader-claim")
	manifest := admitDetailFixture(t, s.runtime, request)
	acceptanceBrowser(t, s, token, map[string]any{"phase": "run-reader", "run": request.RunID, "agent": manifest.ID})
}
