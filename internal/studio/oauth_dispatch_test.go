package studio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOAuthDispatchRejectsMissingReservation(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "oauth.sqlite"))
	c, _ := selectionFixture(t, s, true)
	e := newTestCodexExecutor(s, fixtureDispatchPort{
		Validate: func(context.Context, ReservationResult) error { t.Fatal("unreserved validation"); return nil },
		Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
			t.Fatal("unreserved settlement")
			return nil
		},
	})
	if _, err := e.Dispatch(context.Background(), CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: "absent", Request: codecRequest()}); err == nil {
		t.Fatal("unreserved dispatch accepted")
	}
}
