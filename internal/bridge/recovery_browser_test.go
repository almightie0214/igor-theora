package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestUIRecoveryAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("opt-in native browser acceptance")
	}
	limits := flow.ExecutionLimits{Concurrency: 2}
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "test", Mutations: true, CrewCeiling: limits, ProjectCeiling: limits}
	server, token, err := StartLocalAPI(context.Background(), resolvedTestConfig(t, t.TempDir()), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	input, _ := json.Marshal(map[string]any{"origin": server.Origin, "token": token})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "test-recovery-backend.mjs"))
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("recovery browser: %v\n%s", err, out)
	}
	api, bearer := acceptanceAPI(t, server)
	defer api.Close()
	saved := assertAcceptanceReplay[flow.UpdateExecutionPolicyCommand, flow.ExecutionPolicyReceipt](t, api, bearer, "/api/flow/policy", out)
	if saved.Revision != 1 || saved.Limits.Concurrency != 1 {
		t.Fatal("recovery created a duplicate policy", saved)
	}
}
