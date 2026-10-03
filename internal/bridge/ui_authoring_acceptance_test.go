package bridge

import (
	"context"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestUIAuthoringAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("set THEORA_UI_ACCEPTANCE=1, BROWSER_PATH and TASK_TMP")
	}
	ctx := context.Background()
	config, apiConfig := folderServerFixture(t)
	apiConfig.Project, apiConfig.LocalAuthBypass = "project", false
	server, token, err := StartLocalAPI(ctx, config, apiConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	result := acceptanceBrowser(t, server, token, map[string]any{"phase": "authoring", "componentOnly": true})
	receipt := decodeAcceptance[flow.PublishReceipt](t, result["receipt"])
	preparation := decodeAcceptance[studio.AuthoringPreparation](t, result["preparation"])
	bundle, err := server.runtime.root.flow.QueryBundle(ctx, "project", receipt.GoalID, 0)
	if err != nil || bundle.AuthoringOrigin == nil || bundle.AuthoringOrigin.Decision != preparation.Decision || len(bundle.Tasks) != 3 || len(bundle.Edges) != 1 {
		t.Fatal("stored approved bundle", bundle, err)
	}
	scope, err := server.runtime.root.flow.QueryExecutionScope(ctx, "project")
	if err != nil || scope.Active || scope.Revision != 0 {
		t.Fatal("publish started work", scope, err)
	}
	api, bearer := acceptanceAPI(t, server)
	defer api.Close()
	preview := localResult[flow.ExecutionScopePreview](t, api, bearer, "/api/authoring/case/projection", localQuery{Project: "project", Goal: receipt.GoalID})
	if len(preview.Parallel) == 0 || len(preview.ClaimCandidates) != 2 {
		t.Fatalf("registered projection: %+v", preview)
	}
	t.Log("mounted production authoring -> authenticated Bridge -> exact approval/Flow publish -> stored requirements/edges -> scope projection; no Start or model call")
}
