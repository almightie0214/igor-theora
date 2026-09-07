package studio

const CodexProtectedPrivatePolicy = "codex-protected-private-v1"

// This policy explicitly accepts an unknown decoded private-context contribution.
// It is not a token-count contract and cannot satisfy a remote hard budget.
func validCodexPrivatePolicy(protocol, contextPolicy, policy string, reserve uint64) bool {
	if policy == "" {
		return true
	}
	return policy == CodexProtectedPrivatePolicy && protocol == CodexProductionRevision && contextPolicy == CodexLocalReserveContextPolicy && reserve > 0
}

func codexPrivateRequestAllowed(r InvocationRequest) bool {
	if !validCodexPrivatePolicy(r.Scope.Protocol, r.ContextPolicy, r.PrivateContinuationPolicy, r.LocalReserveTokens) {
		return false
	}
	return len(r.Private) == 0 || r.PrivateContinuationPolicy == CodexProtectedPrivatePolicy
}

func codexPrivateWallAdmission(r InvocationRequest, b BudgetSnapshot) error {
	if r.PrivateContinuationPolicy == "" {
		return nil
	}
	if b.WallMilliseconds == nil || b.WallMilliseconds.Value == 0 {
		return ErrUnavailable
	}
	return nil
}
