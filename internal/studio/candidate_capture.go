package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
)

func retainPreparedCandidate(ctx context.Context, r WorktreeReceipt, a CandidateArtifact, slot string, lease WorktreeLeasePort) (CandidateReference, error) {
	if err := validateGitOwnerStep(ctx, gitOwnerStep{Worktree: r, Slot: slot, Name: "prepare"}, lease); err != nil {
		return CandidateReference{}, err
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return CandidateReference{}, err
	}
	ref := CandidateReference{Digest: sha256.Sum256(raw)}
	if retained, found, err := observeRetainedCandidate(ctx, r.GitRepository, a, ref); err != nil || found {
		return retained, err
	}
	path := filepath.Join(slot, "tag.txt")
	if err = writeCaptureTag(path, []byte(candidateTag(a, raw)+"\n")); err != nil {
		return CandidateReference{}, err
	}
	step := gitOwnerStep{Worktree: r, Slot: slot, Name: "prepare-tag", Repository: r.GitRepository, Args: []string{"-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "hash-object", "-t", "tag", "-w", "--", path}}
	ref.Object, err = gitOwnerCommand(ctx, step, lease)
	if err != nil || !exactGitOID(ref.Object) {
		return CandidateReference{}, errors.Join(ErrConflict, err)
	}
	if err = rejectSymbolicCandidatePin(ctx, r.GitRepository, ref); err != nil {
		return CandidateReference{}, err
	}
	step.Name, step.Args = "prepare-pin", []string{"-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--no-deref", candidateRef(ref), ref.Object, strings.Repeat("0", len(ref.Object))}
	if _, err = gitOwnerCommand(ctx, step, lease); err != nil {
		return CandidateReference{}, err
	}
	_, err = ReadCandidate(ctx, r.GitRepository, ref)
	return ref, err
}

func observeRetainedCandidate(ctx context.Context, repo string, a CandidateArtifact, ref CandidateReference) (CandidateReference, bool, error) {
	out, err := worktreeCommand(ctx, repo, "for-each-ref", "--format=%(refname)%09%(symref)%09%(objectname)", "--", candidateRef(ref))
	if err != nil || out == "" {
		return CandidateReference{}, false, err
	}
	fields := strings.Split(out, "\t")
	if len(fields) != 3 || fields[0] != candidateRef(ref) || fields[1] != "" || !exactGitOID(fields[2]) {
		return CandidateReference{}, false, ErrConflict
	}
	ref.Object = fields[2]
	actual, err := ReadCandidate(ctx, repo, ref)
	if err != nil || !reflect.DeepEqual(actual, a) {
		return CandidateReference{}, false, errors.Join(ErrConflict, err)
	}
	return ref, true, nil
}
