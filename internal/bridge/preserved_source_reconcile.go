package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type PreservedSourceReconciliationCommand struct {
	Source, Command, Path string
	Project               flow.ProjectKey
}

type PreservedSourceReconciliationReceipt struct {
	Observation studio.PreservedSourceSeal
	Effects     flow.PreservedSourceReconciliationReceipt
}

// Reconciliation records native historical evidence only. It never grants
// Start, installs a Session, restores current code, or accepts current work.
func (r Root) ReconcilePreservedSource(ctx context.Context, c PreservedSourceReconciliationCommand) (out PreservedSourceReconciliationReceipt, err error) {
	if r.studio == nil {
		return out, studio.ErrUnavailable
	}
	raw, _ := json.Marshal(c)
	digest := sha256.Sum256(raw)
	replayed, found, err := r.replayPreservedSourceReconciliation(ctx, c, digest)
	if err != nil || found {
		return replayed, err
	}
	status, err := r.flow.QueryPreservedSource(ctx, c.Source)
	if err != nil {
		return out, err
	}
	if status.Protection.Path != c.Path {
		return out, studio.ErrConflict
	}
	allowed := false
	for _, workflow := range status.Protection.Workflows {
		if workflow.Project == c.Project {
			allowed = true
		}
	}
	if !allowed {
		return out, ErrPreservedSourceProtected
	}
	lease, guard, err := preservedSourceLease(c.Path)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, lease.Close()) }()
	defer func() {
		if err != nil {
			err = errors.Join(err, r.flow.PreservedSourceConnectionFailed(context.WithoutCancel(ctx), c.Source, err.Error()))
		}
	}()
	files, observationDigest, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil {
		return out, err
	}
	native := studio.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/observe", Path: c.Path, Digest: observationDigest, OrchestrationDigest: digest}
	out.Observation, err = r.studio.ReconcilePreservedSource(ctx, native, guard)
	if err != nil {
		return out, err
	}
	flowCommand := flow.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/effects", Path: c.Path, Digest: observationDigest, OrchestrationDigest: digest}
	for _, file := range files {
		flowCommand.Files = append(flowCommand.Files, flow.PreservedSourceFile{Path: file.Path, Size: file.Size, Digest: file.Digest, Missing: file.Missing})
	}
	out.Effects, err = r.flow.ReconcilePreservedSource(ctx, flowCommand, guard)
	return out, err
}
func (r Root) replayPreservedSourceReconciliation(ctx context.Context, c PreservedSourceReconciliationCommand, digest [32]byte) (out PreservedSourceReconciliationReceipt, found bool, err error) {
	request, effects, found, err := r.flow.QueryPreservedSourceReconciliation(ctx, c.Source, c.Command+"/effects")
	if err != nil || !found {
		return out, found, err
	}
	if request.OrchestrationDigest != digest {
		return out, true, studio.ErrConflict
	}
	_, observation, available, err := r.studio.QueryPreservedSourceObservation(ctx, c.Source, c.Command+"/observe")
	out.Observation = observation
	if err != nil {
		return out, true, err
	}
	if !available {
		return out, true, ErrPreservedSourceProtected
	}
	out.Effects = effects
	return out, true, nil
}
