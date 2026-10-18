package engine

import (
	"github.com/almightie0214/igor-theora/core/agent"

	"os"
	"path/filepath"

	"testing"
)

func seedSubmittedAttempt(t *testing.T, f *fixture) *attemptState {
	_, a := seedRestartAttempt(t, f)
	a.submit = &agent.Submit{Summary: "First implementation", TestsRun: []string{"fixture"}}
	a.stage, a.result = "implement", a.submit
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return a
}
