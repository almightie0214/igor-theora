package bridge

import (
	"context"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Mounted production UI, real authenticated transport and owner stores; no Run
// or provider is started to demonstrate input retention and approved adoption.
func TestUITaskInputAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("set THEORA_UI_ACCEPTANCE=1, BROWSER_PATH and TASK_TMP")
	}
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	server, token, err := StartLocalAPI(ctx, config, LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "task-input-acceptance"})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	bundle := harnessBundle()
	bundle.Tasks[0].Description = "https://example.invalid/original-requirements"
	if _, err = server.runtime.root.flow.Publish(ctx, flow.PublishCommand{Project: bundle.Project, CommandID: "task-input-browser-publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	result := acceptanceBrowser(t, server, token, map[string]any{"phase": "task-input"})
	api, bearer := acceptanceAPI(t, server)
	defer api.Close()
	saved := decodeAcceptance[struct {
		Command studio.TaskMessageCommand
		Receipt studio.TaskMessageReceipt
	}](t, result["input"])
	receipt := localResult[studio.TaskMessageReceipt](t, api, bearer, "/api/task/messages/submit", saved.Command)
	if receipt.Command != saved.Receipt.Command || receipt.Body != "브라우저에서 저장한 입력\n원래 기준 유지" || receipt.Run != "" || receipt.State != "waiting" {
		t.Fatalf("Task input owner receipt: %+v", receipt)
	}
	current, err := server.runtime.root.flow.QueryTaskRequirements(ctx, bundle.Project, bundle.ID, "A")
	if err != nil || current.RequirementsRevision != 2 || current.Effective != "브라우저에서 승인한 새 요구사항" || len(current.Amendments) != 1 || current.Amendments[0].State != "adopted" {
		t.Fatalf("requirements owner receipt: %+v %v", current, err)
	}
	scope := localResult[flow.ExecutionScopeReceipt](t, api, bearer, "/api/flow/scope/query", localQuery{Project: "project"})
	if scope.Active || scope.Revision != 0 {
		t.Fatalf("save/adoption started execution: %+v", scope)
	}
	t.Log("mounted Task composer -> real authenticated API -> original input and one adopted amendment; no implicit Start")
}
