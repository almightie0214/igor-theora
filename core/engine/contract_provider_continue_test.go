package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

// A provider failure restarts the attempt from its recorded stage, keeping the worktree file.
func caseProviderRejectedRestarts(t *testing.T) { synctest.Test(t, bubblecaseProviderRejectedRestarts) }

func bubblecaseProviderRejectedRestarts(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	var tree string
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "kept\n"})), nil
		case 1:
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
		default:
			if _, err := os.Stat(filepath.Join(tree, "t1.txt")); err != nil {
				t.Errorf("restart lost worktree file: %v", err)
			}
			return writeSubmit("t1.txt", "kept\n"), nil
		}
	})
	f.until(func() bool {
		return f.task("T-1").Status == graph.ReadyStatus && f.provider.count("T-1/implementer") == 2
	})
	impl := runsAt(f.runs("T-1"), "implement")
	tree = impl[0].Worktree
	if _, err := os.Stat(tree + ".owner"); err != nil || f.task("T-1").Attempt != 1 {
		t.Fatalf("rejected stop: tree %v attempt %+v", err, f.task("T-1"))
	}
	f.clock.advance(time.Hour)
	f.tick()
	if f.provider.count("T-1/implementer") != 2 {
		t.Fatal("auth pause lifted without file change", f.log.String())
	}
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	f.done()
	continued := runsAt(f.runs("T-1"), "implement")
	if len(continued) != 2 || continued[1].Attempt != 1 || continued[1].Round != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 {
		t.Fatalf("auth restart: %+v", continued)
	}
	if f.task("T-1").Attempt != 1 {
		t.Fatalf("provider restart consumed the attempt: %+v", f.task("T-1"))
	}
}

// A provider failure in review restarts the attempt from capture, so gate and review run again.
func caseProviderFailureInReviewRecaptures(t *testing.T) {
	synctest.Test(t, bubblecaseProviderFailureInReviewRecaptures)
}

func bubblecaseProviderFailureInReviewRecaptures(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "T-1")
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t1.txt", "first\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	candidate := a.candidate
	if err := f.e.closeStage(f.ctx, a, &agent.RunError{Failure: string(graph.ProviderUnavailable)}, ""); err != nil {
		t.Fatal(err)
	}
	checkReviewRecapture(t, f, a.base, candidate)
}

func checkReviewRecapture(t *testing.T, f *fixture, base, candidate string) {
	reviews := 0
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviews++
		requireText(t, req.Items[0].Text, "Diff: "+base+".."+candidate)
		return passReview(), nil
	})
	f.e = New(f.deps)
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || prior == nil || prior.entry != "capture" {
		t.Fatalf("review failure did not restart at capture: %+v %v", prior, err)
	}
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("review restart did not finish the attempt: %+v %s", out, f.log.String())
	}
	if reviews != 1 || len(runsAt(f.runs("T-1"), "capture")) != 2 || len(runsAt(f.runs("T-1"), "gate")) != 1 {
		t.Fatalf("review restart skipped capture or gate: reviews=%d %+v", reviews, f.runs("T-1"))
	}
	if len(runsAt(f.runs("T-1"), "implement")) != 1 || f.task("T-1").Attempt != 1 {
		t.Fatal("review restart reimplemented or consumed the attempt")
	}
}

func joinedRequest(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteString(item.Arguments)
		b.WriteString(item.Output)
	}
	return b.String()
}

var _ = fmt.Sprint
