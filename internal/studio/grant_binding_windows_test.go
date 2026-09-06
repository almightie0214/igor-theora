package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func bindingFixture(t *testing.T) (string, *Store, AccountSnapshot) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "binding.sqlite")
	_, s := openJournal(t, path)
	ctx := context.Background()
	a, err := s.PublishAccount(ctx, AccountCommand{Command: "create", Spec: AccountSpec{Provider: "openai", Name: "one", QuotaGroup: "org", Auth: AuthRequired, Active: true, Models: []string{"gpt-4.1-2025-04-14"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate"), fixtureGrant("subject"))
	if err != nil {
		t.Fatal(err)
	}
	return path, s, a
}

func TestBindPreparedGrantVerifiedAndRefreshWinner(t *testing.T) {
	path, s, a := bindingFixture(t)
	ctx := context.Background()
	for range 2 {
		binding, bindErr := s.BindPreparedGrant(ctx, a)
		if bindErr != nil || binding != (GrantBinding{a.ID, a.AuthGeneration, a.PrincipalRef, a.CredentialRevision}) {
			t.Fatalf("verified binding: %+v %v", binding, bindErr)
		}
		old := a
		var err error
		a, err = s.prepareGrant(ctx, a, func(context.Context, []byte) (verifiedGrant, error) { return fixtureGrant("subject"), nil })
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.BindPreparedGrant(ctx, a)
		if err != nil || got.CredentialRevision != a.CredentialRevision {
			t.Fatal("winner binding", err)
		}
		if _, err = s.BindPreparedGrant(ctx, old); !errors.Is(err, ErrConflict) {
			t.Fatal("stale binding", err)
		}
		s.Shutdown()
		if err = s.db.Close(); err != nil {
			t.Fatal(err)
		}
		_, s = openJournal(t, path)
	}
}

func TestBindPreparedGrantRejectsUnverifiedMetadata(t *testing.T) {
	mutations := map[string]string{
		"missing-metadata":    `DELETE FROM studio_credential_metadata`,
		"legacy-kind":         `UPDATE studio_credential_metadata SET kind='legacy'`,
		"metadata-account":    `UPDATE studio_credential_metadata SET account='other'`,
		"metadata-principal":  `UPDATE studio_credential_metadata SET principal='other'`,
		"metadata-generation": `UPDATE studio_credential_metadata SET generation=generation+1`,
		"missing-principal":   `DELETE FROM studio_principals`,
		"principal-account":   `UPDATE studio_principals SET account='other'`,
		"principal-provider":  `UPDATE studio_principals SET provider='other'`,
		"principal-issuer":    `UPDATE studio_principals SET issuer='other'`,
		"principal-subject":   `UPDATE studio_principals SET subject=''`,
		"principal-workspace": `UPDATE studio_principals SET workspace=''`,
	}
	for name, mutation := range mutations {
		t.Run(name, func(t *testing.T) {
			path, s, a := bindingFixture(t)
			// Corruption is test-only. Production identity and metadata remain immutable.
			_, err := s.db.Exec(`DROP TRIGGER studio_credential_metadata_no_update; DROP TRIGGER studio_credential_metadata_no_delete; DROP TRIGGER studio_principals_no_update; DROP TRIGGER studio_principals_no_delete;` + mutation)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				got, err := s.BindPreparedGrant(context.Background(), a)
				if !errors.Is(err, ErrConflict) || got != (GrantBinding{}) {
					t.Fatalf("corrupt authority accepted: %+v %v", got, err)
				}
				s.Shutdown()
				if err = s.db.Close(); err != nil {
					t.Fatal(err)
				}
				_, s = openJournal(t, path)
			}
		})
	}
}

func TestBindPreparedGrantAuthorityFences(t *testing.T) {
	for _, action := range []string{"disable", "disconnect", "revoke", "reconnect", "refresh_unknown", "prepared-inactive", "prepared-required", "prepared-principal", "prepared-generation", "prepared-credential"} {
		t.Run(action, func(t *testing.T) {
			path, s, a := bindingFixture(t)
			ctx := context.Background()
			want := ErrConflict
			var err error
			switch action {
			case "disable", "disconnect":
				_, err = s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "lifecycle", ID: a.ID, ExpectedRevision: a.Revision, Action: action})
			case "revoke":
				spec := a.Spec
				spec.Auth = AuthRevoked
				_, err = s.PublishAccount(ctx, AccountCommand{Command: "revoke", ID: a.ID, ExpectedRevision: a.Revision, Spec: spec})
			case "reconnect":
				_, err = s.activateVerifiedGrant(ctx, activationFor(a, "reconnect"), fixtureGrant("subject"))
			case "refresh_unknown":
				_, err = s.claimRefresh(ctx, a)
				want = ErrRefreshUnknown
			case "prepared-inactive":
				a.Spec.Active = false
			case "prepared-required":
				a.Spec.Auth = AuthRequired
			case "prepared-principal":
				a.PrincipalRef = ""
			case "prepared-generation":
				a.AuthGeneration++
			case "prepared-credential":
				a.CredentialRevision = "other"
			}
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				got, err := s.BindPreparedGrant(ctx, a)
				if !errors.Is(err, want) || got != (GrantBinding{}) {
					t.Fatalf("fence bypass: %+v %v", got, err)
				}
				s.Shutdown()
				if err = s.db.Close(); err != nil {
					t.Fatal(err)
				}
				_, s = openJournal(t, path)
			}
		})
	}
}
