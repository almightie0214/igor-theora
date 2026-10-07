package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestClaudeOptionsReadsCurrentUserAgent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(path, []byte(`{"provider":"claude","access_token":"access","refresh_token":"refresh","user_agent":"claude-cli/2.1.292 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	auth, err := codex.LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options(auth)
	if got := opts.Headers("")["User-Agent"]; got != "claude-cli/2.1.292 (external, cli)" {
		t.Fatal(got)
	}
	if err := auth.SetUserAgent("claude-cli/3.0.0 (external, cli)"); err != nil {
		t.Fatal(err)
	}
	if got := opts.Headers("")["User-Agent"]; got != "claude-cli/3.0.0 (external, cli)" {
		t.Fatal("stale UA", got)
	}
}
