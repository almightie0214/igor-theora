package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestUIPermissionAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("opt-in native browser acceptance")
	}
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "test", Mutations: true}
	server, token, err := StartLocalAPI(context.Background(), resolvedTestConfig(t, t.TempDir()), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	bundle := harnessBundle()
	bundle.Objective = "승인 화면 검증"
	bundle.Tasks[0].Objective = "프로젝트 코드 테스트"
	if _, err := server.runtime.root.flow.Publish(context.Background(), flow.PublishCommand{Project: "project", CommandID: "browser-goal", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	profile := studio.ProcessProfiles()[0]
	scope := studio.ExecutionScope{Workspace: t.TempDir(), Scratch: t.TempDir(), ScopeDigest: [32]byte{1}}
	session := &developmentSession{rt: server.runtime, config: DevelopmentSessionConfig{API: cfg}, processes: map[string]*sessionProcess{"run": {Run: "run", Goal: "goal", Task: bundle.Tasks[0].ID, Execution: scope, Profile: profile}}}
	server.handler.developmentRoutes(session)
	input, _ := json.Marshal(map[string]any{"origin": server.Origin, "token": token, "workspace": scope.Workspace})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "test-permissions-browser.mjs"))
	cmd.Stdin = bytes.NewReader(input)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("permission browser: %v\n%s", err, out)
	}
	if session.processes["run"].ApprovalID == "" {
		t.Fatal("browser did not approve actual owner scope")
	}
}
