package studio

import "context"

// Fixtures explicitly supply trusted composition authority and acknowledge the
// catalog notice. Production callers must not derive authority from a payload.
func approveProcessFixture(s *Store, ctx context.Context, c ApprovalCommand) (ProcessApproval, error) {
	p, err := processProfile(c.Profile, c.Platform, c.ProfileRevision)
	if err != nil {
		return ProcessApproval{}, err
	}
	c.RiskDigest = p.RiskDigest
	return s.ApproveProcess(ctx, ProcessCaller{Project: c.Project, Principal: c.Approver, PolicyRevision: c.PolicyRevision, Operator: true}, c)
}

func revokeProcessFixture(s *Store, ctx context.Context, project, id, command, approver string) error {
	return s.RevokeProcess(ctx, ProcessCaller{Project: project, Principal: approver, PolicyRevision: "fixture-current", Operator: true}, project, id, command)
}
