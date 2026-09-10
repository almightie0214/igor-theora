package studio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPatchBatchAndObservation(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string]string{"a": "one\ntwo\nthree\n", "remove": "old"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := withWorkspaceObservation(context.Background())
	part, err := observedWorkspaceTool(ctx, root, ToolCall{Tool: "workspace.read", Path: "a", Offset: 4, Limit: 3})
	if err != nil || string(part) != "two" {
		t.Fatalf("partial: %s %v", part, err)
	}
	files := []PatchFile{
		{Path: "a", Operation: "update", Hunks: []PatchHunk{{Old: "one", New: "ONE"}, {Old: "three", New: "THREE"}}},
		{Path: "created", Operation: "create", Content: "new"},
		{Path: "remove", Operation: "delete"},
	}
	raw, err := patchWorkspace(ctx, root, files)
	if err != nil {
		t.Fatalf("batch: %s %v", raw, err)
	}
	var effects []PatchEffect
	if err = json.Unmarshal(raw, &effects); err != nil || len(effects) != 3 {
		t.Fatalf("effects: %s %v", raw, err)
	}
	for _, e := range effects {
		if e.Status != "applied" {
			t.Fatal(e)
		}
	}
	files = []PatchFile{{Path: "a", Operation: "update", Hunks: []PatchHunk{{Old: "ONE", New: "first"}}}}
	if _, err = patchWorkspace(ctx, root, files); err != nil {
		t.Fatal(err)
	}
	assertPatchExplicitReads(t, ctx, root)
}

func assertPatchExplicitReads(t *testing.T, ctx context.Context, root string) {
	t.Helper()
	for i := 0; i < 2; i++ {
		data, err := observedWorkspaceTool(ctx, root, ToolCall{Tool: "workspace.read", Path: "a"})
		if err != nil || string(data) != "first\ntwo\nTHREE\n" {
			t.Fatalf("explicit read: %s %v", data, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := observedWorkspaceTool(ctx, root, ToolCall{Tool: "workspace.read", Path: "a"})
	if err != nil || string(data) != "external" {
		t.Fatalf("stale cache: %s %v", data, err)
	}
}

func TestPatchPreflightAndLinks(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("same same"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "overlap"), []byte("ababa"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, f := range []PatchFile{
		{Path: "a", Operation: "update", Hunks: []PatchHunk{{Old: "same", New: "different"}}},
		{Path: "overlap", Operation: "update", Hunks: []PatchHunk{{Old: "aba", New: "different"}}},
		{Path: "overlap", Operation: "update", Hunks: []PatchHunk{{Old: "ababa", New: "aaaa"}, {Old: "aa", New: "different"}}},
		{Path: "a", Operation: "update", Hunks: []PatchHunk{{Old: "missing", New: "different"}}},
		{Path: "../outside", Operation: "create"},
		{Path: ".git/config", Operation: "create"},
	} {
		_, err := patchWorkspace(context.Background(), root, []PatchFile{{Path: "new", Operation: "create"}, f})
		if err == nil {
			t.Fatalf("accepted: %+v", f)
		}
		if _, err = os.Stat(filepath.Join(root, "new")); !os.IsNotExist(err) {
			t.Fatal("effect before complete preflight")
		}
	}
	unchanged, err := os.ReadFile(filepath.Join(root, "overlap"))
	if err != nil || string(unchanged) != "ababa" {
		t.Fatalf("ambiguous preflight changed source: %q %v", unchanged, err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(root, "hard")); err != nil {
		t.Fatal(err)
	}
	_, err = patchWorkspace(context.Background(), root, []PatchFile{{Path: "hard", Operation: "update", Hunks: []PatchHunk{{Old: "external", New: "internal"}}}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(outside)
	if err != nil || string(data) != "external" {
		t.Fatalf("hardlink target changed: %s %v", data, err)
	}
	t.Run("symlink", func(t *testing.T) {
		if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
			t.Skipf("symlink privilege unavailable: %v", err)
		}
		if _, err := patchWorkspace(context.Background(), root, []PatchFile{{Path: "link", Operation: "delete"}}); err == nil {
			t.Fatal("symlink accepted")
		}
	})
}

func TestPatchPartialEffects(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	plans := []patchPlan{
		{file: PatchFile{Path: "ok", Operation: "create"}, after: []byte("done")},
		{file: PatchFile{Path: "absent/a", Operation: "create"}},
		{file: PatchFile{Path: "later", Operation: "create"}},
	}
	raw, err := applyPatchPlans(context.Background(), root, plans)
	if err == nil {
		t.Fatal("I/O failure missing")
	}
	var effects []PatchEffect
	if err = json.Unmarshal(raw, &effects); err != nil {
		t.Fatal(err)
	}
	if effects[0].Status != "applied" || effects[1].Status != "not_applied" || effects[2].Status != "not_applied" {
		t.Fatalf("effects: %s", raw)
	}
}
