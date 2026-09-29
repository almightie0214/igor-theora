package flow

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestRetryDelayAndExhaustion(t *testing.T) {
	for _, action := range []ExhaustionAction{ExhaustedPark, ExhaustedFail} {
		t.Run(string(action), func(t *testing.T) {
			ctx := context.Background()
			r, err := Open(ctx, fileDatabase(t, storePath(t)))
			if err != nil {
				t.Fatal(err)
			}
			b := validBundle()
			b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, RetryDelay: time.Second, OnExhausted: action}
			if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "p", Bundle: b}); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute, Now: func() time.Time { return now }}); err != nil {
				t.Fatal(err)
			}
			approveClaimFixture(t, r, b.Project)
			claim := func(id string) ClaimReceipt {
				v, e := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: id, ReplayClass: ReplaySideEffectFree})
				if e != nil {
					t.Fatal(e)
				}
				return v
			}
			q := claim("c1").Request
			for i := 0; i < 2; i++ {
				c := successResult(*q)
				c.Class = "retryable_failure"
				c.Outputs = nil
				c.ReplayClass = ReplaySideEffectFree
				c.CommandID = fmt.Sprint("s", i)
				c.ResultID = c.CommandID
				if _, err = r.Settle(ctx, c); err != nil {
					t.Fatal(err)
				}
				if _, err = r.Settle(ctx, c); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					if claim("wait").Request != nil {
						t.Fatal("early retry")
					}
					now = now.Add(time.Second)
					if claim("wait").Request != nil {
						t.Fatal("receipt changed")
					}
					q = claim("c2").Request
					if q == nil || q.RunID == c.RunID {
						t.Fatal(q)
					}
				}
			}
			assertExhaustion(t, r, *q, action)
		})
	}
}

func assertExhaustion(t *testing.T, r Root, q ExecutionRequest, action ExhaustionAction) {
	t.Helper()
	ctx := context.Background()
	var err error
	var state string
	var used int
	if err = r.store.db.QueryRow("SELECT state,retry_count FROM flow_work_progress WHERE id=?", q.WorkUnit).Scan(&state, &used); err != nil {
		t.Fatal(err)
	}
	want := "parked"
	if action == ExhaustedFail {
		want = "failed"
	}
	if state != want || used != 1 {
		t.Fatalf("%s %d", state, used)
	}
	if _, err = r.ResumeParked(ctx, ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID}); !errors.Is(err, ErrResumeDenied) {
		t.Fatal(err)
	}
}

func TestParkResumeSafety(t *testing.T) {
	for _, class := range []string{"parked", "budget_exhausted", "effect_unknown", "retryable_failure", "fatal_failure", "success"} {
		t.Run(class, func(t *testing.T) {
			r, q := settlementFixture(t)
			ctx := context.Background()
			c := successResult(q)
			c.Class = class
			c.Outputs = nil
			c.Checkpoint = []byte("checkpoint")
			c.RemainingWork = "remaining"
			c.BudgetEvidence = "old"
			c.ReplayClass = ReplaySideEffectFree
			if class == "retryable_failure" {
				c.ReplayClass = ReplayUnknown
			}
			if class == "success" {
				c.EffectState = "unknown"
			}
			if _, err := r.Settle(ctx, c); err != nil {
				t.Fatal(err)
			}
			resume := ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID}
			if class == "budget_exhausted" {
				if _, err := r.ResumeParked(ctx, resume); !errors.Is(err, ErrResumeDenied) {
					t.Fatal(err)
				}
				resume.BudgetReference = "new"
			}
			receipt, err := r.ResumeParked(ctx, resume)
			if class != "parked" && class != "budget_exhausted" {
				if !errors.Is(err, ErrResumeDenied) {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertContinuation(t, r, q, resume, receipt)
		})
	}
}

func assertContinuation(t *testing.T, r Root, q ExecutionRequest, resume ResumeParkedCommand, receipt ResumeReceipt) {
	t.Helper()
	ctx := context.Background()
	replay, err := r.ResumeParked(ctx, resume)
	if err != nil || replay != receipt {
		t.Fatal(replay, err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "next"})
	if err != nil || next.Request == nil || next.Request.RunID == q.RunID {
		t.Fatal(next, err)
	}
	var checkpoint []byte
	if err = r.store.db.QueryRow("SELECT checkpoint FROM flow_execution_records WHERE id=?", q.RunID).Scan(&checkpoint); err != nil || string(checkpoint) != "checkpoint" {
		t.Fatal(string(checkpoint), err)
	}
	if string(next.Request.Checkpoint) != "checkpoint" || next.Request.RemainingWork != "remaining" || next.Request.BudgetReference != resume.BudgetReference {
		t.Fatal(next.Request)
	}
}
