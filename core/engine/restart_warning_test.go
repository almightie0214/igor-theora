package engine

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRestartMissingTreeWarningsHideAbsolutePaths(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"worktree", "owner"} {
		t.Run(cause, func(t *testing.T) {
			f := newGitFixture(t, oneTask(), nil)
			// Only the missing worktree or owner should produce a warning.
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n# Lessons\n")
			_, a := seedRestartAttempt(t, f)
			if cause == "worktree" {
				if err := f.git.RemoveWorktree(f.ctx, a.worktree, a.branch); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(a.worktree + ".owner"); err != nil {
				t.Fatal(err)
			}
			err := f.e.checkRestartTree(f.ctx, a)
			if !errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), a.worktree) {
				t.Fatalf("worktree error lost cause or leaked path: %v", err)
			}
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.task("t1").Status != graph.ReadyStatus || f.task("t1").Attempt != 1 {
				t.Fatal("missing tree did not reset the current attempt")
			}
			checkRestartPathWarning(t, f, cause)
		})
	}
}

func checkRestartPathWarning(t *testing.T, f *fixture, cause string) {
	for _, line := range strings.Split(strings.TrimSpace(f.log.String()), "\n") {
		var warning struct{ Level, Reason string }
		if err := json.Unmarshal([]byte(line), &warning); err != nil {
			t.Fatal(err)
		}
		if warning.Level != "WARN" || warning.Reason == "" {
			continue
		}
		if strings.Contains(warning.Reason, f.dir) || !strings.Contains(warning.Reason, cause) || !strings.Contains(warning.Reason, "missing") {
			t.Fatalf("warning leaked path or lost cause: %s", warning.Reason)
		}
		return
	}
	t.Fatal("missing reset warning")
}
