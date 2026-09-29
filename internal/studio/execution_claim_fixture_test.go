package studio

import (
	"context"
	"testing"
)

func recoveryClaimFixture(t *testing.T, s *Store, c *LoopCommand, authority *ExecutionAuthority) *CallExecutionClaim {
	t.Helper()
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	current := originExecutionClaim(m.Admission.Origin.WorkExecution)
	c.Claim = &current
	authority.Guard = func(_ context.Context, claim CallExecutionClaim, apply func() error) error {
		if claim != current {
			return ErrConflict
		}
		return apply()
	}
	return &current
}

func nextRecoveryClaim(c *LoopCommand, current *CallExecutionClaim) {
	current.Epoch++
	current.ClaimToken += "-replacement"
	c.Claim = current
}
