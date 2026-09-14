package studio

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDevelopmentAccessDefaultAndRevocation(t *testing.T) {
	s, caller, command, request := delegationFixture(t)
	ctx := context.Background()
	denied := caller
	denied.Operator = false
	if _, err := s.DevelopmentAccess(ctx, denied, command.Scope); err == nil {
		t.Fatal("read-only caller created access")
	}
	first, err := s.DevelopmentAccess(ctx, caller, command.Scope)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.DevelopmentAccess(ctx, caller, command.Scope)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("access was renewed", err)
	}
	if _, err = s.AuthorizeDelegatedProcess(ctx, request, delegationCurrent); err != nil {
		t.Fatal(err)
	}
	if err = s.RevokeProcessDelegation(ctx, caller, caller.Project, first.ID, "revoke"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DevelopmentAccess(ctx, caller, command.Scope); !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("revocation replaced", err)
	}
}

func TestProcessAccessHasNoExpiry(t *testing.T) {
	s, caller, command, request := delegationFixture(t)
	command.ApprovedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	grant, err := s.DelegateProcess(context.Background(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AuthorizeDelegatedProcess(context.Background(), request, delegationCurrent); err != nil {
		t.Fatal("old access expired", err)
	}
	raw, _ := json.Marshal(grant.Payload)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	if _, ok := fields["ExpiresAt"]; ok {
		t.Fatal("expiry field remains")
	}
}
