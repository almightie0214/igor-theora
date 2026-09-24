package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Browser acceptance is opt-in, not a mandatory production execution node.
// Only executor outcomes are scripted; UI transport and owner stores are real.
func TestUIBackendAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("set THEORA_UI_ACCEPTANCE=1, BROWSER_PATH and TASK_TMP for native browser acceptance")
	}
	if os.Getenv("BROWSER_PATH") == "" || os.Getenv("TASK_TMP") == "" {
		t.Fatal("native browser acceptance requires BROWSER_PATH and TASK_TMP")
	}
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy-v1", Mutations: true, Administrator: true,
		CrewCeiling: flow.ExecutionLimits{Concurrency: 2}, ProjectCeiling: flow.ExecutionLimits{Concurrency: 2}}
	s, token, err := StartLocalAPI(ctx, config, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			_ = s.Close()
		}
	}()
	publish := flow.PublishCommand{Project: "project", CommandID: "ui-acceptance-publish", Bundle: harnessBundle()}
	configured := acceptanceBrowser(t, s, token, map[string]any{"phase": "configure", "publish": publish})
	assertBrowserReceipts(t, s, configured, publish)
	request := harnessClaim(t, s.runtime.root.flow, "ui-acceptance-claim")
	message := acceptanceBrowser(t, s, token, map[string]any{"phase": "message"})
	api, bearer := acceptanceAPI(t, s)
	q := localRunQuery{Project: "project", Goal: "goal", Run: request.RunID, Limit: 100}
	assertBrowserPause(t, api, bearer, message["pause"])
	result := fakeResult(request)
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	if _, err = s.runtime.root.flow.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	before := localResult[flow.RunDetail](t, api, bearer, "/api/run/query", q)
	api.Close()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, token, err = StartLocalAPI(ctx, config, cfg)
	if err != nil {
		t.Fatal(err)
	}
	acceptanceBrowser(t, s, token, map[string]any{"phase": "reconnect"})
	api, bearer = acceptanceAPI(t, s)
	after := localResult[flow.RunDetail](t, api, bearer, "/api/run/query", q)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("restart/UI queries rewrote existing Run evidence")
	}
	assertBrowserReceipts(t, s, configured, publish)
	claim, err := s.runtime.root.flow.Claim(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "after-restart"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_paused" {
		t.Fatalf("restart bypassed pause: %+v %v", claim, err)
	}
	t.Log("native UI -> real loopback API -> durable Flow receipts; restart preserves pause, scope, unknown effect and Run evidence")
}

func assertBrowserPause(t *testing.T, api *LocalAPI, bearer string, raw json.RawMessage) {
	t.Helper()
	pause := decodeAcceptance[struct {
		Command flow.SetExecutionPausedCommand
		Receipt flow.ExecutionControlReceipt
	}](t, raw)
	gotPause := localResult[flow.ExecutionControlReceipt](t, api, bearer, "/api/flow/control", pause.Command)
	if !reflect.DeepEqual(pause.Receipt, gotPause) || !gotPause.Paused {
		t.Fatal("UI pause receipt differs from durable owner replay")
	}
}

func acceptanceAPI(t *testing.T, s *LocalAPIServer) (*LocalAPI, string) {
	t.Helper()
	api, bearer, err := s.runtime.newLocalAPI(s.handler.config, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	return api, bearer
}

func acceptanceBrowser(t *testing.T, s *LocalAPIServer, token string, input map[string]any) map[string]json.RawMessage {
	t.Helper()
	input["origin"], input["token"] = s.Origin, token
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "test-backend-browser.mjs"))
	cmd.Stdin = bytes.NewReader(raw)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err != nil {
		t.Fatalf("native browser phase %s: %v\n%s", input["phase"], err, stderr.String())
	}
	var out map[string]json.RawMessage
	if err = json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatal("browser did not return receipt JSON", err)
	}
	return out
}

func decodeAcceptance[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func assertBrowserReceipts(t *testing.T, s *LocalAPIServer, records map[string]json.RawMessage, publish flow.PublishCommand) {
	t.Helper()
	api, token := acceptanceAPI(t, s)
	defer api.Close()
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", publish)
	list := localResult[flow.TaskListProjection](t, api, token, "/api/flow/tasks/query", localQuery{Project: "project"})
	bundle, err := s.runtime.root.flow.QueryBundle(context.Background(), publish.Project, publish.Bundle.ID, 0)
	if err != nil || len(list.Goals) != 1 || !reflect.DeepEqual(list.Goals[0].Bundle, bundle) {
		t.Fatal("UI publish/list does not match owner bundle or duplicated Goal", err)
	}
	policy := assertAcceptanceReplay[flow.UpdateExecutionPolicyCommand, flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", records["policy"])
	currentPolicy := localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy/query", localQuery{Project: "project"})
	if !reflect.DeepEqual(policy, currentPolicy) {
		t.Fatal("current policy differs from the originally saved UI receipt")
	}
	scope := decodeAcceptance[struct {
		Command localExecutionStartCommand
		Receipt flow.ExecutionStartReceipt
	}](t, records["scope"])
	got := localResult[flow.ExecutionStartReceipt](t, api, token, "/api/execution/control/start", scope.Command)
	current := localResult[flow.ExecutionScopeReceipt](t, api, token, "/api/flow/scope/query", localQuery{Project: "project"})
	if !reflect.DeepEqual(scope.Receipt, got) || !reflect.DeepEqual(got.Members, current.Members) {
		t.Fatal("UI scope receipt differs from replay/current scope")
	}
}

func assertAcceptanceReplay[C, R any](t *testing.T, api *LocalAPI, token, route string, raw json.RawMessage) R {
	t.Helper()
	record := decodeAcceptance[struct {
		Payload C
		Receipt R
	}](t, raw)
	got := localResult[R](t, api, token, route, record.Payload)
	if !reflect.DeepEqual(record.Receipt, got) {
		t.Fatalf("UI receipt differs from exact owner replay: %s", route)
	}
	return got
}
