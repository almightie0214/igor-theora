package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func syncFixture(t *testing.T) (*fixture, *mergedCheck) {
	f := newGitFixture(t, oneTask(), nil)
	return configureSyncFixture(f)
}

func fakeSyncFixture(t *testing.T) (*fixture, *mergedCheck) {
	return configureSyncFixture(newFixture(t, oneTask(), nil))
}

func configureSyncFixture(f *fixture) (*fixture, *mergedCheck) {
	f.setGate([]string{"go", "test", "./..."})
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
	f.e.deps.Gate = g
	return f, g
}

func moveSyncHead(f *fixture, path, content string) string {
	f.write(path, content)
	f.commit(nil)
	f.moveMain("HEAD")
	return f.head()
}

func syncEvents(t *testing.T, f *fixture, id int64) []store.Event {
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func restartSync(t *testing.T, f *fixture) *attemptState {
	if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	a, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v %+v", err, a)
	}
	return a
}

func syncRequest(t *testing.T, f *fixture, a *attemptState) {
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	items := []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}}
	if spec.Prior != nil {
		items = append([]codex.Item(nil), spec.Prior.Items...)
	}
	if spec.RoundMessage != "" {
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: spec.RoundMessage})
	}
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: items}, f.clock.Now())
}

func seedSyncReviewFix(t *testing.T, f *fixture) *attemptState {
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
	a := seedSubmittedAttempt(t, f)
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) }); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "review", func() error { return f.e.review(f.ctx, a) })
	if failure(err) != graph.ReviewRejected {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	a.round, a.fromReview = 2, true
	a.feedback = agent.BuildRoundMessage(2, "", a.findings)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	syncRequest(t, f, a)
	return a
}

func TestRestartHeadSyncRejectsMovedTree(t *testing.T) {
	t.Parallel()
	f, _ := syncFixture(t)
	first := seedSyncReviewFix(t, f)
	head := moveSyncHead(f, "upstream.txt", "new\n")
	a := restartSync(t, f)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	checkHeadMerge(t, f, a, first.base, head, first.candidate)
	syncRequest(t, f, a)
	if _, err := f.git.Local(f.ctx, a.worktree, "reset", "--hard", first.candidate); err != nil {
		t.Fatal(err)
	}
	if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	if _, err := f.e.restartAttempt(f.ctx, f.task("t1")); err == nil || !strings.Contains(err.Error(), "head sync does not match HEAD") {
		t.Fatal("implement restart accepted a tree missing synced commits", err)
	}
}

func TestRestartSyncsCleanHead(t *testing.T) {
	t.Parallel()
	for _, cause := range []graph.Failure{graph.Interrupted, graph.ProviderUnavailable} {
		t.Run(string(cause), func(t *testing.T) {
			t.Parallel()
			f, g := syncFixture(t)
			first := seedSyncReviewFix(t, f)
			before, old := first.base, first.candidate
			if cause != graph.Interrupted {
				if err := f.e.closeStage(f.ctx, first, &agent.RunError{Failure: string(cause)}, ""); err != nil {
					t.Fatal(err)
				}
			}
			head := moveSyncHead(f, "upstream.txt", "new\n")
			var a *attemptState
			if cause == graph.ProviderUnavailable {
				var err error
				a, err = f.e.providerEntry(f.ctx, f.task("t1"))
				if err != nil || a == nil {
					t.Fatalf("provider entry: %v", err)
				}
			} else {
				a = restartSync(t, f)
			}
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
			merged := checkHeadMerge(t, f, a, before, head, old)
			syncRequest(t, f, a)
			// A second process restores the note even though no result was written.
			a = restartSync(t, f)
			if a.base != head || a.candidate != merged || a.round != 2 {
				t.Fatalf("note lost: %+v", a)
			}
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("submit", map[string]any{"summary": "Keep synced tree", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
			})
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, req.Items[0].Text, "Diff: "+head+".."+merged)
				gates := runsAt(f.runs("t1"), "gate")
				if len(gates) != 2 || gates[1].CandidateCommit != merged || gates[1].Status != "succeeded" {
					t.Fatalf("M not gated: %+v", gates)
				}
				return passReview(1), nil
			})
			checkSyncedCompletion(t, f, g, a, merged)
		})
	}
	t.Run("same", func(t *testing.T) {
		t.Parallel()
		f, _ := syncFixture(t)
		_, first := seedRestartAttempt(t, f)
		a := restartSync(t, f)
		if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
			t.Fatal(err)
		}
		note := readHeadSync(syncEvents(t, f, a.runID))
		if note == nil || note.Outcome != "same" || a.base != first.base || strings.Contains(a.feedback, "diff의 기준") {
			t.Fatalf("same: %+v", note)
		}
	})
	t.Run("before_first_request_twice", checkSyncBeforeRequest)
	t.Run("round_one_fresh_packet", checkRoundOneSyncPacket)
	t.Run("merged_tree_fix_before_request_twice", checkMergedFixSync)
}

func checkSyncBeforeRequest(t *testing.T) {
	t.Parallel()
	f, _ := syncFixture(t)
	seedSyncReviewFix(t, f)
	head := moveSyncHead(f, "upstream.txt", "new\n")
	a := restartSync(t, f)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	merged := a.candidate
	for i := 0; i < 2; i++ {
		a = restartSync(t, f)
		if a.entry != "implement" || a.round != 2 || a.base != head || a.candidate != merged {
			t.Fatalf("requestless sync lost: %+v", a)
		}
		if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestartSyncConflictLeavesWorktree(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"conflict", "dirty", "pending_merge"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f, _ := syncFixture(t)
			_, first := seedRestartAttempt(t, f)
			path := filepath.Join(first.worktree, "base.txt")
			if err := os.WriteFile(path, []byte("candidate\n"), 0600); err != nil {
				t.Fatal(err)
			}
			candidate, err := f.git.Capture(f.ctx, first.worktree, gitops.Message{Summary: "candidate", Task: "g1/t1", Attempt: 1, Round: 1})
			if err != nil {
				t.Fatal(err)
			}
			head := moveSyncHead(f, "base.txt", "upstream\n")
			if state == "dirty" {
				if err := os.WriteFile(path, []byte("editing\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if state == "pending_merge" {
				if _, err := f.git.MergeHead(f.ctx, first.worktree, head); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			status := f.gitCmd("-C", first.worktree, "status", "--porcelain")
			a := restartSync(t, f)
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
			note := readHeadSync(syncEvents(t, f, a.runID))
			after, _ := os.ReadFile(path)
			checkUntouchedSync(t, note, state, a.base, first.base, string(before), string(after))
			if f.gitCmd("-C", a.worktree, "status", "--porcelain") != status || f.gitCmd("-C", a.worktree, "rev-parse", "HEAD") != candidate {
				t.Fatal("git state changed")
			}
			if state == "conflict" {
				checkDelayedConflict(t, f, a)
			}
		})
	}
}
