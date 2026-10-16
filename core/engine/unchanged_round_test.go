package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func unchangedSubmit(dispositions ...agent.Disposition) codex.Response {
	return response(toolCall("submit", map[string]any{
		"summary": "Retain candidate with evidence", "tests_run": []string{}, "dispositions": dispositions,
	}))
}

func TestUnchangedRoundRerunsGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate(childArgs("fail-once", filepath.Join(t.TempDir(), "gate-marker")))
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "implemented\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "scripted transient gate failure")
		if len(req.Items) < 5 {
			t.Error("fix discarded the implementer conversation")
		}
		return unchangedSubmit(), nil
	})
	f.done()
	candidate := checkUnchangedCapture(t, f)
	checkRoundStages(t, f, "prepare1 implement1 capture1 gate1 implement2 capture2 gate2 review2 merge2")
	gates := runsAt(f.runs("t1"), "gate")
	if gates[0].Failure != graph.GateFailed || gates[1].Status != "succeeded" || gates[1].CandidateCommit != candidate {
		t.Fatalf("gate did not retry the same candidate: %+v", gates)
	}
	if f.provider.count("t1/implementer") != 2 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("unexpected implementer or reviewer calls")
	}
}

func TestUnchangedRoundReturnsToReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	findings := []agent.Finding{
		{Severity: "blocking", File: "t1.txt", Summary: "Check behavior", Reason: "Needs evidence"},
		{Severity: "blocking", File: "t1.txt", Summary: "Check scope", Reason: "Needs scope evidence"},
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "implemented\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "Check behavior", "Check scope")
		return unchangedSubmit(
			agent.Disposition{Finding: 1, Action: "rejected", Reason: "Behavior matches the requirement"},
			agent.Disposition{Finding: 2, Action: "rejected", Reason: "Scope matches the requirement"},
		), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit_review", map[string]any{
				"verdict": "changes_requested", "findings": findings, "summary": "Requires evidence", "prior": []agent.PriorFinding{},
			})), nil
		}
		if len(req.Items) != 1 {
			t.Error("review must use a fresh conversation")
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Check scope",
			"1. rejected: Behavior matches the requirement", "2. rejected: Scope matches the requirement",
			"exit 0; stdout 12 bytes; stderr 0 bytes; read_output \"gate-")
		output, err := f.db.ToolOutput(f.ctx, ref(f.task("t1")), summaryOutputID(t, req.Items[0].Text))
		if err != nil {
			t.Error(err)
		}
		requireText(t, output, "gate passed")
		return passReview(1, 2), nil
	})
	f.done()
	candidate := checkUnchangedCapture(t, f)
	checkRoundStages(t, f, "prepare1 implement1 capture1 gate1 review1 implement2 capture2 review2 merge2")
	reviews := runsAt(f.runs("t1"), "review")
	if reviews[0].Failure != graph.ReviewRejected || reviews[1].Status != "succeeded" || reviews[1].CandidateCommit != candidate {
		t.Fatalf("review did not reopen with the same candidate: %+v", reviews)
	}
	if f.provider.count("t1/implementer") != 2 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("unexpected implementer or reviewer calls")
	}
}

func TestFirstRoundWithoutChangesIsEmptyCandidate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return unchangedSubmit(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	task := f.task("t1")
	if task.Attempt != 1 || task.BlockedReason != string(graph.EmptyCandidate) || task.MergedCommit != "" {
		t.Fatalf("wrong first-round failure: %+v", task)
	}
	checkRoundStages(t, f, "prepare1 implement1 capture1 maestro1")
	capture := runsAt(f.runs("t1"), "capture")[0]
	if capture.Status != "failed" || capture.Failure != graph.EmptyCandidate || capture.CandidateCommit != "" {
		t.Fatalf("wrong capture failure: %+v", capture)
	}
	var result struct {
		Unchanged bool `json:"unchanged"`
	}
	if err := json.Unmarshal([]byte(capture.Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.Unchanged || f.head() != f.base || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("empty first round was treated as an existing candidate")
	}
}

func TestUnchangedRoundsRespectLimit(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"gate", "review"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			f.deps.Limits.MaxAttempts = 1
			if stage == "gate" {
				f.setGate(childArgs("fail"))
			} else {
				f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
					if n > 0 {
						return rejectReview(1), nil
					}
					return rejectReview(), nil
				})
			}
			f.e = New(f.deps)
			f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return writeSubmit("t1.txt", "implemented\n"), nil
				}
				if stage == "review" {
					return unchangedSubmit(agent.Disposition{Finding: 1, Action: "rejected", Reason: "Matches the requirement"}), nil
				}
				return unchangedSubmit(), nil
			})
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			want := graph.GateFailed
			if stage == "review" {
				want = graph.ReviewRejected
			}
			if task := f.task("t1"); task.BlockedReason != string(want) || task.Attempt != 1 {
				t.Fatalf("unchanged round did not exhaust at the original stage: %+v", task)
			}
			if len(runsAt(f.runs("t1"), stage)) != 2 || f.provider.count("t1/implementer") != 2 {
				t.Fatal("unchanged round did not consume exactly one round")
			}
			capture := runsAt(f.runs("t1"), "capture")[1]
			if capture.Status != "succeeded" {
				t.Fatalf("unchanged capture failed instead of retrying %s: %+v", stage, capture)
			}
			if f.head() != f.base {
				t.Fatal("exhausted rounds advanced main")
			}
		})
	}
}

func checkUnchangedCapture(t *testing.T, f *fixture) string {
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) != 2 {
		t.Fatalf("want two captures: %+v", captures)
	}
	var first, second struct {
		Candidate string `json:"candidate_commit"`
		Unchanged bool   `json:"unchanged"`
	}
	if err := json.Unmarshal([]byte(captures[0].Result), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(captures[1].Result), &second); err != nil {
		t.Fatal(err)
	}
	if first.Candidate == "" || first.Unchanged || !second.Unchanged || second.Candidate != first.Candidate {
		t.Fatalf("capture did not retain candidate: first=%+v second=%+v", first, second)
	}
	if captures[1].Status != "succeeded" || captures[1].CandidateCommit != first.Candidate || captures[1].Worktree != captures[0].Worktree {
		t.Fatalf("unchanged capture metadata: %+v", captures[1])
	}
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != first.Candidate {
		t.Fatalf("unchanged fix did not finish the original attempt: %+v", task)
	}
	if got := f.commitCount(f.base, f.remoteHead()); got != "1" {
		t.Fatalf("unchanged fix created extra commits: %s", got)
	}
	return first.Candidate
}

func checkRoundStages(t *testing.T, f *fixture, want string) {
	var stages []string
	for _, run := range f.runs("t1") {
		stages = append(stages, fmt.Sprintf("%s%d", run.Stage, run.Round))
		if run.Attempt != 1 {
			t.Errorf("unexpected new attempt: %+v", run)
		}
	}
	if got := strings.Join(stages, " "); got != want {
		t.Fatalf("stage sequence: got %s; want %s", got, want)
	}
}
