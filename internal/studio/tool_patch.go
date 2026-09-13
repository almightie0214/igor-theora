package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Patch hunks replace exactly one matching byte sequence, in order. Context is
// part of Old; an empty or ambiguous match is never an insertion heuristic.
type PatchHunk struct {
	Old string `json:"old"`
	New string `json:"new"`
}
type PatchFile struct {
	Path      string      `json:"path"`
	Operation string      `json:"operation"`
	Content   string      `json:"content,omitempty"`
	Hunks     []PatchHunk `json:"hunks,omitempty"`
}
type PatchEffect struct {
	Path           string   `json:"path"`
	Status         string   `json:"status"`
	Error          string   `json:"error,omitempty"`
	Directories    []string `json:"directories,omitempty"`
	ErrorTruncated bool     `json:"error_truncated,omitempty"`
}
type patchPlan struct {
	file          PatchFile
	before, after []byte
	mode          os.FileMode
}

var errPatchUnknown = errors.New("patch effect unknown")

func validatePatch(files []PatchFile) error {
	raw, err := json.Marshal(files)
	if err != nil || len(files) == 0 || len(raw) > MaxToolSourceBytes {
		return errors.New("patch must be nonempty and at most 4 MiB")
	}
	seen := map[string]bool{}
	for _, f := range files {
		key := strings.ToLower(f.Path)
		if seen[key] {
			return fmt.Errorf("%s: duplicate patch path", f.Path)
		}
		seen[key] = true
		switch f.Operation {
		case "create":
			if len(f.Hunks) != 0 {
				return errors.New("create requires content, not hunks")
			}
		case "update":
			if f.Content != "" || len(f.Hunks) == 0 {
				return errors.New("update requires hunks, not content")
			}
			if err := validatePatchHunks(f.Hunks); err != nil {
				return err
			}
		case "delete":
			if f.Content != "" || len(f.Hunks) != 0 {
				return errors.New("delete accepts only path and operation")
			}
		default:
			return errors.New("unknown patch operation")
		}
	}
	return nil
}

func validatePatchHunks(hunks []PatchHunk) error {
	for _, h := range hunks {
		if h.Old == "" {
			return errors.New("hunk old context must not be empty")
		}
	}
	return nil
}

// Preflight the entire batch before effects. The workspace is allocated to one
// executor; Root confines paths but is not hostile-writer isolation or batch CAS.
func patchWorkspace(ctx context.Context, workspace string, files []PatchFile) ([]byte, error) {
	if err := validatePatch(files); err != nil {
		return nil, err
	}
	if err := validatePatchOutputBudget(files); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	plans := make([]patchPlan, 0, len(files))
	total := 0
	for _, f := range files {
		p, err := planPatchFile(workspace, root, f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Path, err)
		}
		total += len(p.before) + len(p.after) + len(p.file.Path) + 64
		if total > MaxToolSourceBytes {
			return nil, errors.New("patch batch retained bytes exceed 4 MiB")
		}
		plans = append(plans, p)
	}
	raw, err := applyPatchPlans(ctx, root, plans)
	invalidateWorkspaceObservation(ctx)
	if err == nil {
		for _, p := range plans {
			if p.file.Operation != "delete" {
				observeWorkspace(ctx, workspace, p.file.Path, p.after)
			}
		}
	}
	return raw, err
}

func planPatchFile(workspace string, root *os.Root, f PatchFile) (patchPlan, error) {
	p := patchPlan{file: f, mode: 0600}
	if err := validateWorkspacePath(workspace, f.Path); err != nil {
		return p, err
	}
	if err := patchPath(root, f.Path, f.Operation == "create"); err != nil {
		return p, err
	}
	info, err := root.Lstat(f.Path)
	if f.Operation == "create" {
		if !os.IsNotExist(err) {
			return p, errors.New("create target exists or is inaccessible")
		}
		p.after = []byte(f.Content)
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if !info.Mode().IsRegular() {
		return p, errors.New("patch target must be regular")
	}
	p.mode = info.Mode().Perm()
	p.before, err = readWorkspaceFile(root, ToolCall{Path: f.Path})
	if err != nil {
		return p, err
	}
	p.after = bytes.Clone(p.before)
	for i, h := range f.Hunks {
		old := []byte(h.Old)
		match := bytes.Index(p.after, old)
		if match < 0 || bytes.Contains(p.after[match+1:], old) {
			return p, fmt.Errorf("hunk %d: old context missing or ambiguous", i+1)
		}
		p.after = bytes.Replace(p.after, old, []byte(h.New), 1)
		if len(p.after) > MaxToolSourceBytes {
			return p, errors.New("patch result exceeds 4 MiB")
		}
	}
	return p, nil
}

func patchPath(root *os.Root, name string, create bool) error {
	parts := strings.Split(name, "/")
	prefix := ""
	for i, part := range parts {
		prefix = filepath.Join(prefix, part)
		info, err := root.Lstat(prefix)
		if create && os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if i < len(parts)-1 && !info.IsDir() {
			return errors.New("parent must be a directory")
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return errors.New("link/reparse path denied")
		}
	}
	return nil
}

func applyPatchPlans(ctx context.Context, root *os.Root, plans []patchPlan) ([]byte, error) {
	effects := make([]PatchEffect, len(plans))
	for i, p := range plans {
		effects[i] = PatchEffect{Path: p.file.Path, Status: "not_applied"}
	}
	var resultErr error
	for i, p := range plans {
		before := 0
		if trace := fileTrace(ctx); trace != nil {
			before = len(trace.effect.Directories)
		}
		unknown, err := applyPatchFile(ctx, root, p)
		if trace := fileTrace(ctx); trace != nil {
			effects[i].Directories = append([]string(nil), trace.effect.Directories[before:]...)
		}
		if err != nil {
			effects[i].Error, effects[i].ErrorTruncated = patchErrorText(err)
			if unknown {
				effects[i].Status = "effect_unknown"
				resultErr = errors.Join(errPatchUnknown, err)
			} else {
				resultErr = err
			}
			break
		}
		effects[i].Status = "applied"
		fileChanged(ctx, "files", "")
	}
	raw, _ := json.Marshal(effects)
	return raw, resultErr
}

func applyPatchFile(ctx context.Context, root *os.Root, p patchPlan) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := patchPath(root, p.file.Path, p.file.Operation == "create"); err != nil {
		return false, err
	}
	if p.file.Operation != "create" {
		current, err := readWorkspaceFile(root, ToolCall{Path: p.file.Path})
		if err != nil {
			return false, err
		}
		if sha256.Sum256(current) != sha256.Sum256(p.before) {
			return false, errors.New("target changed after patch preflight")
		}
	}
	if p.file.Operation == "delete" {
		if err := fileBoundary(ctx, "delete_started", p.file.Path); err != nil {
			return false, err
		}
		return false, root.Remove(p.file.Path)
	}
	if p.file.Operation == "create" {
		if err := createWorkspaceParents(ctx, root, p.file.Path); err != nil {
			return errors.Is(err, errFileUnknown), err
		}
		_, err := createWorkspaceFile(ctx, root, ToolCall{Path: p.file.Path, Content: p.after})
		return errors.Is(err, errFileUnknown), err
	}
	// Replace the directory entry, never truncate a potentially externally linked
	// inode. Sync and close the replacement before rename; no multi-file rollback.
	id, err := newID(".studio-patch-")
	if err != nil {
		return false, err
	}
	temp := filepath.Join(filepath.Dir(p.file.Path), id)
	defer root.Remove(temp)
	if _, err = createWorkspaceFile(ctx, root, ToolCall{Path: temp, Content: p.after}); err != nil {
		return errors.Is(err, errFileUnknown), err
	}
	if err = root.Chmod(temp, p.mode); err != nil {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, err
	}
	if err := fileBoundary(ctx, "rename_started", p.file.Path); err != nil {
		return false, err
	}
	err = root.Rename(temp, p.file.Path)
	return err != nil, err
}
