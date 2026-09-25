package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) projectDevelopmentLearningScope(ctx context.Context, manifest studio.RunManifest) error {
	payload, err := json.Marshal(struct {
		Run      studio.AgentRunID
		Manifest [32]byte
		Scope    [32]byte
	}{manifest.ID, manifest.Digest, manifest.Admission.Execution.ScopeDigest})
	if err != nil {
		return err
	}
	if len(payload) == 0 || len(payload) > studio.MaxToolSourceBytes || !utf8.Valid(payload) {
		return studio.ErrConflict
	}
	revision := sha256.Sum256(payload)
	_, err = a.store.ProjectSource(ctx, studio.ProjectSourceCommand{
		Project: string(manifest.Admission.Lane.Room.Project), Command: "project-" + studio.LearningScopeLineage(manifest.ID),
		Kind: "work", Lineage: studio.LearningScopeLineage(manifest.ID), Revision: revision,
		Title: "admitted work evidence", Projection: payload, ProjectReadable: true, Available: true,
	})
	return err
}
