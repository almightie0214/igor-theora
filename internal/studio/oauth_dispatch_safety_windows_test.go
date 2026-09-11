package studio

import (
	"context"
	"testing"
)

func TestOAuthDispatchIdentityFences(t *testing.T) {
	for _, name := range []string{"principal", "model", "invocation", "catalog", "stale", "credential"} {
		t.Run(name, func(t *testing.T) {
			_, s, c := oauthDispatchFixture(t)
			switch name {
			case "principal":
				c.Request.Scope.Principal = "foreign"
			case "model":
				c.Request.Scope.Model = "foreign"
			case "invocation":
				c.Request.ID = "foreign"
			case "catalog":
				c.Request.RouteRevision = "foreign"
			case "stale":
				c.Prepared.AuthGeneration++
			case "credential":
				c.Prepared.CredentialRevision = "foreign"
			}
			e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error {
				t.Fatal("invalid request reached dispatch")
				return nil
			}, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
				t.Fatal("invalid request settled")
				return nil
			}})
			if _, err := e.Dispatch(context.Background(), c); err == nil {
				t.Fatal("mismatch accepted")
			}
			var n int
			if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&n); err != nil || n != 0 {
				t.Fatal("invalid intent", err)
			}
		})
	}
}

func TestOAuthIntentCrashKeepsOriginalGrant(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	old := c.Prepared
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil || out.OAuth.Grant.CredentialRevision != old.CredentialRevision {
		t.Fatal("actual refresh binding", err)
	}
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { t.Fatal("crashed intent replayed"); return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		t.Fatal("intent is not terminal")
		return nil
	}})
	if _, err = e.Dispatch(ctx, c); err == nil {
		t.Fatal("crash replay accepted")
	}
	if err = e.SettleDispatch(ctx, c.Lane, c.Run, out.Dispatch); err == nil {
		t.Fatal("intent released hold")
	}
	saved, err := s.DispatchEvidence(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil || saved.OAuth.NoDispatch || saved.OAuth.Result.Terminal.Effect != "" {
		t.Fatal("intent lost uncertainty", err)
	}
}

func TestOAuthRefreshedGrantRequiresCurrentCatalogAdmission(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	var err error
	c.Prepared, err = s.prepareGrant(context.Background(), c.Prepared, func(context.Context, []byte) (verifiedGrant, error) { return fixtureGrant("one"), nil })
	if err != nil {
		t.Fatal(err)
	}
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { t.Fatal("stale catalog dispatched"); return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	if _, err = e.Dispatch(context.Background(), c); err == nil {
		t.Fatal("old observation survived refresh")
	}
}
