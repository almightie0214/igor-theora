package flow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRecoveryReopenAndExpiry(t *testing.T) {
	for _, restart := range []bool{false, true} {
		for _, replay := range []ReplayClass{ReplaySideEffectFree, ReplayUnknown} {
			t.Run(string(replay)+map[bool]string{true: "/restart", false: "/expiry"}[restart], func(t *testing.T) {
				ctx := context.Background()
				path := storePath(t)
				db := fileDatabase(t, path)
				r, err := Open(ctx, db)
				if err != nil {
					t.Fatal(err)
				}
				b := validBundle()
				b.Tasks[0].Graph.Nodes[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, RetryDelay: time.Second, OnExhausted: ExhaustedPark}
				if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
					t.Fatal(err)
				}
				now := time.Now()
				policy := RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute, Now: func() time.Time { return now }}
				if err = r.Initialize(ctx, policy); err != nil {
					t.Fatal(err)
				}
				approveClaimFixture(t, r, b.Project)
				c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: replay}
				first, err := r.Claim(ctx, c)
				if err != nil {
					t.Fatal(first, err)
				}
				q := *first.Request
				if restart {
					if err = db.Close(); err != nil {
						t.Fatal(err)
					}
					r, err = Open(ctx, fileDatabase(t, path))
					if err != nil {
						t.Fatal(err)
					}
					now = now.Add(-24 * time.Hour)
					if err = r.Initialize(ctx, policy); err != nil {
						t.Fatal(err)
					}
				} else {
					if err = r.Recover(ctx); err != nil {
						t.Fatal(err)
					}
					var state string
					if err = r.store.db.QueryRow("SELECT state FROM flow_runs WHERE id=?", q.RunID).Scan(&state); err != nil || state != "running" {
						t.Fatal(state, err)
					}
					now = now.Add(time.Minute)
				}
				assertRecoveredToken(t, r, q)
				c.CommandID = "waiting"
				next, err := r.Claim(ctx, c)
				if err != nil || next.Request != nil {
					t.Fatal(next, err)
				}
				now = now.Add(time.Second)
				c.CommandID = "next"
				next, err = r.Claim(ctx, c)
				if err != nil {
					t.Fatal(err)
				}
				assertRecoveryAdmission(t, r, q, replay, next)
			})
		}
	}
}

func assertRecoveredToken(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	var err error
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var events int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_events").Scan(&events); err != nil {
		t.Fatal(err)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var again int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_events").Scan(&again); err != nil || events != again {
		t.Fatal(events, again, err)
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_runs WHERE id=?", q.RunID).Scan(&state); err != nil || state != "interrupted" {
		t.Fatal(state, err)
	}
	if _, err = r.Settle(ctx, successResult(q)); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
	if _, err = r.RenewLease(ctx, RenewLeaseCommand{Project: q.Project, CommandID: "renew", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
}

func assertRecoveryAdmission(t *testing.T, r Root, q ExecutionRequest, replay ReplayClass, next ClaimReceipt) {
	t.Helper()
	ctx := context.Background()
	var err error
	if replay == ReplaySideEffectFree {
		if next.Request == nil || next.Request.Ordinal != 2 || next.Request.ClaimToken == q.ClaimToken {
			t.Fatal(next)
		}
	} else {
		if next.Request != nil {
			t.Fatal(next)
		}
		var slots int
		if err = r.store.db.QueryRow("SELECT count(*) FROM flow_slots WHERE state='quarantined'").Scan(&slots); err != nil || slots != 1 {
			t.Fatal(slots, err)
		}
		if _, err = r.ResumeParked(ctx, ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID}); !errors.Is(err, ErrResumeDenied) {
			t.Fatal(err)
		}
	}
}
