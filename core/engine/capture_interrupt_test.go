package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Delegate Git operations to the real repository, interrupting the head read
// that follows captureCandidate and precedes the first capture_sync note.
type captureStopGit struct {
	Git
	cancel context.CancelFunc
}

func (g captureStopGit) BranchHead(ctx context.Context, branch string) (string, bool, error) {
	head, ok, err := g.Git.BranchHead(ctx, branch)
	if strings.HasPrefix(branch, "goal/") {
		g.cancel()
		if err != nil {
			return head, ok, err
		}
		return head, ok, ctx.Err()
	}
	return head, ok, err
}

func stopCaptureBeforeSync(t *testing.T, f *fixture, a *attemptState, head string) captureSyncNote {
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.e.deps.Git = captureStopGit{Git: f.git, cancel: cancel}
	a.entry = "capture"
	out := f.e.runAttempt(ctx, a, false)
	if out.err != nil || out.event.Failure != graph.Interrupted {
		t.Fatalf("interrupt outcome: %+v", out)
	}
	captures := runsAt(f.runs("t1"), "capture")
	var value attemptRunResult
	if len(captures) != 1 || captures[0].Status != "interrupted" || json.Unmarshal([]byte(captures[0].Result), &value) != nil || value.CandidateCommit == "" {
		t.Fatalf("missing interrupted candidate result: %+v", captures)
	}
	if readCaptureSync(syncEvents(t, f, captures[0].ID)) != nil {
		t.Fatal("interruption happened after note")
	}
	f.e.deps.Git = f.git
	return captureSyncNote{From: captures[0].BaseCommit, To: head, Candidate: value.CandidateCommit}
}

func TestInterruptedCaptureResultFinishesSync(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"upstream.txt", "t1.txt"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			f, g := syncFixture(t)
			a := seedSubmittedAttempt(t, f)
			head := moveSyncHead(f, path, "upstream\n")
			intent := stopCaptureBeforeSync(t, f, a, head)
			a = restartSync(t, f)
			if a.entry != "capture" || a.capturedHead != intent.Candidate || a.round != 1 {
				t.Fatalf("unfinished capture not adopted: %+v", a)
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Merge conflict")
				if len(runsAt(f.runs("t1"), "gate")) != 0 || len(runsAt(f.runs("t1"), "review")) != 0 {
					t.Fatal("conflicting candidate reached gate or review")
				}
				return writeSubmit("t1.txt", "combined\n"), nil
			})
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				gates := runsAt(f.runs("t1"), "gate")
				if len(gates) != 1 || gates[0].BaseCommit != head || gates[0].Status != "succeeded" {
					t.Fatalf("synced tree not gated before review: %+v", gates)
				}
				requireText(t, req.Items[0].Text, "Diff: "+head+".."+gates[0].CandidateCommit)
				return passReview(), nil
			})
			out := f.e.runAttempt(f.ctx, a, false)
			if out.err != nil || out.event.Commit == "" || len(g.trees) != 0 {
				t.Fatalf("completion: %+v", out)
			}
			checkCaptureRows(t, f, intent, path == "upstream.txt")
			if parents := f.gitCmd("show", "-s", "--format=%P", out.event.Commit); parents != intent.Candidate+" "+head {
				t.Fatalf("candidate was recommitted: %s", parents)
			}
			if err := checkImplementOrder(f.runs("t1")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func (g captureStopGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
