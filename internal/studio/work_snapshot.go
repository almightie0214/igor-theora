package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
)

// StoppedWorkspaceEvidence is read after the executor returned and joined its
// children. It does not settle unknown external effects; an unknown local
// writer must have a native end receipt before any preservation can begin.
func (s *Store) StoppedWorkspaceEvidence(ctx context.Context, m RunManifest) ([32]byte, error) {
	stored, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || stored.Digest != m.Digest {
		return [32]byte{}, ErrConflict
	}
	hash := sha256.New()
	hash.Write(m.Digest[:])
	for cursor := ""; ; {
		effects, err := s.ToolEffects(ctx, m.Admission.Lane, m.ID, cursor, 100)
		if err != nil {
			return [32]byte{}, err
		}
		for _, effect := range effects {
			if effect.Status == ToolEffectUnknown && !effect.LocalWriterEnded {
				return [32]byte{}, ErrGitOwnerUnknown
			}
			raw, err := json.Marshal(effect)
			if err != nil {
				return [32]byte{}, err
			}
			hash.Write(raw)
		}
		if len(effects) < 100 {
			var digest [32]byte
			copy(digest[:], hash.Sum(nil))
			return digest, nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}
