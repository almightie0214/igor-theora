package engine

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseProviderRejectedContinuesAfterAuth(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
	var tree string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "kept\n"})), nil
		case 1:
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
		default:
			last := req.Items[len(req.Items)-1].Text
			requireText(t, last, "# Restart", "provider_rejected", "git status")
			requireText(t, joinedRequest(req), "kept")
			if _, err := os.Stat(filepath.Join(tree, "t1.txt")); err != nil {
				t.Errorf("continuation lost worktree file: %v", err)
			}
			return writeSubmit("t1.txt", "kept\n"), nil
		}
	})
	f.until(func() bool {
		return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 2
	})
	impl := runsAt(f.runs("t1"), "implement")
	tree = impl[0].Worktree
	if _, err := os.Stat(tree + ".owner"); err != nil || f.task("t1").Attempt != 1 {
		t.Fatalf("rejected stop: tree %v attempt %+v", err, f.task("t1"))
	}
	f.clock.advance(time.Hour)
	f.tick()
	if f.provider.count("t1/implementer") != 2 || f.e.canStart() {
		t.Fatal("auth pause lifted without file change")
	}
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
	f.done()
	continued := runsAt(f.runs("t1"), "implement")
	if len(continued) != 2 || continued[1].Attempt != 1 || continued[1].Round != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatalf("auth continuation: %+v", continued)
	}
	if !strings.Contains(continued[1].Result, fmt.Sprintf(`"continued_from":%d`, continued[0].ID)) || f.task("t1").Attempt != 1 {
		t.Fatalf("continued_from missing: %s task=%+v", continued[1].Result, f.task("t1"))
	}
}

func caseProviderFailureInReviewRedoesReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "Reject finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return rejectReview(), nil
		case 1:
			return codex.Response{}, codex.ErrProviderUnavailable
		default:
			packet := req.Items[0].Text
			requireText(t, packet, "# Prior findings", "Check behavior", "1. rejected: already correct")
			if strings.Contains(packet, "# Restart") {
				t.Errorf("review redo used restart message: %s", packet)
			}
			return passReview(1), nil
		}
	})
	f.until(func() bool {
		return f.provider.count("t1/reviewer") == 2 && f.task("t1").Status == graph.ReadyStatus
	})
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 2 || reviews[1].Failure != graph.ProviderUnavailable || reviews[1].Round != 2 {
		t.Fatalf("review failure: %+v", reviews)
	}
	if _, err := os.Stat(reviews[1].Worktree); err != nil {
		t.Fatalf("review failure removed worktree: %v", err)
	}
	candidate, before := reviews[1].CandidateCommit, len(f.runs("t1"))
	f.clock.advance(time.Minute - time.Second)
	f.tick()
	if f.provider.count("t1/reviewer") != 2 || len(f.runs("t1")) != before {
		t.Fatal("backoff started a run")
	}
	f.clock.advance(time.Second)
	f.done()
	reviews = runsAt(f.runs("t1"), "review")
	if len(reviews) != 3 || reviews[2].Round != 2 || reviews[2].CandidateCommit != candidate || reviews[2].Status != "succeeded" {
		t.Fatalf("review redo: %+v", reviews)
	}
	if len(runsAt(f.runs("t1"), "implement")) != 2 || len(runsAt(f.runs("t1"), "capture")) != 2 || f.task("t1").Attempt != 1 {
		t.Fatal("review redo reran implement or consumed the attempt")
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
