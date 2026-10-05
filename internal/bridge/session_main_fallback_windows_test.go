//go:build theora_fixture && windows

package bridge

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionSavedBranchMainFallback(t *testing.T) {
	var saved, main string
	f := newSessionFixture(t, func(f *sessionFixture) {
		repo := f.session.Tasks[0].Stages[flow.DevelopmentImplement].Development.GitRepository
		developmentGit(t, repo, "branch", "saved")
		saved = developmentGit(t, repo, "rev-parse", "saved")
		occupied := filepath.Join(t.TempDir(), "occupied")
		developmentGit(t, repo, "worktree", "add", occupied, "saved")
		if err := os.WriteFile(filepath.Join(repo, "main-only.txt"), []byte("main basis\n"), 0600); err != nil {
			t.Fatal(err)
		}
		developmentGit(t, repo, "add", "main-only.txt")
		developmentGit(t, repo, "commit", "-qm", "main advance")
		main = developmentGit(t, repo, "rev-parse", "main")
		var err error
		f.target, err = studio.PinIntegrationGitTarget(t.Context(), f.target.RepositoryRefKey, repo, "refs/heads/saved")
		if err != nil {
			t.Fatal(err)
		}
		for i := range f.session.Tasks {
			for stage, b := range f.session.Tasks[i].Stages {
				d := *b.Development
				d.IntegrationGitTarget = f.target
				b.Development = &d
				f.session.Tasks[i].Stages[stage] = b
			}
		}
	})
	f.startOnly(t)
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks["A"] == flow.TaskSucceeded {
			assertSessionMainFallback(t, f, saved, main)
			return
		}
		if observation := f.server.development.observe(); observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(40 * time.Millisecond)
	}
	state, _ := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	t.Fatal("main fallback did not complete", state.Tasks, state.Units, f.server.development.observe())
}

func assertSessionMainFallback(t *testing.T, f *sessionFixture, saved, main string) {
	t.Helper()
	var outcomes, gates, reviews, intents int
	db := f.server.runtime.database
	for _, check := range []struct {
		sql   string
		count *int
	}{
		{`SELECT count(*) FROM flow_execution_records WHERE json_extract(result,'$.Outcome')='main_fallback'`, &outcomes},
		{`SELECT count(*) FROM flow_execution_records WHERE json_extract(result,'$.Outcome')='gate_passed'`, &gates},
		{`SELECT count(*) FROM flow_execution_records WHERE json_extract(result,'$.Outcome')='pass'`, &reviews},
		{`SELECT count(*) FROM flow_integration_intents`, &intents},
	} {
		if err := db.QueryRow(check.sql).Scan(check.count); err != nil {
			t.Fatal(err)
		}
	}
	if outcomes != 1 || gates != 2 || reviews != 2 || intents != 1 {
		t.Fatal("old verdict reused or fallback repeated", outcomes, gates, reviews, intents)
	}
	repo := f.target.GitRepository
	if got := developmentGit(t, repo, "rev-parse", "saved"); got != saved {
		t.Fatal("saved branch moved", got)
	}
	if got := developmentGit(t, repo, "rev-parse", "main"); got == main {
		t.Fatal("main not published")
	}
	if got := developmentGit(t, repo, "symbolic-ref", "HEAD"); got != "refs/heads/main" {
		t.Fatal(got)
	}
	if got := developmentGit(t, repo, "status", "--porcelain", "--untracked-files=no"); got != "" {
		t.Fatal(got)
	}
	if f.server.development.config.Tasks[0].Stages[flow.DevelopmentPublish].Development.IntegrationGitTarget != f.target {
		t.Fatal("Project target mutated")
	}
	t.Log("saved branch preserved; main completed through two exact Gate/Review attempts and one publication intent")
}
