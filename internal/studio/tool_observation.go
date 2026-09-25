package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
)

func (s *Store) executeFileTool(ctx context.Context, m RunManifest, c ToolCall) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.Tool == "source.read" {
		return s.toolSource(ctx, c)
	}
	if c.Tool == "context.search" {
		result, err := s.ResolveProjectSources(ctx, ProjectSourceQuery{Project: m.Admission.Lane.Room.Project, Run: m.ID, Query: c.Query, Limit: c.Limit})
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}
	if review := m.Admission.Review; review != nil {
		return reviewerToolSource(ctx, m.Admission.Execution.Workspace, review.Tree, c)
	}
	if c.Tool == "workspace.patch" {
		return patchWorkspace(ctx, m.Admission.Execution.Workspace, c.Files)
	}
	return observedWorkspaceTool(ctx, m.Admission.Execution.Workspace, c)
}

type observationKey struct{}
type workspaceObservation struct {
	workspace, path string
	digest          [32]byte
	content         []byte // Complete bounded bytes; returned ranges are never proof of authority.
}

// One disposable bounded entry per native executor, not a persistent authority
// table. Every observation is revalidated from bytes, never from mtime/size.
func withWorkspaceObservation(ctx context.Context) context.Context {
	return context.WithValue(ctx, observationKey{}, &workspaceObservation{})
}

func invalidateWorkspaceObservation(ctx context.Context) {
	if o, ok := ctx.Value(observationKey{}).(*workspaceObservation); ok {
		*o = workspaceObservation{}
	}
}

func observeWorkspace(ctx context.Context, workspace, path string, data []byte) []byte {
	o, ok := ctx.Value(observationKey{}).(*workspaceObservation)
	if !ok {
		return data
	}
	workspace = filepath.Clean(workspace)
	digest := sha256.Sum256(data)
	if o.workspace == workspace && o.path == path && o.digest == digest {
		return bytes.Clone(o.content)
	}
	*o = workspaceObservation{workspace: workspace, path: path, digest: digest, content: bytes.Clone(data)}
	return data
}

func observedWorkspaceTool(ctx context.Context, workspace string, c ToolCall) ([]byte, error) {
	if c.Tool != "workspace.read" {
		data, err := workspaceTool(workspace, c)
		if err == nil {
			observeWorkspace(ctx, workspace, c.Path, data)
		} else {
			invalidateWorkspaceObservation(ctx)
		}
		return data, err
	}
	full := c
	full.Offset, full.Limit = 0, 0
	data, err := workspaceTool(workspace, full)
	if err != nil {
		invalidateWorkspaceObservation(ctx)
		return nil, err
	}
	data = observeWorkspace(ctx, workspace, c.Path, data)
	if c.Offset > len(data) {
		return nil, ErrConflict
	}
	end := len(data)
	if c.Limit > 0 {
		end = c.Offset + min(c.Limit, len(data)-c.Offset)
	}
	return data[c.Offset:end], nil
}
