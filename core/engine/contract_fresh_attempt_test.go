package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestFreshAttempt(t *testing.T) {
	for _, verdict := range []string{"continue", "split", "human"} {
		t.Run(verdict, func(t *testing.T) { checkFreshAttempt(t, verdict) })
	}
}

func checkFreshAttempt(t *testing.T, verdict string) {
	f := flowFixture(t)
	f.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	seen := make(chan codex.Request, 4)
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "fresh implementation")
		if n == 0 {
			resp = response(codex.Item{Kind: "message", Role: "assistant", Text: "old dialogue sentinel"}, laneTerminal("submit"))
		}
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("t1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "fresh implementation"), nil
	})
	parents := make(chan int64, 2)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			var parent int64
			fmt.Sscan(packetValue(req.Items[0].Text, "Parent run: "), &parent)
			parents <- parent
			requireText(t, requestText(req), "Kind: failure", "empty_candidate")
			choice := verdict
			if verdict == "human" && n > 0 {
				choice = "continue"
				requireText(t, requestText(req), "결과를 유지한다")
			}
			return response(attemptAdviceReply(id, choice)), nil
		}
		return passPacketReview(req), nil
	})
	if verdict == "human" {
		freshHumanAnswer(t, f)
	}
	f.done()
	checkFreshResult(t, f, verdict, seen, parents)
}

func checkFreshResult(t *testing.T, f *fixture, verdict string, seen <-chan codex.Request, parents <-chan int64) {
	first := awaitSignal(t, f.waitCtx, seen)
	next := awaitSignal(t, f.waitCtx, seen)
	if first.Model != "a" || !strings.Contains(first.CacheKey, "a1/") || strings.Contains(requestText(next), "old dialogue sentinel") {
		t.Fatal("fresh attempt reused the failed conversation", first.CacheKey, requestText(next))
	}
	if verdict != "split" && (next.Model != "b" || !strings.Contains(next.CacheKey, "a2/")) {
		t.Fatal("next model or cache identity was not rotated", next.Model, next.CacheKey)
	}
	if verdict == "human" && strings.Count(requestText(next), "# Task input ") != 1 {
		t.Fatal("answer did not reach the implementation exactly once", requestText(next))
	}
	if verdict == "split" && (f.task("small").Status != graph.Done || !strings.Contains(f.task("t1").Spec, "元の完了条件を保持して統合する")) {
		t.Fatal("split did not complete its child and original integration")
	}
	checkFreshPublication(t, f, verdict, parents)
}

func checkFreshPublication(t *testing.T, f *fixture, verdict string, parents <-chan int64) {
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) != 2 || captures[0].Failure != graph.EmptyCandidate || captures[1].Status != "succeeded" {
		t.Fatal("real unchanged submit did not fail capture then pass capture", captures)
	}
	judgments := 1
	if verdict == "human" {
		judgments = 2
	}
	for i := 0; i < judgments; i++ {
		if source := awaitSignal(t, f.waitCtx, parents); source != captures[0].ID {
			t.Fatal("judgment replaced capture with another source", source, captures[0].ID)
		}
	}
	events, err := f.db.Events(f.ctx, captures[0].ID)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 1 || len(runsAt(f.runs("t1"), "gate")) != 1 || len(runsAt(f.runs("t1"), "review")) != 1 {
		t.Fatal("choice duplicated or bypassed gate and independent review", events)
	}
}

func freshHumanAnswer(t *testing.T, f *fixture) {
	entered := make(chan struct{}, 2)
	f.e.afterAnswerJoin = func() { entered <- struct{}{} }
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if wait.ID == 0 {
		t.Fatal("failure judgment has no durable human deadline")
	}
	f.clock.advance(20 * time.Minute)
	f.e.Wake()
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	designOK(t, f.e.collect(f.ctx))
	returnReader(t, f)
	again, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if f.task("t1").PauseReason != graph.AnswerWait || again != wait {
		t.Fatal("restart lost the human wait or changed its deadline", again, wait)
	}
	designOK(t, f.db.Tell(f.ctx, ref(f.task("t1")), "결과를 유지한다", "human"))
}
