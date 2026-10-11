package release

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type switchHost struct {
	*publicationHost
	t                            *testing.T
	skip, failGate, rejectReview bool
}

func (h *switchHost) Gate(ctx context.Context, r *Run) (gate.Report, string, error) {
	report, output, err := h.publicationHost.Gate(ctx, r)
	report.Passed = !h.failGate
	return report, output, err
}

func (h *switchHost) Review(ctx context.Context, r *Run, packet string) (agent.Review, store.Usage, error) {
	if _, err := os.Stat(r.Worktree); err != nil {
		h.t.Fatalf("review has no candidate land tree: %v", err)
	}
	if head := publicationCommand(h.t, r.Worktree, "rev-parse", "HEAD"); head != r.Candidate {
		h.t.Fatalf("review tree head = %s; want %s", head, r.Candidate)
	}
	if h.skip {
		if !strings.Contains(packet, "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다") {
			h.t.Fatalf("missing disabled gate notice: %s", packet)
		}
	}
	review, usage, err := h.publicationHost.Review(ctx, r, packet)
	if h.rejectReview {
		review.Verdict = "changes_requested"
		review.Findings = []agent.Finding{{Severity: "blocking", File: "task.txt", Line: 1, Summary: "Missing requirement", Reason: "Required behavior absent"}}
	}
	return review, usage, err
}

func landSwitch(t *testing.T, skip, failGate, rejectReview bool) {
	ctx := context.Background()
	rn, hosting, remote, head := newPublication(t)
	rn.SkipGate = skip
	host := &switchHost{publicationHost: rn.Host.(*publicationHost), t: t, skip: skip, failGate: failGate, rejectReview: rejectReview}
	rn.Host = host
	rn.Publish(ctx)
	task, err := rn.Store.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := rn.Release(ctx, Target{Task: task, Head: head}, func(run int64) { id = run }); err != nil {
		t.Fatal(err)
	}
	runs, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, nil)
	if err != nil || len(runs) != 1 || runs[0].ID != id {
		t.Fatalf("land runs = %+v, %v", runs, err)
	}
	run := runs[0]
	var result Result
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	checkSwitchGate(t, host, run, result)
	checkSwitchLanding(t, rn, hosting, remote, head, result, failGate || rejectReview)
	checkSwitchNote(t, rn, id, skip)
}

func checkSwitchGate(t *testing.T, host *switchHost, run store.Run, result Result) {
	wantGate, wantCalls, wantReviews := "pass", 1, 1
	if host.skip {
		wantGate, wantCalls = "skipped", 0
	} else if host.failGate {
		wantGate, wantReviews = "fail", 0
	}
	if run.Status != "succeeded" || result.Gate != wantGate || host.gates != wantCalls || host.reviews != wantReviews {
		t.Fatalf("result=%+v gates=%d reviews=%d run=%+v", result, host.gates, host.reviews, run)
	}
}

func checkSwitchLanding(t *testing.T, rn *Runner, hosting *publicationHosting, remote, head string, result Result, blocked bool) {
	gotHead := publicationCommand(t, remote, "rev-parse", "main")
	goal, err := rn.Store.Goal(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	if blocked {
		if result.Needs != "fix" || result.MergedCommit != "" || goal.LandedCommit != "" || gotHead == head || hosting.ready != 0 {
			t.Fatalf("blocked land pushed: result=%+v goal=%+v remote=%s", result, goal, gotHead)
		}
		return
	}
	checkSwitchPushed(t, hosting, head, gotHead, goal, result)
}

func checkSwitchPushed(t *testing.T, hosting *publicationHosting, head, gotHead string, goal graph.Goal, result Result) {
	if result.MergedCommit != head || goal.LandedCommit != head || gotHead != head || hosting.ready != 1 || result.Verdict == nil || *result.Verdict != "pass" {
		t.Fatalf("land did not review and push: result=%+v goal=%+v remote=%s", result, goal, gotHead)
	}
}

func checkSwitchNote(t *testing.T, rn *Runner, id int64, skip bool) {
	events, err := rn.Store.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	gateNotes := 0
	for _, event := range events {
		if event.Kind == "note" && strings.Contains(event.Payload, `"land_step":"gate"`) {
			gateNotes++
			want := `{"land_step":"gate"}`
			if skip {
				want = `{"land_step":"gate","skipped":true}`
			}
			if event.Payload != want {
				t.Fatalf("gate note = %s; want %s", event.Payload, want)
			}
		}
	}
	if gateNotes != 1 {
		t.Fatalf("gate notes = %d", gateNotes)
	}
}

func TestLandSkipsGateWhenDisabled(t *testing.T) {
	t.Parallel()
	landSwitch(t, true, false, false)
}

func TestLandRunsGateByDefault(t *testing.T) {
	t.Parallel()
	landSwitch(t, false, false, false)
}

func TestLandDisabledGateStillBlocksReviewFindings(t *testing.T) {
	t.Parallel()
	landSwitch(t, true, false, true)
}

func TestLandEnabledGateFailureBlocksReviewAndPush(t *testing.T) {
	t.Parallel()
	landSwitch(t, false, true, false)
}
