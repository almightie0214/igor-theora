package bridge

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Protection and the original seal remain immutable after a failed activation.
// Later native termination is an observation, never a replacement origin.
func (r Root) preservedSourceActivationProtection(ctx context.Context, c PreservedSourceActivationCommand, guard func(context.Context, string) error) (flow.PreservedSourceProtectionReceipt, error) {
	prior, err := r.flow.QueryPreservedSource(ctx, c.Source)
	if err == nil {
		if prior.Protection.Command != c.Command+"/protect" || prior.Protection.Path != c.Path {
			return flow.PreservedSourceProtectionReceipt{}, studio.ErrConflict
		}
		return prior.Protection, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return flow.PreservedSourceProtectionReceipt{}, err
	}
	files, digest, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil {
		return flow.PreservedSourceProtectionReceipt{}, err
	}
	command := flow.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/protect", Path: c.Path, Digest: digest}
	for _, file := range files {
		command.Files = append(command.Files, flow.PreservedSourceFile{Path: file.Path, Size: file.Size, Digest: file.Digest, Missing: file.Missing})
	}
	return r.flow.ProtectPreservedSource(ctx, command, guard)
}

func (r Root) preservedSourceActivationProof(ctx context.Context, c PreservedSourceActivationCommand, seal studio.PreservedSourceSeal) (studio.PreservedSourceSeal, error) {
	_, digest, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil {
		return studio.PreservedSourceSeal{}, err
	}
	if digest == seal.Digest {
		return seal, nil
	}
	request, observed, found, err := r.studio.QueryLatestPreservedSourceObservation(ctx, c.Source)
	if err != nil {
		return studio.PreservedSourceSeal{}, err
	}
	command, valid := strings.CutSuffix(request.Command, "/observe")
	if !found || !valid || request.Path != c.Path || observed.Digest != digest || request.Digest != digest {
		return studio.PreservedSourceSeal{}, ErrPreservedSourceProtected
	}
	flowRequest, effects, found, err := r.flow.QueryPreservedSourceReconciliation(ctx, c.Source, command+"/effects")
	if err != nil {
		return studio.PreservedSourceSeal{}, err
	}
	if !found || flowRequest.Path != c.Path || effects.ObservationDigest != digest || flowRequest.OrchestrationDigest != request.OrchestrationDigest {
		return studio.PreservedSourceSeal{}, ErrPreservedSourceProtected
	}
	return observed, nil
}
