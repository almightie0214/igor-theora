package studio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestAccountLoginCreatesOnlyAfterVerification(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "login.sqlite"))
	a, err := NewCodexAcquisition(s)
	if err != nil {
		t.Fatal(err)
	}
	a.address = "127.0.0.1:0"
	defer a.Close()
	login, err := a.Begin(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if result := a.Cancel(login.ID); result.State != "cancelled" {
		t.Fatal(result)
	}
	rows, err := s.OperatorAccounts(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatal("cancel left account", rows, err)
	}
}

func TestAccountLoginRejectsDuplicateIdentity(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "identity.sqlite"))
	g := fixtureGrant("new-login")
	g.name = "person@example.test"
	account, err := s.activateVerifiedGrant(ctx, grantActivation{Command: "login"}, g)
	if err != nil {
		t.Fatal(err)
	}
	if account.Revision != 1 || account.Spec.Name != g.name || account.Spec.Concurrency != 1 || !account.Spec.Active {
		t.Fatal(account)
	}
	if _, err := s.activateVerifiedGrant(ctx, grantActivation{Command: "duplicate"}, fixtureGrant("new-login")); err == nil {
		t.Fatal("duplicate identity accepted")
	}
	rows, err := s.OperatorAccounts(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatal("duplicate left account", rows, err)
	}
}

func TestAccountReloginRespectsLogoutFence(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "relogin.sqlite"))
	account, err := s.activateVerifiedGrant(ctx, grantActivation{Command: "first"}, fixtureGrant("new-login"))
	if err != nil {
		t.Fatal(err)
	}
	disconnected, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "logout", ID: account.ID, ExpectedRevision: 1, Action: "disconnect"})
	if err != nil || disconnected.Active {
		t.Fatal(disconnected, err)
	}
	current, err := s.Account(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.activateVerifiedGrant(ctx, activationFor(account, "late-login"), fixtureGrant("new-login")); err == nil {
		t.Fatal("logout fence lost")
	}
	connected, err := s.activateVerifiedGrant(ctx, activationFor(current, "relogin"), fixtureGrant("new-login"))
	if err != nil || connected.ID != account.ID || !connected.Spec.Active {
		t.Fatal(connected, err)
	}
}

func TestAccountLoginEnablesUnconfiguredTarget(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unconfigured.sqlite"))
	created, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "register", Name: "unconfigured"})
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.Account(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Spec.Concurrency != 0 {
		t.Fatal("fixture must require configuration")
	}
	active, err := s.activateVerifiedGrant(ctx, activationFor(old, "login"), fixtureGrant("unconfigured"))
	if err != nil {
		t.Fatal(err)
	}
	if active.Spec.Concurrency != 1 || active.ConfigurationRevision != old.ConfigurationRevision+1 {
		t.Fatal(active)
	}
	if !accountEligible(active, admittedRoute{Provider: "openai", Protocol: CodexProtocol}) {
		t.Fatal("login still requires manual capacity")
	}
}
