package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestConsoleProviderWorkspaceKey(t *testing.T) {
	project, _, c, h := writeConsole(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("x-api-key") != testClaudeKey || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Error("incorrect verification authentication")
		}
		workspace := r.Header.Get("anthropic-workspace-id")
		if workspace != "wrkspc_first" && workspace != "wrkspc_second" {
			t.Errorf("unexpected workspace %q", workspace)
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	c.claudeModels = srv.URL + "/v1/models?limit=1"
	for _, workspace := range []string{"Default", "wrkspc_", "wrkspc_bad id", "wrkspc_bad\r\nheader:value"} {
		body, _ := json.Marshal(map[string]string{"provider": "claude", "key": testClaudeKey, "workspace_id": workspace})
		if r := consolePost(h, "/provider/key", string(body)); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid workspace reached verification")
	}
	for _, workspace := range []string{" wrkspc_first ", "wrkspc_first", "wrkspc_second"} {
		body, _ := json.Marshal(map[string]string{"provider": "claude", "key": testClaudeKey, "workspace_id": workspace})
		if r := consolePost(h, "/provider/key", string(body)); r.Code != 200 || strings.Contains(r.Body.String(), testClaudeKey) {
			t.Fatal(r.Code, r.Body)
		}
	}
	dir := filepath.Join(project, ".theora", "config")
	if got := accountFiles(dir, "claude"); len(got) != 2 {
		t.Fatal("same key/workspace must deduplicate; distinct workspaces must remain separate", got)
	}
	for file, workspace := range map[string]string{"claude-auth.json": "wrkspc_first", "claude-auth-2.json": "wrkspc_second"} {
		auth, err := codex.LoadAuth(filepath.Join(dir, file))
		if err != nil || auth.WorkspaceID != workspace || auth.APIKey != testClaudeKey {
			t.Fatal("stored authentication lost workspace or key", err)
		}
	}
}

func TestConsoleProviderWorkspaceErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		upstream, status int
	}{
		{"missing", `{"error":{"message":"anthropic-workspace-id is required ` + testClaudeKey + `"}}`, "워크스페이스 ID", 400, 400},
		{"invalid", `{"error":{"message":"anthropic-workspace-id header must be a valid workspace ID."}}`, "워크스페이스 ID", 400, 400},
		{"inaccessible", `{"error":{"message":"Workspace ` + testClaudeKey + ` not found."}}`, "접근 권한", 404, 400},
		{"unknown", `{"error":{"message":"` + testClaudeKey + `"}}`, "HTTP 400", 400, 502},
		{"malformed", testClaudeKey, "HTTP 400", 400, 502},
		{"oversized", strings.Repeat(" ", 64<<10) + `{"error":{"message":"anthropic-workspace-id ` + testClaudeKey + `"}}`, "HTTP 400", 400, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _, c, h := writeConsole(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.upstream)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			c.claudeModels = srv.URL
			r := consolePost(h, "/provider/key", `{"provider":"claude","key":"`+testClaudeKey+`"}`)
			if r.Code != tc.status || !strings.Contains(r.Body.String(), tc.want) || strings.Contains(r.Body.String(), testClaudeKey) {
				t.Fatal(r.Code, r.Body)
			}
			if files := accountFiles(filepath.Join(project, ".theora", "config"), "claude"); len(files) != 0 {
				t.Fatal("rejected key saved", files)
			}
		})
	}
}
