//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentPatchOutputRejectionContinues(t *testing.T) {
	rt, b := developmentRuntimeWithReview(t, nil, true)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { servePatchOutputFixture(t, w, r) }))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	repo, _, target := developmentRepository(t)
	bundle := developmentBundle()
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	d := &DevelopmentBinding{Repository: repo, Target: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement, Assignment: "triage"}
	b.Development = d
	q := developmentClaim(t, rt, "bounded-patch", developmentResources(bundle, d.WorktreeRoot, repo, target.Key))
	result := executeDevelopmentFixture(t, rt, q, b)
	if len(result.Artifacts) == 0 {
		diagnosticGeneralRun(t, rt, q.RunID)
	}
	m := developmentManifest(t, rt, q.RunID)
	if _, err := os.Stat(filepath.Join(m.Admission.Execution.Workspace, "root0000")); !os.IsNotExist(err) {
		t.Fatal("oversized request made a directory", err)
	}
	var created, failed int
	if err := rt.database.QueryRow(`SELECT COUNT(*) FROM studio_file_boundaries WHERE run_id=? AND phase='directory_created'`, m.ID).Scan(&created); err != nil || created != 0 {
		t.Fatal("directory effect before rejection", created, err)
	}
	if err := rt.database.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=? AND json_extract(receipt,'$.Status')='failed'`, m.ID).Scan(&failed); err != nil || failed != 1 {
		t.Fatal("expected one durable preflight failure", failed, err)
	}
	t.Log("native consume/next-invocation validation accepted the bounded failure; subsequent patch and implementation submission completed")
}

func servePatchOutputFixture(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	var request struct {
		Input []struct{ Type, Output string }
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error(err)
		return
	}
	results := []string{}
	for _, item := range request.Input {
		if item.Type == "function_call_output" {
			results = append(results, item.Output)
		}
	}
	if len(results) >= 2 {
		fmt.Fprint(w, developmentStream(`{"contract":"implementation_result","summary":"bounded patch failure consumed","reference":"submission"}`, "", ""))
		return
	}
	files := oversizedDevelopmentPatch()
	if len(results) == 1 {
		if !strings.Contains(results[0], "patch directory effect output exceeds native result budget") {
			t.Error("wrong first native result", results[0])
		}
		files = []studio.PatchFile{{Path: "source.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: "base", New: "bounded"}}}}
	}
	raw, _ := json.Marshal(map[string]any{"files": files})
	fmt.Fprint(w, developmentStream("", "workspace_patch", string(raw)))
}

func oversizedDevelopmentPatch() []studio.PatchFile {
	files := make([]studio.PatchFile, 64)
	for i := range files {
		parts := []string{fmt.Sprintf("root%04d", i)}
		for j := 1; j < 128; j++ {
			parts = append(parts, "abcdefgh")
		}
		files[i] = studio.PatchFile{Path: strings.Join(parts, "/") + "/file", Operation: "create", Content: "x"}
	}
	return files
}
