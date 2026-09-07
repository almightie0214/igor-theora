package studio

import (
	"context"
	"encoding/json"
)

// CodexContinuation restores adapter-only material from authenticated, settled
// dispatch evidence. It never resolves a caller supplied body/reference or maps
// a Room/Lane identity to a remote session. The caller must not log the result.
func (s *Store) CodexContinuation(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, scope InvocationScope) ([]CodexPrivateMaterial, error) {
	evidence, _, err := s.nativeTurnEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return nil, err
	}
	return codexContinuationMaterial(evidence, scope)
}

func codexContinuationMaterial(evidence *OAuthDispatchEvidence, scope InvocationScope) ([]CodexPrivateMaterial, error) {
	if evidence.Request.Scope != scope {
		return nil, ErrConflict
	}
	if len(evidence.ProtectedPrivate) == 0 {
		return nil, nil
	}
	plain, err := unprotectCredential(evidence.ProtectedPrivate)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer clear(plain)
	var material []CodexPrivateMaterial
	if err = json.Unmarshal(plain, &material); err != nil {
		return nil, ErrConflict
	}
	r := evidence.Request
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

// Reading V2 output provenance is distinct from admitting it for replay. Only
// the explicit protected-private policy can admit these bytes to a new request.
func validateRetainedCodexPrivate(r InvocationRequest, material []CodexPrivateMaterial) error {
	if r.PrivateContinuationPolicy == CodexProtectedPrivatePolicy {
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
	if r.Scope.Protocol != CodexProductionRevision {
		_, err := encodeCodexPrivate(r, material)
		return err
	}
	for _, private := range material {
		if len(private.Body) > MaxCodexFrameBytes {
			return ErrConflict
		}
		var item codexItem
		if err := decodeCodexJSON(private.Body, &item); err != nil {
			return err
		}
		if item.Type != "reasoning" || item.ID == "" {
			return ErrConflict
		}
		for _, part := range item.Summary {
			if part.Type != "summary_text" {
				return ErrUnavailable
			}
		}
	}
	return nil
}
