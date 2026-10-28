package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func TestAssetAccess(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir(), AssetRoot: filepath.Join(t.TempDir(), "owner"), AssetHome: t.TempDir()}
	files := map[string][]byte{"script.txt": []byte("candidate\n"), "tool.json": []byte(`{"name":"check","description":"candidate tool"}`)}
	digest := assetDigest(files)
	if _, err := writeAsset(s.AssetRoot, "tools/check", digest, files, nil); err != nil {
		t.Fatal(err)
	}
	putSkillText(t, filepath.Join(s.AssetHome, "tools", "shared", "main.txt"), "shared\n")
	putSkillText(t, filepath.Join(s.AssetHome, "tools", "shared", "tool.json"), `{"name":"shared","description":"public tool"}`)
	putSkillText(t, filepath.Join(filepath.Dir(s.AssetRoot), "other", "secret"), "private")
	for _, tc := range []struct{ tool, path, want string }{
		{"list_dir", "{assets}/tools/check", digest + "/"},
		{"read_file", "{assets}/tools/check/" + digest + "/script.txt", "1: candidate"},
		{"read_file", "{tools}/check/script.txt", "1: candidate"},
		{"list_dir", "{tools}", "check/ — candidate tool — candidate:" + digest + "\nshared/ — public tool — home"},
		{"read_file", "{tools}/shared/main.txt", "1: shared"},
	} {
		out, denied := invokeTool(t, s, tc.tool, map[string]any{"path": tc.path})
		if denied || !strings.Contains(out, tc.want) {
			t.Fatalf("%s %s: %q", tc.tool, tc.path, out)
		}
	}
	checkAssetCommands(t, s, digest)
	checkAssetDenials(t, s, digest)
	checkAssetVersions(t, s, digest)
	checkAssetSavedNow(t)
	checkAssetStagePaths(t)
}

func checkAssetSavedNow(t *testing.T) {
	save := call("save_tool", `{"name":"fresh","description":"test","files":[{"path":"src.txt","content":"fresh content"},{"path":".asset-config.json","content":"saved content"},{"path":".asset-dir/inner","content":"nested content"}]}`)
	read := call("read_file", `{"path":"{tools}/fresh/src.txt"}`)
	s, p := skillRunSpec(t, "implementer", response(save), response(read), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	s.Sink = func(string, json.RawMessage) error { return nil }
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if out := skillOutput(t, p.requests[2].Items, "read_file"); !strings.Contains(out, "fresh content") {
		t.Fatalf("saved candidate not immediately readable: %q", out)
	}
	entries, err := os.ReadDir(filepath.Join(s.AssetRoot, "tools", "fresh"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("candidate: %v %v", entries, err)
	}
	digest := entries[0].Name()
	putSkillText(t, filepath.Join(s.AssetHome, "tools", "shared", ".asset-config.json"), "home content")
	for _, tc := range []struct{ tool, path, want string }{
		{"read_file", "{assets}/tools/fresh/" + digest + "/.asset-config.json", "saved content"},
		{"read_file", "{tools}/fresh/.asset-config.json", "saved content"},
		{"read_file", "{tools}/fresh/.asset-dir/inner", "nested content"},
		{"list_dir", "{tools}/fresh", ".asset-config.json"},
		{"list_dir", "{assets}/tools/fresh/" + digest, ".asset-dir/"},
		{"read_file", "{tools}/shared/.asset-config.json", "home content"},
		{"list_dir", "{tools}/shared", ".asset-config.json"},
	} {
		out, denied := invokeTool(t, s, tc.tool, map[string]any{"path": tc.path})
		if denied || !strings.Contains(out, tc.want) {
			t.Fatalf("%s %s: %q", tc.tool, tc.path, out)
		}
	}
	var got []string
	s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		got = append([]string(nil), argv...)
		return gate.CommandResult{}, nil
	}}
	out, denied := invokeTool(t, s, "run", map[string]any{"argv": []string{"node", "{tools}/fresh/.asset-config.json", "{tools}/shared/.asset-config.json"}})
	want := []string{"node", filepath.Join(s.AssetRoot, "tools", "fresh", digest, ".asset-config.json"), filepath.Join(s.AssetHome, "tools", "shared", ".asset-config.json")}
	if denied || !strings.Contains(out, "[exit 0]") || !reflect.DeepEqual(got, want) {
		t.Fatalf("argv=%q want=%q output=%q", got, want, out)
	}
}

func checkAssetStagePaths(t *testing.T) {
	s := Spec{Role: "implementer", Worktree: t.TempDir(), AssetRoot: t.TempDir(), AssetHome: t.TempDir()}
	for _, parent := range []string{"tools/check", "skills/implementer/draft"} {
		putSkillText(t, filepath.Join(s.AssetRoot, filepath.FromSlash(parent), ".asset-staging", "secret"), "unfinished")
		for _, path := range []string{"{assets}/" + parent + "/.asset-staging", "{assets}/" + parent + "/.ASSET-staging/secret"} {
			for _, tool := range []string{"read_file", "list_dir"} {
				out, denied := invokeTool(t, s, tool, map[string]any{"path": path})
				if !denied {
					t.Fatalf("staged %s %s: %q", tool, path, out)
				}
			}
		}
		out, denied := invokeTool(t, s, "list_dir", map[string]any{"path": "{assets}/" + parent})
		if denied || strings.Contains(out, ".asset-staging") {
			t.Fatalf("staged listing %s: %q", parent, out)
		}
	}
}

func checkAssetVersions(t *testing.T, s Spec, first string) {
	files := map[string][]byte{"script.txt": []byte("second\n"), "tool.json": []byte(`{"name":"check","description":"second tool"}`)}
	second := assetDigest(files)
	if _, err := writeAsset(s.AssetRoot, "tools/check", second, files, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, want string }{
		{"{tools}/check/script.txt", "multiple tool candidates"},
		{"{tools}/check/" + first + "/script.txt", "candidate"},
		{"{tools}/check/" + second + "/script.txt", "second"},
	} {
		out, denied := invokeTool(t, s, "read_file", map[string]any{"path": tc.path})
		if denied || !strings.Contains(out, tc.want) {
			t.Fatalf("%s: %q", tc.path, out)
		}
	}
}

func checkAssetCommands(t *testing.T, s Spec, digest string) {
	var got []string
	s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		got = append([]string(nil), argv...)
		return gate.CommandResult{}, nil
	}}
	argv := []string{"node", "{tools}/check/script.txt", "{tools}/shared/main.txt", "--x={tools}/shared/main.txt"}
	out, denied := invokeTool(t, s, "run", map[string]any{"argv": argv})
	want := []string{"node", filepath.Join(s.AssetRoot, "tools", "check", digest, "script.txt"), filepath.Join(s.AssetHome, "tools", "shared", "main.txt"), argv[3]}
	if denied || !strings.Contains(out, "[exit 0]") || !reflect.DeepEqual(got, want) {
		t.Fatalf("argv=%q want=%q output=%q", got, want, out)
	}
	got = nil
	out, _ = invokeTool(t, s, "run", map[string]any{"argv": []string{"git", "commit", "{tools}/check/script.txt"}})
	if !strings.Contains(out, "direct git commit") || got != nil {
		t.Fatalf("git protection: %q %v", out, got)
	}
	for _, path := range []string{"{tools}/absent/x", "{tools}/check/../other", "{tools}/check/no-file"} {
		out, _ = invokeTool(t, s, "run", map[string]any{"argv": []string{"node", path}})
		if !strings.HasPrefix(out, "tool_") || got != nil {
			t.Fatalf("invalid argv %q: %q", path, out)
		}
	}
}

func checkAssetDenials(t *testing.T, s Spec, digest string) {
	for _, path := range []string{"{assets}/../other/secret", "{assets}/tools/check/.asset-part/a", "{assets}/tools/check\\.asset-part/a", "{tools}/check/../../other/secret"} {
		out, denied := invokeTool(t, s, "read_file", map[string]any{"path": path})
		if !denied {
			t.Fatalf("escape %q: %q", path, out)
		}
	}
	for _, path := range []string{"{assets}/tools/check/" + digest + "/script.txt", "{tools}/shared/main.txt"} {
		for _, name := range []string{"write_file", "edit_file", "delete_file"} {
			out, denied := invokeTool(t, s, name, ruleWriteArgs(name, path, "candidate", "changed"))
			if !denied {
				t.Fatalf("%s %q: %q", name, path, out)
			}
		}
	}
	other := s
	other.Role = "reviewer"
	other.AssetRoot = filepath.Join(t.TempDir(), "snapshot")
	out, denied := invokeTool(t, other, "read_file", map[string]any{"path": "{tools}/shared/main.txt"})
	if denied || !strings.Contains(out, "shared") {
		t.Fatalf("reviewer public read: %q", out)
	}
	out, denied = invokeTool(t, other, "read_file", map[string]any{"path": "{assets}/../owner/tools/check/" + digest + "/script.txt"})
	if !denied {
		t.Fatalf("reviewer author access: %q", out)
	}
	for _, name := range []string{"run", "write_file"} {
		out, _ := invokeTool(t, other, name, map[string]any{"path": "{tools}/shared/main.txt", "content": "bad", "argv": []string{"node", "{tools}/shared/main.txt"}})
		if !strings.HasPrefix(out, "unknown tool:") {
			t.Fatalf("reviewer %s: %q", name, out)
		}
	}
	data, err := os.ReadFile(filepath.Join(s.AssetHome, "tools", "shared", "main.txt"))
	if err != nil || string(data) != "shared\n" {
		t.Fatalf("home changed: %q %v", data, err)
	}
}
