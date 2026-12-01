package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestDefaultReadDeny(t *testing.T) {
	t.Run("credential files denied", fixtureBubble(func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		f := newFixture(t, oneTask(), nil)
		f.write(".theora/roles/implementer/agent.md", strings.Repeat("Read the assigned file. ", 200))
		f.write(".theora/roles/implementer/tools.md", "Use the provided tools.")
		a := laneAttempt(t, f)
		spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
		spec.Sink = nil
		for _, name := range []string{".theora/secrets", ".ssh", ".aws", ".gnupg", ".codex", ".claude"} {
			path := filepath.Join(home, filepath.FromSlash(name), "sub", "credential")
			designOK(t, os.MkdirAll(filepath.Dir(path), 0700))
			designOK(t, os.WriteFile(path, []byte("confidential marker"), 0600))
			checkCredentialReadDenied(t, f, spec, path)
		}
	}))
}

func checkCredentialReadDenied(t *testing.T, f *fixture, spec agent.Spec, path string) {
	t.Helper()
	step, denied := 0, false
	f.provider.set("T-1/"+spec.Model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return response(toolCall("read_file", map[string]any{"path": path})), nil
		}
		text := laneRequestText(req)
		denied = strings.Contains(text, "tool_denied:") && !strings.Contains(text, "confidential marker")
		return codex.Response{}, context.Canceled
	})
	_, err := agent.Run(f.ctx, spec)
	if !errors.Is(err, context.Canceled) || !denied {
		t.Fatalf("%s: denial observed=%t error=%v", path, denied, err)
	}
}
