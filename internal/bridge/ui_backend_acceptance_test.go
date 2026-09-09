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
	"github.com/almightie0214/igor-theora/internal/studio"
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
	approval := assertBrowserReceipts(t, s, configured, publish)
	request := harnessClaim(t, s.runtime.root.flow, "ui-acceptance-claim")
	manifest := admitDetailFixture(t, s.runtime, request)
	message := acceptanceBrowser(t, s, token, map[string]any{"phase": "message", "run": request.RunID, "agent": manifest.ID})
	api, bearer := acceptanceAPI(t, s)
	q := localRunQuery{Project: "project", Goal: "goal", Run: request.RunID, Agent: manifest.ID, Limit: 100}
	messages := assertBrowserPauseAndMessage(t, api, bearer, message["pause"], q)
	result := fakeResult(request)
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	if _, err = s.runtime.root.flow.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	before := localResult[flow.RunDetail](t, api, bearer, "/api/run/query", q)
	beforeAgent := localResult[studio.RunDetail](t, api, bearer, "/api/run/agent/query", q)
	api.Close()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, token, err = StartLocalAPI(ctx, config, cfg)
	if err != nil {
		t.Fatal(err)
	}
	acceptanceBrowser(t, s, token, map[string]any{"phase": "reconnect", "run": request.RunID, "agent": manifest.ID, "approval": approval.Payload.Command})
	api, bearer = acceptanceAPI(t, s)
	after := localResult[flow.RunDetail](t, api, bearer, "/api/run/query", q)
	afterAgent := localResult[studio.RunDetail](t, api, bearer, "/api/run/agent/query", q)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeAgent, afterAgent) {
		t.Fatal("restart/UI queries rewrote existing Run or manifest evidence")
	}
	if got := localResult[localLaneMessages](t, api, bearer, "/api/run/messages/query", q); !reflect.DeepEqual(messages, got) {
		t.Fatal("restart changed pending message evidence")
	}
	assertBrowserReceipts(t, s, configured, publish)
	claim, err := s.runtime.root.flow.Claim(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "after-restart"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_paused" {
		t.Fatalf("restart bypassed pause: %+v %v", claim, err)
	}
	t.Log("native UI -> real loopback API -> durable Flow/Studio receipts; restart preserves pause, scope, unknown effect, Run manifest and waiting journal")
}

func assertBrowserPauseAndMessage(t *testing.T, api *LocalAPI, bearer string, raw json.RawMessage, q localRunQuery) localLaneMessages {
	t.Helper()
	pause := decodeAcceptance[struct {
		Command flow.SetExecutionPausedCommand
		Receipt flow.ExecutionControlReceipt
	}](t, raw)
	gotPause := localResult[flow.ExecutionControlReceipt](t, api, bearer, "/api/flow/control", pause.Command)
	if !reflect.DeepEqual(pause.Receipt, gotPause) || !gotPause.Paused {
		t.Fatal("UI pause receipt differs from durable owner replay")
	}
	messages := localResult[localLaneMessages](t, api, bearer, "/api/run/messages/query", q)
	if len(messages.Entries) != 1 || messages.Entries[0].State != "waiting" {
		t.Fatal("UI message must be journaled once, not marked delivered")
	}
	m := messages.Entries[0]
	replay := localResult[studio.LaneMessageReceipt](t, api, bearer, "/api/run/messages/submit", localLaneMessage{Project: q.Project, Goal: q.Goal, Run: q.Run, Agent: q.Agent, Command: m.Command, Kind: m.Kind, Body: m.Body})
	if replay != m {
		t.Fatal("message replay changed receipt")
	}
	return messages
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

func assertBrowserReceipts(t *testing.T, s *LocalAPIServer, records map[string]json.RawMessage, publish flow.PublishCommand) studio.ProcessApproval {
	t.Helper()
	api, token := acceptanceAPI(t, s)
	defer api.Close()
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", publish)
	list := localResult[flow.TaskListProjection](t, api, token, "/api/flow/tasks/query", localQuery{Project: "project"})
	bundle, err := s.runtime.root.flow.QueryBundle(context.Background(), publish.Project, publish.Bundle.ID, 0)
	if err != nil || len(list.Goals) != 1 || !reflect.DeepEqual(list.Goals[0].Bundle, bundle) {
		t.Fatal("UI publish/list does not match owner bundle or duplicated Goal", err)
	}
	assertAcceptanceReplay[flow.UpdateExecutionPolicyCommand, flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", records["policy"])
	approval := assertAcceptanceReplay[studio.ApprovalCommand, studio.ProcessApproval](t, api, token, "/api/studio/profile/approve", records["approval"])
	assertAcceptanceReplay[localRotationCommand, studio.RotationSnapshot](t, api, token, "/api/studio/rotation", records["rotation"])
	scope := decodeAcceptance[struct {
		Command localScopeApproval
		Receipt flow.ExecutionScopeReceipt
	}](t, records["scope"])
	got := localResult[flow.ExecutionScopeReceipt](t, api, token, "/api/flow/scope/approve", scope.Command)
	current := localResult[flow.ExecutionScopeReceipt](t, api, token, "/api/flow/scope/query", localQuery{Project: "project"})
	if !reflect.DeepEqual(scope.Receipt, got) || !reflect.DeepEqual(got, current) {
		t.Fatal("UI scope receipt differs from replay/current scope")
	}
	return approval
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
