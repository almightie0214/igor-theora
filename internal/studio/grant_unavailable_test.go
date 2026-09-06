//go:build !windows

package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestGrantProtectionUnavailable(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unavailable.sqlite"))
	input := NewCredentialInput([]byte("fixture-secret"))
	_, err := s.activateVerifiedGrant(context.Background(), grantActivation{Command: "activate"}, verifiedGrant{provider: "openai", issuer: CodexProfile().Issuer, subject: "subject", workspace: "workspace", payload: input})
	if !errors.Is(err, ErrUnavailable) || len(input.value) != 0 {
		t.Fatal("protection did not fail closed", err)
	}
}
