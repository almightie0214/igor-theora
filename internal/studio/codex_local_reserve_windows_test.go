package studio

import (
	"context"
	"errors"
	"testing"
)

func TestCodexOptionsCannotReplaceAdmittedPolicy(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	c.Request.Effort = "low"
	if err := s.authorizeCodexRoute(context.Background(), c.Lane, c.Run, c.Request); !errors.Is(err, ErrConflict) {
		t.Fatal("caller replaced immutable options", err)
	}
}
