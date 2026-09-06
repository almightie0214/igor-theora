package studio

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestRefreshConcurrentWinnerAndUnknown(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "flight.sqlite"))
	op, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "create", Name: "one"})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Account(ctx, op.ID)
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate"), fixtureGrant("subject"))
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	exchange := func(context.Context, []byte) (verifiedGrant, error) {
		calls.Add(1)
		return fixtureGrant("subject"), nil
	}
	results := make(chan AccountSnapshot, 20)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, e := s.prepareGrant(ctx, a, exchange)
			if e != nil {
				t.Error(e)
			}
			results <- out
		}()
	}
	wg.Wait()
	close(results)
	var winner AccountSnapshot
	for out := range results {
		if winner.ID != "" && winner.CredentialRevision != out.CredentialRevision {
			t.Fatal("different winners")
		}
		winner = out
	}
	if calls.Load() != 1 {
		t.Fatalf("exchanges: %d", calls.Load())
	}
	failed := func(context.Context, []byte) (verifiedGrant, error) {
		calls.Add(1)
		return verifiedGrant{}, ErrUnavailable
	}
	for range 2 {
		if _, err = s.prepareGrant(ctx, winner, failed); !errors.Is(err, ErrRefreshUnknown) {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("unknown replay")
	}
}

func TestRefreshClaimNeverReplaysUnknown(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "refresh.sqlite")
	db, s := openJournal(t, path)
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "one", QuotaGroup: "org", Auth: AuthRequired, Active: true, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate"), fixtureGrant("subject"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.BindPreparedGrant(ctx, a); err != nil {
		t.Fatal(err)
	}
	claim, err := s.claimRefresh(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.BindPreparedGrant(ctx, a); !errors.Is(err, ErrRefreshUnknown) {
		t.Fatal("unknown binding", err)
	}
	db.Close()
	_, s = openJournal(t, path)
	if _, err = s.claimRefresh(ctx, a); !errors.Is(err, ErrRefreshUnknown) {
		t.Fatalf("replayed uncertain rotation: %v", err)
	}
	next, err := s.commitRefresh(ctx, claim, fixtureGrant("subject"))
	if err != nil || next.AuthGeneration != a.AuthGeneration || next.CredentialRevision == a.CredentialRevision {
		t.Fatalf("commit: %+v %v", next, err)
	}
	if _, err = s.commitRefresh(ctx, claim, fixtureGrant("subject")); !errors.Is(err, ErrConflict) {
		t.Fatalf("CAS loser: %v", err)
	}
}

func TestLateRefreshCannotUndoLifecycle(t *testing.T) {
	for _, action := range []string{"disable", "disconnect", "reconnect", "principal"} {
		t.Run(action, func(t *testing.T) {
			ctx := context.Background()
			_, s := openJournal(t, filepath.Join(t.TempDir(), "race.sqlite"))
			op, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "create", Name: "one"})
			if err != nil {
				t.Fatal(err)
			}
			a, _ := s.Account(ctx, op.ID)
			a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate"), fixtureGrant("subject"))
			if err != nil {
				t.Fatal(err)
			}
			claim, err := s.claimRefresh(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			subject := "subject"
			switch action {
			case "reconnect":
				_, err = s.activateVerifiedGrant(ctx, activationFor(a, "reconnect"), fixtureGrant(subject))
			case "principal":
				subject = "other"
			default:
				_, err = s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "lifecycle", ID: a.ID, ExpectedRevision: a.Revision, Action: action})
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.commitRefresh(ctx, claim, fixtureGrant(subject)); !errors.Is(err, ErrConflict) {
				t.Fatalf("late refresh: %v", err)
			}
		})
	}
}
