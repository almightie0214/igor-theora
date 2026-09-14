//go:build theora_fixture && windows

package bridge

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionHeadChangeDynamicBinding(t *testing.T) {
	f := newSessionFixture(t)
	f.startOnly(t)
	first := f.waitGate(t)
	competitor := filepath.Join(t.TempDir(), "competitor")
	developmentGit(t, f.target.GitRepository, "clone", f.target.GitRepository, competitor)
	if err := os.WriteFile(filepath.Join(competitor, "external.txt"), []byte("external target head\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, competitor, "add", "external.txt")
	developmentGit(t, competitor, "commit", "-qm", "external head")
	head := developmentGit(t, competitor, "rev-parse", "HEAD")
	developmentGit(t, competitor, "push", "origin", "HEAD:refs/heads/main")
	f.approve(t, first)
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var gates []sessionGate
		f.api(t, "/api/development/gates", localQuery{Project: "project"}, &gates)
		for _, g := range gates {
			if g.Run == first.Run {
				continue
			}
			if g.Head != head || g.ScopeDigest == first.ScopeDigest {
				t.Fatal("stale dynamic candidate", g)
			}
			t.Log("head_changed generated fresh Prepare/Gate Node binding and read actual target H; old source ref not reused")
			return
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("fresh head-change round did not reach Gate")
}
