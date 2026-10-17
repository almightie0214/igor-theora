package claude

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestClaudeWorkspaceKeyReload(t *testing.T) {
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "claude-auth.json")
	var auth *codex.Auth
	var client *codex.Client
	var workspace string
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		assertKeyHeaders(t, r, auth)
		if got := r.Header.Get("anthropic-workspace-id"); got != workspace {
			t.Errorf("workspace header = %q; want %q", got, workspace)
		}
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"claude-test","max_input_tokens":200000}]}`)
			return
		}
		w.Write(fixture)
	}))
	defer server.Close()
	for _, next := range []string{"", "wrkspc_first", "wrkspc_second", ""} {
		workspace = next
		data, err := json.Marshal(map[string]string{"provider": "claude", "api_key": "test-api-key-0123456789", "workspace_id": workspace})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if auth == nil {
			auth, err = codex.LoadAuth(path)
		} else {
			err = auth.Reload()
		}
		if err != nil {
			t.Fatal(err)
		}
		calls = 0
		if client == nil {
			opts := Options(auth)
			opts.URL, opts.ModelsURL = server.URL+"/messages", server.URL+"/models"
			client = codex.NewClient(auth, opts)
		}
		resp, err := client.Complete(t.Context(), codex.Request{Model: "claude-test"})
		if err != nil || resp.Status != "completed" {
			t.Fatalf("Complete: %+v %v", resp, err)
		}
		models, err := client.ModelWindows(t.Context())
		if err != nil || models["claude-test"] != 200000 || calls != 2 {
			t.Fatalf("models %v calls %d err %v", models, calls, err)
		}
	}
}
