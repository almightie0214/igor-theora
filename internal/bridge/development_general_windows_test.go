//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func diagnosticGeneralRun(t *testing.T, rt *bridgeRuntime, run string) {
	t.Helper()
	m := developmentManifest(t, rt, run)
	for _, table := range []string{"studio_tool_calls", "studio_process_calls"} {
		rows, err := rt.database.Query("SELECT receipt FROM "+table+" WHERE run_id=?", m.ID)
		if err != nil {
			t.Log(err)
			continue
		}
		for rows.Next() {
			var raw []byte
			_ = rows.Scan(&raw)
			t.Logf("%s: %s", table, raw)
		}
		rows.Close()
	}
	state, err := rt.root.flow.QueryRuntime(context.Background(), "project", "goal")
	t.Fatalf("general run failed: %+v %v", state, err)
}

func TestDevelopmentGeneralToolsFindingsFixPublication(t *testing.T) {
	testDevelopmentFindingsFix(t, "local", true)
}

func TestDevelopmentNestedParents(t *testing.T) {
	rt, b := developmentRuntimeWithReview(t, nil, true)
	repo, _, target := developmentRepository(t)
	bundle := developmentBundle()
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	d := &DevelopmentBinding{Repository: repo, Target: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement, Assignment: "triage"}
	b.Development, b.Execution.Scratch = d, d.WorktreeRoot
	q := developmentClaim(t, rt, "nested-implement", developmentResources(bundle, d.WorktreeRoot, repo, target.Key))
	b = generalProcessBinding(t, rt, q, b)
	result := executeDevelopmentFixture(t, rt, q, b)
	if len(result.Artifacts) == 0 {
		diagnosticGeneralRun(t, rt, q.RunID)
	}
	m := developmentManifest(t, rt, q.RunID)
	var count int
	if err := rt.database.QueryRow(`SELECT COUNT(*) FROM studio_file_boundaries WHERE run_id=? AND phase='directory_created'`, m.ID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("normal executor directory evidence: %d %v", count, err)
	}
	if _, err := os.Stat(filepath.Join(m.Admission.Execution.Workspace, "nested/parents")); err != nil {
		t.Fatal(err)
	}
	t.Logf("normal Implement owner completed with two retained parent creation boundaries, AgentRun=%s", m.ID)
}

func serveGeneralDevelopment(t *testing.T, w http.ResponseWriter, raw []byte) bool {
	t.Helper()
	var request struct {
		Tools []struct{ Name string }
		Input []struct{ Type, Output string }
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Error(err)
		return false
	}
	coding := false
	for _, tool := range request.Tools {
		if tool.Name == "workspace_patch" {
			coding = true
		}
	}
	if !coding {
		return false
	}
	step := generalDevelopmentStep(t, request.Input)
	fix := strings.Contains(string(raw), "fix_assignment")
	suffix := "implemented"
	old := "base"
	if fix {
		suffix = "fixed"
		old = "implemented"
	}
	created := "nested/parents/" + suffix + ".txt"
	tool := ""
	var args any
	switch step {
	case 0:
		tool = "workspace_patch"
		args = map[string]any{"files": []studio.PatchFile{
			{Path: "source.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: old, New: suffix}, {Old: suffix, New: suffix + "-batch"}}},
			{Path: created, Operation: "create", Content: "temporary"},
		}}
	case 1:
		tool = "process_run"
		exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
		script := "echo process-state>process.txt & echo changed>>" + filepath.FromSlash(created) + " & del " + filepath.FromSlash(created)
		args = map[string]any{"executable": exe, "args": []string{"/d", "/c", script}}
	case 2, 3:
		tool = "workspace_read"
		args = map[string]any{"path": "process.txt", "offset": 0, "limit": 7}
		if step == 3 {
			var result struct {
				Output string `json:"output"`
			}
			_ = json.Unmarshal([]byte(request.Input[len(request.Input)-1].Output), &result)
			last := result.Output
			if last != "process" {
				t.Errorf("explicit range missing: %q", last)
			}
		}
	case 4:
		tool = "workspace_patch"
		args = map[string]any{"files": []studio.PatchFile{{Path: "source.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: suffix + "-batch", New: suffix}}}, {Path: "process.txt", Operation: "delete"}}}
	default:
		contract := "implementation_result"
		if strings.Contains(string(raw), "revised_artifact") {
			contract = "revised_artifact"
		}
		fmt.Fprint(w, developmentStream(fmt.Sprintf(`{"contract":%q,"summary":"batch and process complete","reference":"submission","dispositions":[{"finding":"f","status":"applied","evidence":"verified source and repair record"}]}`, contract), "", ""))
		t.Logf("native scenario %s: 5 Tool calls (2 batch patch, 1 process, 2 explicit range reads), 6 model turns; request bytes=%d; fixture usage=3 input/7 output tokens per turn (not a performance claim)", suffix, len(raw))
		return true
	}
	encoded, _ := json.Marshal(args)
	fmt.Fprint(w, developmentStream("", tool, string(encoded)))
	return true
}

func generalDevelopmentStep(t *testing.T, items []struct{ Type, Output string }) int {
	t.Helper()
	step := 0
	for _, item := range items {
		if item.Type != "function_call_output" {
			continue
		}
		step++
		var result struct{ Status, Output string }
		if err := json.Unmarshal([]byte(item.Output), &result); err != nil {
			t.Error(err)
		}
		if result.Status != "succeeded" {
			t.Errorf("Tool failed: %s", item.Output)
		}
	}
	if step > 5 {
		t.Fatalf("unexpected extra Tool calls: %d", step)
	}
	return step
}

// Use the production session approval wait/binding, with an explicitly local
// fixture operator approving the exact advertised scope through the owner API.
func generalProcessBinding(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) AgentBinding {
	t.Helper()
	b.ProcessTools = true
	b.BindProcess = func(ctx context.Context, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ProcessToolAuthority, error) {
		s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: LocalAPIConfig{Project: "project", Principal: "fixture", AuthorityRevision: "fixture"}, Tasks: []DevelopmentTaskConfig{{Goal: q.Goal, Task: q.Task, GoExecutable: filepath.Join(w.Repository, "go.exe"), Stages: map[flow.DevelopmentStage]AgentBinding{flow.DevelopmentImplement: b}}}}}
		done := make(chan error, 1)
		go func() {
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					done <- ctx.Err()
					return
				case <-ticker.C:
				}
				s.mu.Lock()
				p := s.processes[q.RunID]
				var copy sessionProcess
				if p != nil {
					copy = *p
				}
				s.mu.Unlock()
				if p == nil {
					continue
				}
				err := approveGeneralProcess(ctx, s, copy.Run)
				done <- err
				return
			}
		}()
		result, authority, err := s.bindProcess(ctx, q, w, scope, req)
		if e := <-done; err == nil {
			err = e
		}
		return result, authority, err
	}
	return b
}

func approveGeneralProcess(ctx context.Context, s *developmentSession, run string) error {
	config := s.config.API
	config.Mutations = true
	api, token, err := s.rt.newLocalAPI(config, "http://127.0.0.1:43123")
	if err != nil {
		return err
	}
	defer api.Close()
	api.developmentRoutes(s)
	api.changed = s.signal.wake
	preview, err := api.previewPermission(ctx, s, permissionPreviewRequest{Project: config.Project, Kind: "process", Run: run, Hours: 1})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(permissionApproveRequest{Project: config.Project, Preview: preview.ID, Acknowledged: true})
	if err != nil {
		return err
	}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43123/api/development/permission/approve", bytes.NewReader(raw)).WithContext(ctx)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Origin", "http://127.0.0.1:43123")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	api.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		return fmt.Errorf("process approval HTTP %d: %s", response.Code, response.Body)
	}
	return nil
}
