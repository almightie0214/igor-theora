package studio

import (
	"context"
	"errors"
	"testing"
)

func TestCodexLocalReserveCannotReplaceAdmittedPolicy(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	c.Request.ContextPolicy = CodexLocalReserveContextPolicy
	c.Request.LocalReserveTokens = 16000
	if err := s.authorizeCodexRoute(context.Background(), c.Lane, c.Run, c.Request); !errors.Is(err, ErrConflict) {
		t.Fatal("caller replaced immutable policy", err)
	}
}

func TestCodexToolNamePolicyCannotReplaceAdmittedRoute(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	c.Request.ToolNamePolicy = CodexToolNamePolicy
	if err := s.authorizeCodexRoute(context.Background(), c.Lane, c.Run, c.Request); !errors.Is(err, ErrConflict) {
		t.Fatal("caller replaced name policy", err)
	}
}
