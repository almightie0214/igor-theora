package studio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
)

// ReadPreparationFailureCommand reopens the original owner intent and verifies
// it against the retained failure and allocation. In particular, Target retains
// the exact physical pin; its public Key/Ref are insufficient identity evidence.
// Reading this command never replays preparation or grants a workspace lease.
func ReadPreparationFailureCommand(ctx context.Context, repository string, ref PreparationFailureReference) (out CandidateCommand, err error) {
	failure, err := ReadPreparationFailureReference(ctx, repository, ref)
	if err != nil {
		return out, err
	}
	root := filepath.Dir(filepath.Dir(failure.Workspace.Path))
	slot := filepath.Join(filepath.Dir(failure.Workspace.Path), "candidate")
	physical, err := physicalDirectory(slot)
	if err != nil {
		return out, err
	}
	if physical != slot || failure.Workspace.GitRepository != repository {
		return out, ErrConflict
	}
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.Workspace.GitRepository != repository || out.Workspace.Root != root || out.Workspace.Origin != failure.Workspace.Origin {
		return CandidateCommand{}, ErrConflict
	}
	actual, err := ReadPreparationFailure(ctx, out)
	if err != nil {
		return CandidateCommand{}, err
	}
	if !reflect.DeepEqual(actual, failure) {
		return CandidateCommand{}, ErrConflict
	}
	return out, nil
}
