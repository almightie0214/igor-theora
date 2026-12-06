package testdir

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// KeptRoots reads srt-win's records independently of the sandbox cleanup code.
func KeptRoots(t *testing.T, dir string) []string {
	t.Helper()
	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		t.Fatal(err)
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	exe := filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime", "vendor", "srt-win", arch, "srt-win.exe")
	out, err := exec.CommandContext(t.Context(), exe, "status").Output()
	if err != nil {
		t.Fatal(err)
	}
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	if err := json.Unmarshal(out, &status); err != nil || status.User.Grants.Roots == nil {
		t.Fatalf("expected srt-win user.persistent_grants.roots: %v", err)
	}
	var roots []string
	for _, root := range status.User.Grants.Roots {
		path := strings.TrimPrefix(root, `\\?\`)
		if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
			roots = append(roots, path)
		}
	}
	return roots
}
