package crew

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// RestoreRequest validates exact Studio-retained Crew evidence through Crew's
// current contract. No material is inferred or converted from historical data.
func (r Root) RestoreRequest(ctx context.Context, raw []byte, digest Digest) (ResolveRequest, error) {
	if sha256.Sum256(raw) != digest {
		return ResolveRequest{}, ErrRevisionConflict
	}
	var m SnapshotMaterial
	if err := json.Unmarshal(raw, &m); err != nil {
		return ResolveRequest{}, err
	}
	q := ResolveRequest{Project: m.Project, Revision: m.ConfigRevision, ConfigDigest: m.ConfigDigest, Agent: m.Agent.ID, Tools: m.Tools}
	snapshot, err := r.Resolve(ctx, q)
	if err != nil {
		return q, fmt.Errorf("%w: retained Crew snapshot: %v", ErrRevisionConflict, err)
	}
	if snapshot.Digest() != digest {
		return ResolveRequest{}, ErrRevisionConflict
	}
	return q, nil
}
