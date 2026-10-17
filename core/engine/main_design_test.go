package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2EDesignCommittedOnRegistration(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestE2EDesignCommittedOnRegistration") {
		body := variant.name
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			tasks := append(oneTask(), graph.Task{ID: "pending", Title: "Pending", Spec: "Wait", Touches: []string{"pending.txt"}, Status: graph.Pending})
			f := variant.maker()(t, tasks, []graph.Edge{{From: "t1", To: "pending"}})
			f.provider.set("pending/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("ask_user", map[string]any{"question": "Keep Goal open for design updates"})), nil
			})
			updateDesign(t, f, body)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				goal, err := f.db.Goal(f.ctx, "g1")
				if err != nil || goal.DesignPublished != store.DesignHash(body) {
					t.Error(goal, err)
				}
				head := f.publishedHead()
				if body != "" {
					if f.commitSubject(head) != "Design g1" {
						t.Error("design not first")
					}
					requireText(t, req.Items[0].Text, "Design: docs/design/g1.md")
					data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "docs", "design", "g1.md"))
					if err != nil || strings.ReplaceAll(string(data), "\r\n", "\n") != strings.ReplaceAll(body, "\r\n", "\n") {
						t.Error(string(data), err)
					}
					// Keep this Goal open to test subsequent A → B → A updates.
					updateDesign(t, f, "Design B\n")
				} else if strings.Contains(f.subjectLog(head), "Design g1") {
					t.Error("empty design committed")
				}
				return writeSubmit("t1.txt", "implemented\n"), nil
			})
			// Finish t1 without another scheduler tick. The Goal remains open;
			// its accepted update is pending when the next tick collects t1.
			f.tick()
			f.waitJobs()
			f.tick()
			if f.task("t1").Status != graph.Done {
				t.Fatal("first Task did not finish", f.task("t1"))
			}
			if body == "" {
				return
			}
			f.tick()
			if strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Design B" {
				t.Fatal("late update missing")
			}
			updateDesign(t, f, body)
			f.tick()
			if strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Design A" {
				t.Fatal("A to B to A was not written")
			}
			hash, err := f.git.LatestDesignHash(f.ctx, "g1", f.remoteHead())
			if err != nil || hash != store.DesignHash(body) {
				t.Fatal(hash, err)
			}
			head := f.remoteHead()
			f.tick()
			if f.remoteHead() != head {
				t.Fatal("unchanged design repeated")
			}
			updateDesign(t, f, "")
			f.tick()
			goal, err := f.db.Goal(f.ctx, "g1")
			if err != nil || goal.DesignPublished != "" || f.remoteHead() != head {
				t.Fatal(goal, err)
			}
		})
	}
}

func TestE2EDesignUpdatePublishedAfterGoalDone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Design A\n")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Design: docs/design/g1.md")
		updateDesign(t, f, "Design B\n")
		return writeSubmit("t1.txt", "implemented\n"), nil
	})
	f.tick()
	f.waitJobs()
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.Design != "Design B\n" || goal.DesignPublished != store.DesignHash("Design A\n") {
		t.Fatal("late update not pending", goal, err)
	}
	if f.task("t1").Status != graph.Running || strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Design A" {
		t.Fatal("Task collected or design published too early")
	}
	published := false
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		tasks, err := f.db.Tasks(ctx, "g1")
		if err != nil || len(tasks) != 1 || graph.GoalStatus(tasks) != "done" {
			t.Error("design push must follow completion of the whole Goal", tasks, err)
		}
		if f.commitSubject(commit) != "Design g1" {
			t.Error("late update did not create a design commit")
		}
		published = true
		return f.git.PushCommit(ctx, remote, commit, branch)
	}}
	// Tick collects the last Task's done outcome before syncing Goal designs.
	f.tick()
	goal, err = f.db.Goal(f.ctx, "g1")
	if err != nil || !published || goal.DesignPublished != store.DesignHash("Design B\n") {
		t.Fatal("completed Goal's design was not recorded", goal, err, published)
	}
	if f.task("t1").Status != graph.Done || strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Design B" {
		t.Fatal("completed Goal's design missing from main")
	}
	if f.publishedHead() != f.remoteHead() {
		t.Fatal("design not pushed to remote main")
	}
}

func TestGoalFixRestartAfterTaskVerdict(t *testing.T) {
	t.Parallel()
	for _, verdict := range []string{"changes_requested", "pass"} {
		t.Run(verdict, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "goal-review", Touches: []string{"t1.txt"}}}, nil)
			f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, requestText(req), "# Findings", "Check behavior")
				return goalFixedSubmit("first correction\n", true), nil
			})
			f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				text := requestText(req)
				if n == 0 {
					requireText(t, text, "# Prior findings", "Check behavior")
					if verdict == "pass" {
						return passReview(1), nil
					}
					return response(toolCall("submit_review", map[string]any{
						"verdict":  "changes_requested",
						"summary":  "New Task issue",
						"prior":    []map[string]any{{"finding": 1, "resolved": true, "reason": "Goal issue fixed"}},
						"findings": []agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "New Task issue", Reason: "Different correction needed"}},
					})), nil
				}
				if strings.Contains(text, "Check behavior") {
					t.Error("reopened review received superseded Goal findings", text)
				}
				if verdict == "changes_requested" {
					requireText(t, text, "# Prior findings", "New Task issue", "Different correction needed")
					return passReview(1), nil
				}
				if strings.Contains(text, "# Prior findings") {
					t.Error("empty Task verdict replaced by Goal findings", text)
				}
				return passReview(), nil
			})
			seedTaskVerdict(t, f, verdict)
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			a := f.e.continued[taskKey{"g1", "goal-review"}]
			if a == nil || a.round != 1 || a.entry != "review" {
				t.Fatalf("Task verdict boundary not restored: %+v logs=%s", a, f.log.String())
			}
			if a.reviewPrior != nil {
				t.Fatal("completed Task verdict continued superseded review packet")
			}
			if verdict == "changes_requested" && (len(a.findings) != 1 || a.findings[0].Summary != "New Task issue") {
				t.Fatalf("Task findings overwritten: %+v", a.findings)
			}
			if verdict == "pass" && len(a.findings) != 0 {
				t.Fatalf("empty Task findings overwritten: %+v", a.findings)
			}
			f.done()
			reviews := runsAt(f.runs("goal-review"), "review")
			if len(reviews) != 2 || reviews[1].Status != "succeeded" || f.task("goal-review").Attempt != 1 {
				t.Fatal("reopened review did not complete the same attempt", reviews, f.task("goal-review"))
			}
			if continuedID(reviews[1]) != 0 {
				t.Fatal("completed verdict was recorded as interrupted continuation", reviews[1])
			}
		})
	}
}

func seedGoalReviewFindings(t *testing.T, f *fixture) {
	f.transition("goal-review", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	id, _, err := f.db.StartGoalReviewRun(f.ctx, "g1", "goal-review", "", f.clock.Now())
	if err != nil || id == 0 {
		t.Fatal("Goal review not started", id, err)
	}
	data, err := json.Marshal(goalReviewResult{Needs: "fix", Findings: []agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "Check behavior", Reason: "Needs evidence"}}, AddedTask: "goal-review"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", string(data), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

// Stop at the real FinishRun boundary, before rounds can increment the round
// or merge. The first Task review has replaced the original Goal findings.
func seedTaskVerdict(t *testing.T, f *fixture, verdict string) {
	seedGoalReviewFindings(t, f)
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) }); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "review", func() error { return f.e.review(f.ctx, a) })
	if verdict == "changes_requested" {
		if failure(err) != graph.ReviewRejected {
			t.Fatal("expected Task review rejection", err)
		}
		if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
			t.Fatal(err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	reviews := runsAt(f.runs("goal-review"), "review")
	var value agent.Review
	if len(reviews) != 1 || reviews[0].Round != 1 {
		t.Fatal("wrong interruption boundary", reviews)
	}
	if err := json.Unmarshal([]byte(reviews[0].Result), &value); err != nil || value.Verdict != verdict {
		t.Fatal("Task verdict not durably saved", reviews, err)
	}
}

func TestDesignTaskEditsRemainOnMain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Card design\n")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("docs/design/g1.md", "Task edited design\n"), nil
	})
	f.done()
	head := f.task("t1").MergedCommit
	f.tick()
	if f.remoteHead() != head || strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Task edited design" {
		t.Fatal("Task edit reset")
	}
}

func TestDesignAckLostAfterFileEdit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Card design\n")
	pushes := 0
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		pushes++
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		return errors.New("response lost")
	}}
	f.tick()
	if f.task("t1").Status == graph.Running {
		t.Fatal("unacknowledged design admitted")
	}
	// A separately reviewed Task changed the published file before the engine
	// could save the hash. The design subject, not the file, is authoritative.
	f.resetHead(f.remoteHead())
	f.commitNamed(map[string]string{"docs/design/g1.md": "Task edited design\n"}, "Task edited design")
	f.moveMain("HEAD")
	head := f.remoteHead()
	f.e.deps.Git = f.git
	f.clock.advance(time.Minute)
	if _, err := f.e.syncGoalDesigns(f.ctx); err != nil {
		t.Fatal(err)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.DesignPublished != store.DesignHash(goal.Design) || f.remoteHead() != head || pushes != 1 {
		t.Fatal(goal, err, pushes)
	}
	f.done()
	if strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Task edited design" {
		t.Fatal("ack reconciliation rewrote file")
	}
}

func TestE2EDesignPublishFailureIsPerGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Unpublished design\n")
	goal := graph.Goal{ID: "g2", Title: "Other", Spec: "Other", Issue: 9}
	task := graph.Task{GoalID: "g2", ID: "t2", Title: "Other", Spec: "Other", Status: graph.Pending, Touches: []string{"t2.txt"}}
	if err := f.db.AddGoal(f.ctx, goal, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if f.commitSubject(commit) == "Design g1" {
			return errors.New("design denied")
		}
		return f.git.PushCommit(ctx, remote, commit, branch)
	}}
	f.until(func() bool { return goalTask(t, f, "g2", "t2").Status == graph.Done })
	if f.provider.count("t1/implementer") != 0 || f.task("t1").Status == graph.Running || !strings.Contains(f.log.String(), "design publication failed") {
		t.Fatal(f.task("t1"), f.log.String())
	}
	updateDesign(t, f, "")
	f.done()
	if _, err := f.git.FileAt(f.ctx, f.remoteHead(), "docs/design/g1.md"); !errors.Is(err, gitops.ErrFileNotFound) {
		t.Fatal("empty card wrote a file")
	}
}

func TestMaestroReadsRemoteMain(t *testing.T) {
	t.Parallel()
	for _, once := range []bool{false, true} {
		t.Run(map[bool]string{false: "automatic", true: "once"}[once], func(t *testing.T) {
			t.Parallel()
			f := newGitFixture(t, oneTask(), nil)
			updateDesign(t, f, "Remote design\n")
			f.write("docs/design/g1.md", "Local untracked design\n")
			if _, err := f.e.syncGoalDesigns(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.gitCmd("rev-parse", "main") != f.base {
				t.Fatal("local advance was not blocked")
			}
			blockForMaestro(f, "t1")
			f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
				data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "maestro", "docs", "design", "g1.md"))
				if err != nil || strings.ReplaceAll(string(data), "\r\n", "\n") != "Remote design\n" {
					t.Error(string(data), err)
				}
				return response(toolCall("escalate", map[string]any{"reason": "Ask operator", "to": "human"})), nil
			})
			if once {
				err := MaestroOnce(f.ctx, f.deps, Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "t1"}})
				var decision *ErrMaestroResult
				if !errors.As(err, &decision) {
					t.Fatal(err)
				}
			} else {
				f.until(func() bool { return f.provider.count("t1/maestro") == 1 })
				f.waitJobs()
			}
			runs := runsAt(f.runs("t1"), "maestro")
			if len(runs) != 1 || runs[0].BaseCommit != f.gitCmd("rev-parse", "fixture/main") {
				t.Fatal(runs)
			}
		})
	}
}
