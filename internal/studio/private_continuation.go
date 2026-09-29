package studio

import (
	"context"
	"encoding/json"
)

// CodexContinuation restores adapter-only material from authenticated, settled
// dispatch evidence. It never resolves a caller supplied body/reference or maps
// a Room/Lane identity to a remote session. The caller must not log the result.
func (s *Store) CodexContinuation(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, scope InvocationScope) ([]CodexPrivateMaterial, error) {
	_, _, _, err := s.invocationTurnEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return nil, err
	}
	evidence, err := s.DispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return nil, err
	}
	return codexContinuationMaterial(evidence, scope)
}

func codexContinuationMaterial(evidence DispatchEvidence, scope InvocationScope) ([]CodexPrivateMaterial, error) {
	if evidence.Invocation == nil || evidence.Invocation.Request.Scope != scope {
		return nil, ErrConflict
	}
	if evidence.OAuth == nil || len(evidence.OAuth.ProtectedPrivate) == 0 {
		return nil, nil
	}
	plain, err := unprotectCredential(evidence.OAuth.ProtectedPrivate)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer clear(plain)
	var material []CodexPrivateMaterial
	if err = json.Unmarshal(plain, &material); err != nil {
		return nil, ErrConflict
	}
	r := evidence.Invocation.Request
	r.Private = nil
	seen := map[string]bool{}
	for _, p := range material {
		if p.Ref.Scope != scope || p.Ref.Reference == "" || seen[p.Ref.Reference] {
			return nil, ErrConflict
		}
		seen[p.Ref.Reference] = true
		r.Private = append(r.Private, p.Ref)
	}
	if err = validateRetainedCodexPrivate(r, material); err != nil {
		return nil, err
	}
	return material, nil
}

func validateRetainedCodexPrivate(r InvocationRequest, material []CodexPrivateMaterial) error {
	if !codexProtocol(r.Scope.Protocol) {
		return ErrUnavailable
	}
	if err := validatePrivateReplayMaterial(r, material); err != nil {
		return err
	}
	for _, p := range material {
		if p.SourceInvocation != r.ID {
			return ErrConflict
		}
	}
	return nil
}
