package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

// Inject the other administrator's write after Bridge accepts the request but
// before the real acquisition reads its activation snapshot.
type lifecycleBeforeBegin struct {
	operatorAcquisition
	store    *studio.Store
	action   string
	revision uint64
}

func (a *lifecycleBeforeBegin) Begin(ctx context.Context, id studio.AccountID, expectedRevision uint64) (studio.OAuthLogin, error) {
	if _, err := a.store.AccountLifecycle(ctx, studio.AccountLifecycleCommand{Command: "racing-" + a.action, ID: id, ExpectedRevision: a.revision, Action: a.action}); err != nil {
		return studio.OAuthLogin{}, err
	}
	return a.operatorAcquisition.Begin(ctx, id, expectedRevision)
}

func TestLocalAPIAccountBeginLifecycleRace(t *testing.T) {
	for _, action := range []string{"disable", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			api, token, rt := localAPIFixture(t, true)
			owner := rt.agents.store
			account, err := owner.CreateOAuthAccount(context.Background(), studio.OperatorAccountCommand{Command: "create-race", Name: "race"})
			if err != nil {
				t.Fatal(err)
			}
			acquisition, err := studio.NewCodexAcquisition(owner)
			if err != nil {
				t.Fatal(err)
			}
			api.session.acquisition = &lifecycleBeforeBegin{acquisition, owner, action, account.Revision}
			response := localRequest(t, api, token, "/api/studio/accounts/login/begin", localLoginCommand{Project: "project", RequestID: "race", Account: account.ID, Revision: account.Revision})
			if response.Code != 409 {
				t.Fatalf("stale login acquired newer snapshot: %d", response.Code)
			}
			current, err := owner.Account(context.Background(), account.ID)
			if err != nil || current.Revision != account.Revision+1 || current.Spec.Active {
				t.Fatal("lifecycle lost", err)
			}
		})
	}
}
