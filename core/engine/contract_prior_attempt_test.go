package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestPriorAttemptHistory(t *testing.T) {
	t.Parallel()
	t.Run("SalvagePointerReachesNextAttempt", parallelFixtureBubble(checkPriorAttemptSalvagePointer))
	t.Run("ProviderHistoryCarriesSalvagePath", parallelFixtureBubble(checkPriorAttemptProviderHistory))
	t.Run("MissingAndUnreadablePatchWarnsAndProceeds", checkPriorAttemptUnavailablePatch)
	t.Run("HistoryBeforeStopsAtBoundary", parallelFixtureBubble(checkPriorAttemptHistoryBefore))
}

func writeEngineSalvagePatch(t *testing.T, dir, name string, count int) (string, []agent.PatchFile, string) {
	t.Helper()
	salvageDir := filepath.Join(dir, ".theora", "salvage")
	if err := os.MkdirAll(salvageDir, 0700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	var files []agent.PatchFile
	payload := strings.Repeat("engine_diff_body_", 25)
	for i := 1; i <= count; i++ {
		p := fmt.Sprintf("pkg/file_%02d.go", i)
		added, deleted := 10, 2
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,3 +1,11 @@\n ctx\n", p, p, p, p)
		for d := 0; d < deleted; d++ {
			fmt.Fprintf(&b, "-old_%02d_%d_%s\n", i, d, payload)
		}
		for a := 0; a < added; a++ {
			fmt.Fprintf(&b, "+new_%02d_%d_%s\n", i, a, payload)
		}
		files = append(files, agent.PatchFile{Path: p, Added: added, Deleted: deleted})
	}
	patchPath := filepath.Join(salvageDir, name)
	if err := os.WriteFile(patchPath, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return patchPath, files, "new_01_0_" + payload
}

func seedPriorRun(t *testing.T, f *fixture, attempt int, stage string, failure graph.Failure, result map[string]any) int64 {
	t.Helper()
	id, err := f.db.StartRun(f.ctx, store.Run{
		GoalID: f.goalID, TaskID: "T-1", Attempt: attempt, Round: 1, Stage: stage, StartedAt: f.clock.Now(),
	})
	designOK(t, err)
	status := "succeeded"
	if failure != "" {
		status = "failed"
	}
	data, err := json.Marshal(result)
	designOK(t, err)
	designOK(t, f.db.FinishRun(f.ctx, id, status, failure, string(data), f.clock.Now()))
	return id
}

func checkPriorAttemptSalvagePointer(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	patchPath, wantFiles, sentinel := writeEngineSalvagePatch(t, f.dir, "G-1--T-1--a1.patch", 40)
	seedPriorRun(t, f, 1, "implement", "", map[string]any{"summary": "attempt 1 work"})
	seedPriorRun(t, f, 1, "gate", graph.GateFailed, map[string]any{
		"output":        "gate summary line",
		"salvage_patch": patchPath,
	})

	// Check engine history boundary directly and confirm zero extra Git calls.
	gitState := f.git.(*fakeGit).state
	gitState.mu.Lock()
	gitCallsBefore := len(gitState.calls)
	gitState.mu.Unlock()

	a := f.e.newAttempt(f.task("T-1"), nil)
	designOK(t, f.e.history(f.ctx, a))

	gitState.mu.Lock()
	gitCallsAfter := len(gitState.calls)
	gitState.mu.Unlock()
	if gitCallsAfter != gitCallsBefore {
		t.Fatalf("history triggered %d extra Git calls", gitCallsAfter-gitCallsBefore)
	}
	if a.packet.Previous == nil {
		t.Fatal("history did not populate Previous")
	}
	if a.packet.Previous.SalvagePath != patchPath {
		t.Fatalf("SalvagePath = %q; want %q", a.packet.Previous.SalvagePath, patchPath)
	}
	if !reflect.DeepEqual(a.packet.Previous.SalvageFiles, wantFiles) {
		t.Fatalf("SalvageFiles = %+v; want %+v", a.packet.Previous.SalvageFiles, wantFiles)
	}

	// Verify the real attempt provider request receives the pointer & file list (not raw diff)
	// and can inspect the salvage patch via read_file.
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			text := requestText(req)
			requireText(t, text,
				"# Previous attempt",
				"Failure: gate_failed",
				"Summary: attempt 1 work",
				"Path: "+patchPath,
				"Changed files (40):",
				"- pkg/file_01.go (+10 -2)",
				"- pkg/file_40.go (+10 -2)",
				"`read_file`",
				"gate summary line",
			)
			if strings.Contains(text, sentinel) || strings.Contains(text, "diff --git") {
				t.Fatalf("implementer packet leaked salvage diff body")
			}
			return response(toolCall("read_file", map[string]any{"path": patchPath, "offset": 1, "limit": 5})), nil
		}
		out := req.Items[len(req.Items)-1].Output
		requireText(t, out, "diff --git a/pkg/file_01.go b/pkg/file_01.go")
		return writeSubmit("t1.txt", "completed\n"), nil
	})
	f.done()
	if f.provider.count("T-1/implementer") != 2 {
		t.Fatalf("implementer calls = %d; want 2", f.provider.count("T-1/implementer"))
	}
}

func checkPriorAttemptProviderHistory(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	patchPath, wantFiles, _ := writeEngineSalvagePatch(t, f.dir, "G-1--T-1--a1-provider.patch", 2)
	seedPriorRun(t, f, 1, "implement", graph.ProviderUnavailable, map[string]any{
		"salvage_patch": patchPath,
	})

	a := f.e.newAttempt(f.task("T-1"), nil)
	designOK(t, f.e.history(f.ctx, a))
	if a.packet.Previous == nil {
		t.Fatal("provider history missing Previous")
	}
	if a.packet.Previous.Failure != string(graph.ProviderUnavailable) {
		t.Fatalf("Failure = %q; want %q", a.packet.Previous.Failure, graph.ProviderUnavailable)
	}
	if a.packet.Previous.SalvagePath != patchPath {
		t.Fatalf("SalvagePath = %q; want %q", a.packet.Previous.SalvagePath, patchPath)
	}
	if !reflect.DeepEqual(a.packet.Previous.SalvageFiles, wantFiles) {
		t.Fatalf("SalvageFiles = %+v; want %+v", a.packet.Previous.SalvageFiles, wantFiles)
	}
}

func checkPriorAttemptUnavailablePatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		failure  graph.Failure
		makePath func(*fixture) string
	}{
		{"missing/gate", graph.GateFailed, func(f *fixture) string { return filepath.Join(f.dir, ".theora", "salvage", "missing.patch") }},
		{"dir/gate", graph.GateFailed, func(f *fixture) string { return f.dir }},
		{"missing/provider", graph.ProviderUnavailable, func(f *fixture) string { return filepath.Join(f.dir, ".theora", "salvage", "missing-provider.patch") }},
		{"dir/provider", graph.ProviderRejected, func(f *fixture) string { return f.dir }},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			// Seed an earlier valid patch first to ensure a later unavailable patch supersedes it cleanly.
			validPath, _, _ := writeEngineSalvagePatch(t, f.dir, "G-1--T-1--a1-old.patch", 1)
			seedPriorRun(t, f, 1, "gate", graph.GateFailed, map[string]any{"salvage_patch": validPath})

			badPath := tc.makePath(f)
			seedPriorRun(t, f, 2, "implement", tc.failure, map[string]any{"salvage_patch": badPath})

			a := f.e.newAttempt(f.task("T-1"), nil)
			designOK(t, f.e.history(f.ctx, a))
			if a.packet.Previous == nil {
				t.Fatal("missing Previous on unavailable salvage patch")
			}
			if a.packet.Previous.SalvagePath != "" || len(a.packet.Previous.SalvageFiles) != 0 {
				t.Fatalf("unavailable patch left path=%q files=%+v", a.packet.Previous.SalvagePath, a.packet.Previous.SalvageFiles)
			}
			requireText(t, f.log.String(), "previous salvage patch unavailable")
			packet := agent.BuildPacket(a.packet)
			requireText(t, packet, "Salvage patch: (none)")
			if strings.Contains(packet, validPath) || strings.Contains(packet, badPath) {
				t.Fatalf("packet included unavailable or stale salvage path:\n%s", packet)
			}
		}))
	}
}

func checkPriorAttemptHistoryBefore(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	firstPath, wantFiles, _ := writeEngineSalvagePatch(t, f.dir, "G-1--T-1--a1.patch", 2)
	secondPath, _, _ := writeEngineSalvagePatch(t, f.dir, "G-1--T-1--a2.patch", 3)
	seedPriorRun(t, f, 1, "gate", graph.GateFailed, map[string]any{"salvage_patch": firstPath})
	boundary := seedPriorRun(t, f, 2, "prepare", "", map[string]any{})
	seedPriorRun(t, f, 2, "gate", graph.ReviewRejected, map[string]any{"salvage_patch": secondPath})

	a := f.e.newAttempt(f.task("T-1"), nil)
	designOK(t, f.e.historyBefore(f.ctx, a, boundary))
	if a.packet.Previous == nil {
		t.Fatal("historyBefore missing Previous")
	}
	if a.packet.Previous.SalvagePath != firstPath {
		t.Fatalf("SalvagePath = %q; want %q", a.packet.Previous.SalvagePath, firstPath)
	}
	if !reflect.DeepEqual(a.packet.Previous.SalvageFiles, wantFiles) {
		t.Fatalf("SalvageFiles = %+v; want %+v", a.packet.Previous.SalvageFiles, wantFiles)
	}
}
