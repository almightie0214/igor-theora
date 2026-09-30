package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type executionSourceProjection struct {
	WorkExecution, AgentRun, CheckpointState, Checkpoint, RemainingWork string
	ManifestDigest, CrewDigest                                          [32]byte
	Workspace                                                           ExecutionWorkspaceObservation
	Status, Diff, Staged, Untracked                                     string
	ProjectionComplete                                                  bool
}

// ObserveExecutionSource seals the bounded source-Run evidence selected by
// trusted Bridge composition. The resulting handle is readable through the
// existing project source path and contains no workspace or Lane path.
func (s *Store) ObserveExecutionSource(ctx context.Context, run ExecutionRun) (ExecutionWorkspaceObservation, ExecutionEvidenceReference, error) {
	workspace, state := observeExecutionWorkspaceDetails(ctx, run, time.Now().UTC())
	run.Workspace = workspace
	projection := executionSourceProjection{
		WorkExecution: run.Execution, AgentRun: string(run.ID), ManifestDigest: run.ManifestDigest,
		CrewDigest: run.CrewDigest, Workspace: run.Workspace, CheckpointState: "context_head_missing", ProjectionComplete: true,
	}
	projection.Workspace.ObservedAt = time.Time{}
	head, headErr := s.ContextHead(ctx, run.Lane, run.ID)
	if headErr == nil {
		projection.CheckpointState = "available"
		projection.ProjectionComplete = projection.ProjectionComplete && executionSourceTextComplete([]byte(head.Checkpoint)) && executionSourceTextComplete([]byte(head.RemainingWork))
		projection.Checkpoint = boundedExecutionSourceText([]byte(head.Checkpoint))
		projection.RemainingWork = boundedExecutionSourceText([]byte(head.RemainingWork))
	} else if !errors.Is(headErr, sql.ErrNoRows) {
		return workspace, ExecutionEvidenceReference{}, headErr
	}
	if run.Workspace.State == "observed_non_atomic" || run.Workspace.State == "observed_bounded" {
		projection.ProjectionComplete = projection.ProjectionComplete && executionSourceTextComplete(state.status) && executionSourceTextComplete(state.diff) && executionSourceTextComplete(state.staged) && executionSourceTextComplete(state.untracked)
		projection.Status = boundedExecutionSourceText(state.status)
		projection.Diff = boundedExecutionSourceText(state.diff)
		projection.Staged = boundedExecutionSourceText(state.staged)
		projection.Untracked = boundedExecutionSourceText(state.untracked)
	}
	raw, err := json.Marshal(projection)
	if err != nil {
		return workspace, ExecutionEvidenceReference{}, err
	}
	revision := sha256.Sum256(raw)
	ownerDigest := workspace.ContentDigest
	if ownerDigest == ([32]byte{}) {
		ownerDigest = sha256.Sum256([]byte(workspace.State))
	}
	semanticRaw, _ := json.Marshal(struct {
		WorkspaceDigest                            [32]byte
		CheckpointState, Checkpoint, RemainingWork string
		ProjectionComplete                         bool
	}{ownerDigest, projection.CheckpointState, projection.Checkpoint, projection.RemainingWork, projection.ProjectionComplete})
	semanticDigest := sha256.Sum256(semanticRaw)
	receipt, err := s.ProjectSource(ctx, ProjectSourceCommand{
		Project: run.Lane.Room.Project, Command: fmt.Sprintf("execution-evidence-%s-%x", run.ID, revision[:8]),
		Kind: "work", Lineage: "execution-" + string(run.ID), Revision: revision,
		Title: "bounded execution evidence for " + run.Execution, Metadata: map[string]string{"semantic_digest": hex.EncodeToString(semanticDigest[:]), "workspace_state": workspace.State}, Projection: raw, ProjectReadable: true, Available: true,
	})
	if err != nil {
		return workspace, ExecutionEvidenceReference{}, err
	}
	return workspace, ExecutionEvidenceReference{Owner: "studio", Kind: "source_run_evidence", Reference: receipt.Source, State: workspace.State, Excerpt: executionSourceExcerpt(projection), Digest: semanticDigest, ProjectionDigest: sha256.Sum256(raw), Size: len(raw), Available: true}, nil
}

// ExecutionSourceReference reads the already sealed source evidence without
// reopening its workspace. Polling uses this before final apply re-observes it.
func (s *Store) ExecutionSourceReference(ctx context.Context, run ExecutionRun) (ExecutionEvidenceReference, error) {
	var source string
	var revision, projectionDigest, metadata, projection []byte
	var size int
	err := s.db.QueryRowContext(ctx, `SELECT s.source_id,s.revision,s.projection_digest,length(s.projection),s.metadata,s.projection
 FROM studio_project_sources s JOIN studio_project_source_heads h ON h.source_id=s.source_id
	WHERE h.project=? AND h.kind='work' AND h.lineage=? AND h.state='available'`, run.Lane.Room.Project, "execution-"+string(run.ID)).Scan(&source, &revision, &projectionDigest, &size, &metadata, &projection)
	if err != nil {
		return ExecutionEvidenceReference{}, err
	}
	if len(revision) != sha256.Size || len(projectionDigest) != sha256.Size {
		return ExecutionEvidenceReference{}, ErrConflict
	}
	var values map[string]string
	if json.Unmarshal(metadata, &values) != nil {
		return ExecutionEvidenceReference{}, ErrConflict
	}
	content, err := hex.DecodeString(values["semantic_digest"])
	if err != nil || len(content) != sha256.Size {
		return ExecutionEvidenceReference{}, ErrConflict
	}
	var decoded executionSourceProjection
	if json.Unmarshal(projection, &decoded) != nil {
		return ExecutionEvidenceReference{}, ErrConflict
	}
	ref := ExecutionEvidenceReference{Owner: "studio", Kind: "source_run_evidence", Reference: source, State: values["workspace_state"], Excerpt: executionSourceExcerpt(decoded), Size: size, Available: true}
	copy(ref.Digest[:], content)
	copy(ref.ProjectionDigest[:], projectionDigest)
	return ref, nil
}

func executionSourceExcerpt(source executionSourceProjection) string {
	raw, _ := json.Marshal(struct {
		Workspace                                          ExecutionWorkspaceObservation
		CheckpointState, Checkpoint, RemainingWork, Status string
		ProjectionComplete                                 bool
	}{source.Workspace, source.CheckpointState, boundedExecutionSourceInline(source.Checkpoint, 1200), boundedExecutionSourceInline(source.RemainingWork, 400), boundedExecutionSourceInline(source.Status, 1200), source.ProjectionComplete})
	return boundedExecutionSourceInline(string(raw), 4096)
}

func boundedExecutionSourceInline(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return strings.ToValidUTF8(value[:limit], "�") + "…"
}

func boundedExecutionSourceText(raw []byte) string {
	const limit = 512 << 10
	if len(raw) > limit {
		raw = raw[:limit]
	}
	return strings.ToValidUTF8(string(raw), "�")
}

func executionSourceTextComplete(raw []byte) bool { return len(raw) <= 512<<10 }
