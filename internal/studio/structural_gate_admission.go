package studio

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func (s *Store) authorizeStructuralGate(ctx context.Context, c StructuralGateCommand, a CandidateArtifact, authority StructuralGateAuthority) (ProcessApproval, error) {
	var approval ProcessApproval
	if err := ctx.Err(); err != nil {
		return approval, err
	}
	if authority.Current == nil || authority.Lease.Validate == nil {
		return approval, errors.New("current gate authority and lease required")
	}
	if candidateProvenance(c.Workspace) != a.Preparation || c.Execution.Workspace != c.Workspace.Path || c.Execution.ScopeDigest != StructuralGateScopeDigest(c) {
		return approval, errors.New("gate candidate, workspace or scope binding mismatch")
	}
	if c.Execution.Platform != runtime.GOOS+"/"+runtime.GOARCH || !filepath.IsAbs(c.GoExecutable) {
		return approval, errors.New("unsupported gate platform or toolchain")
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		p, err := loadAdmissionApproval(ctx, tx, c.Workspace.Origin.Project, c.Execution)
		if err != nil {
			return err
		}
		if p == nil {
			return errors.New("explicit gate process approval required")
		}
		if err := validateGateDelegatedApproval(ctx, tx, *p, c); err != nil {
			return err
		}
		approval = *p
		return validateApproval(p.Payload)
	})
	if err != nil {
		return approval, err
	}
	if err = authority.Current(ctx, approval); err != nil {
		return approval, err
	}
	return approval, validateStructuralGateWorkspace(ctx, c, a, authority.Lease)
}

func validateStructuralGateWorkspace(ctx context.Context, c StructuralGateCommand, a CandidateArtifact, lease WorktreeLeasePort) error {
	for _, path := range []string{c.Workspace.Path, c.Execution.Scratch} {
		physical, err := physicalDirectory(path)
		if err != nil || physical != path {
			return errors.New("gate directory identity changed")
		}
		if err = lease.Validate(ctx, c.Workspace.Origin, path); err != nil {
			return err
		}
	}
	for _, path := range []string{c.Workspace.Path, c.Workspace.CommonDir} {
		if gatePathsOverlap(path, c.Execution.Scratch) {
			return errors.New("gate scratch must be separate from source and Git metadata")
		}
	}
	if gatePathsOverlap(c.Workspace.GitRepository, c.Execution.Scratch) && !reservedRepositoryScratch(c.Workspace.GitRepository, c.Execution.Scratch) {
		return errors.New("gate scratch must be separate from source and Git metadata")
	}
	if err := validateOwnedWorktree(ctx, c.Workspace); err != nil {
		return err
	}
	if err := validateImplementationCheckout(ctx, c.Workspace, a.Commit); err != nil {
		return err
	}
	return validateGateTreeBytes(ctx, c.Workspace.Path, a.Tree)
}

// Theora keeps host-owned runtime material below the repository's ignored
// .theora/scratch domain. This permits only a task/run child of that reserved
// domain; candidate worktrees and Git metadata are checked independently.
func reservedRepositoryScratch(repository, scratch string) bool {
	relative, err := filepath.Rel(repository, scratch)
	if err != nil || filepath.IsAbs(relative) {
		return false
	}
	parts := strings.Split(filepath.Clean(relative), string(filepath.Separator))
	return len(parts) >= 3 && strings.EqualFold(parts[0], ".theora") && strings.EqualFold(parts[1], "scratch")
}

func gatePathsOverlap(a, b string) bool {
	a, b = strings.ToLower(filepath.Clean(a)), strings.ToLower(filepath.Clean(b))
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}

// Status alone can hide same-stat changes or checkout filters. Require literal M
// blobs, not just a clean index; transformed checkouts and source symlinks fail
// closed rather than inspecting bytes outside the candidate tree.
func validateGateTreeBytes(ctx context.Context, repo, tree string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := worktreeCommand(ctx, repo, "ls-tree", "-r", "-z", tree)
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(entries, "\x00") {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry == "" {
			continue
		}
		if err := validateGateBlob(repo, entry); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func validateGateBlob(repo, entry string) error {
	meta, name, ok := strings.Cut(entry, "\t")
	fields := strings.Fields(meta)
	if !ok || len(fields) != 3 || (fields[0] != "100644" && fields[0] != "100755") {
		return errors.New("gate requires regular candidate blobs")
	}
	path := filepath.Join(repo, filepath.FromSlash(name))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("candidate source path replaced")
	}
	physical, err := physicalDirectory(filepath.Dir(path))
	if err != nil || physical != filepath.Dir(path) {
		return errors.New("candidate source directory replaced")
	}
	blob, err := literalGateBlob(path, info.Size(), len(fields[2]))
	if err != nil {
		return fmt.Errorf("read candidate source %s: %w", name, err)
	}
	if blob != fields[2] {
		return errors.New("candidate source bytes differ from exact tree")
	}
	return nil
}

// Git hashes the literal blob header and bytes. No index, filters or per-file
// subprocess participates; both Git object formats retain exact tree identity.
func literalGateBlob(path string, size int64, objectLength int) (string, error) {
	var digest hash.Hash
	switch objectLength {
	case 40:
		digest = sha1.New()
	case 64:
		digest = sha256.New()
	default:
		return "", errors.New("unsupported Git object format")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fmt.Fprintf(digest, "blob %d\x00", size)
	if _, err = io.Copy(digest, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// No ambient GOFLAGS/GOWORK/toolchain download, credentials or user Go config.
// The approved absolute Go toolchain supplies its own compiler; every writable
// build cache/temp is inside this fresh task slot. Network dependency fetch is off.
func structuralBuildEnvironment(slot, goExecutable string) ([]string, error) {
	cache, tmp := filepath.Join(slot, "cache"), filepath.Join(slot, "tmp")
	for _, path := range []string{cache, tmp} {
		if err := os.Mkdir(path, 0700); err != nil {
			return nil, err
		}
	}
	env := []string{"GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "CGO_ENABLED=0", "GOCACHE=" + cache, "GOPATH=" + filepath.Join(slot, "go"), "TMPDIR=" + tmp, "TMP=" + tmp, "TEMP=" + tmp, "PATH=" + filepath.Dir(goExecutable)}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	return env, nil
}
