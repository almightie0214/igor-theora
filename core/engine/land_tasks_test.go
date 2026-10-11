package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func twoFileSubmit(context.Context, codex.Request, int) (codex.Response, error) {
	return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "implemented\n"}), toolCall("write_file", map[string]any{"path": "extra.txt", "content": "also changed\n"}), toolCall("submit", map[string]any{"summary": "Implement two files", "tests_run": []string{}})), nil
}

func landOnce(f *fixture) store.Run {
	f.until(func() bool {
		rows := releaseRuns(f)
		return len(rows) > 0 && rows[0].Status != "running"
	})
	return releaseRuns(f)[0]
}

func syncScript(t *testing.T, f *fixture, body string) script {
	return func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			requireText(t, requestText(req), "# Merge conflict", "# Conflict files", "t1.txt")
			dir := filepath.Join(f.dir, ".theora", "worktrees", "g1--sync-1--a1")
			data, err := os.ReadFile(filepath.Join(dir, "t1.txt"))
			if err != nil || len(conflictLines(data)) == 0 {
				t.Errorf("merge markers not present before first request: %s %v", data, err)
			}
		}
		return writeSubmit("t1.txt", body), nil
	}
}

func landRequestText(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteString(item.Output)
		b.WriteString("\n")
	}
	return b.String()
}

func TestE2ELandConflictAddsSyncTask(t *testing.T) {
	// Sequential: The sync Task and its parent checks consume the preceding landing conflict.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	goalHead := f.task("t1").MergedCommit
	main := moveRemoteMain(f, "t1.txt")
	f.provider.set("sync-1/implementer", syncScript(t, f, "implemented\nexternal main change\n"))
	enableRelease(f)
	run := landOnce(f)
	value := releaseValue(t, run)
	task := f.task("sync-1")
	if value.Needs != "sync" || value.AddedTask != "sync-1" || strings.Join(task.Touches, ",") != "t1.txt" {
		t.Fatalf("task %+v land %s", task, run.Result)
	}
	requireText(t, task.Spec, shortID(main), "t1.txt", "external main")
	edges, err := f.db.Edges(f.ctx, "g1")
	if err != nil || len(edges) != 0 {
		t.Fatalf("sync deps %v %v", edges, err)
	}
	f.done()
	commit := f.task("sync-1").MergedCommit
	for _, parent := range []string{goalHead, main} {
		yes, err := f.git.IsAncestor(f.ctx, parent, commit)
		if err != nil || !yes {
			t.Fatalf("missing sync parent %s %v", parent, err)
		}
	}
	parents, err := f.git.CommitParents(f.ctx, commit)
	if err != nil || len(parents) != 2 {
		t.Fatalf("sync candidate not a merge: %v %v", parents, err)
	}
}

func TestSyncReviewReadsBothSidesWithTool(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"implemented\n", "external main change\n"} {
		t.Run(strings.TrimSpace(body), func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			head := f.task("t1").MergedCommit
			main := moveRemoteMain(f, "t1.txt")
			f.provider.set("sync-1/implementer", syncScript(t, f, body))
			f.provider.set("sync-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					requireText(t, req.Items[0].Text, "이 Task는 main 동기화 충돌 해소다", "Goal head: "+head, "main: "+main, "충돌 파일:\nt1.txt", "diff from="+head+" path=", "diff from="+main+" path=")
					if strings.Contains(req.Items[0].Text, "@@") {
						t.Error("packet contains diff body")
					}
					return response(syncDiffCall("head", head, "t1.txt"), syncDiffCall("main", main, "t1.txt")), nil
				}
				unchanged, changed := "main", "head"
				removed := "-implemented"
				if body == "implemented\n" {
					unchanged, changed = "head", "main"
					removed = "-external main change"
				}
				if got := syncDiffOutput(t, req, unchanged); got != "" {
					t.Errorf("selected side diff is not empty: %s", got)
				}
				requireText(t, syncDiffOutput(t, req, changed), "@@", "+"+strings.TrimSpace(body), removed)
				return passReview(), nil
			})
			enableRelease(f)
			landOnce(f)
			f.done()
			if f.provider.count("sync-1/reviewer") != 2 {
				t.Fatal("sync task review did not read both tool results")
			}
		})
	}
}

type oneLandFailure struct{}

func (oneLandFailure) Run(_ context.Context, dir string, _ [][]string, _ gate.Options) (gate.Report, error) {
	if filepath.Base(dir) == "land" {
		return gate.Report{Passed: false, Commands: []gate.CommandResult{{Argv: []string{"go", "test"}, ExitCode: 1, Stderr: []byte("landing gate failure")}}}, nil
	}
	return gate.Report{Passed: true}, nil
}

func TestE2ELandGateFailureAddsFixTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", twoFileSubmit)
	prepareRelease(f)
	f.e.deps.Gate = oneLandFailure{}
	f.provider.set("fix-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(requestText(req), "\n# Findings\n") {
			t.Error("gate failure created findings obligation")
		}
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "fixed gate\n"}), toolCall("submit", map[string]any{"summary": "Fix gate", "tests_run": []string{}, "dispositions": []any{}})), nil
	})
	enableRelease(f)
	run := landOnce(f)
	if releaseValue(t, run).AddedTask != "fix-1" {
		t.Fatal(run.Result)
	}
	requireText(t, f.task("fix-1").Spec, "landing gate failure")
	if got := strings.Join(f.task("fix-1").Touches, ","); got != "extra.txt,t1.txt" {
		t.Fatal(got)
	}
	// Stop further landings while testing the generated Task's first submission.
	f.e.deps.Hosting = nil
	f.until(func() bool { return f.task("fix-1").Status == graph.Done })
	submits := runsAt(f.runs("fix-1"), "implement")
	var submit struct {
		Dispositions []any `json:"dispositions"`
	}
	if len(submits) != 1 || json.Unmarshal([]byte(submits[0].Result), &submit) != nil || len(submit.Dispositions) != 0 || submits[0].Status != "succeeded" {
		t.Fatalf("gate fix submit %+v", submits)
	}
}

func findingSubmit() codex.Response {
	return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "review fixed\n"}), toolCall("submit", map[string]any{"summary": "Fix landing finding", "tests_run": []string{}, "dispositions": []map[string]any{{"finding": 1, "action": "fixed", "reason": "Changed the failing file and tested"}}}))
}

func TestE2ELandReviewFindingsAddFixTask(t *testing.T) {
	// Sequential: The fix retry consumes the first landing's findings and prior attempt history.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", twoFileSubmit)
	prepareRelease(f)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Dispositions:", "Changed the failing file and tested")
		return passReview(1), nil
	})
	// Force attempt 1 to end after validation rejected an empty disposition array.
	f.provider.set("fix-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, requestText(req), "# Findings\n", "1. {", "Check behavior")
		if n == 0 {
			return response(toolCall("submit", map[string]any{"summary": "Missing dispositions", "tests_run": []string{}, "dispositions": []any{}})), nil
		}
		if n == 1 {
			requireText(t, landRequestText(req), "dispositions must cover every finding exactly once")
			return codex.Response{}, codex.ErrContextOverflow
		}
		requireText(t, req.Items[0].Text, "# Previous attempt", "If this round's RoundMessage has no")
		if strings.Contains(requestText(req), "Round 1 of an attempt has no") {
			t.Error("previous attempt contradicts round 1 findings")
		}
		return findingSubmit(), nil
	})
	enableRelease(f)
	run := landOnce(f)
	if releaseValue(t, run).AddedTask != "fix-1" || strings.Join(f.task("fix-1").Touches, ",") != "t1.txt" {
		t.Fatal(run.Result)
	}
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g1"); return err == nil && goal.LandedCommit != "" })
	if f.task("fix-1").Attempt != 2 {
		t.Fatalf("did not retry: %+v", f.task("fix-1"))
	}
	for _, run := range runsAt(f.runs("fix-1"), "implement") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		var records []agent.EventRecord
		for _, event := range events {
			records = append(records, agent.EventRecord{Kind: event.Kind, Payload: event.Payload})
		}
		requests, err := agent.AssembleRequests(records)
		if err != nil || len(requests) == 0 {
			t.Fatalf("first requests: %v %v", requests, err)
		}
		requireText(t, requestText(requests[0]), "# Findings\n", "Check behavior")
	}
}
