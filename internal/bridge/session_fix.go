package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func sessionPath(id string) string { return fmt.Sprintf("run-%x", sha256.Sum256([]byte(id))) }

func (s *developmentSession) bindFix(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	assignment, err := s.rt.root.flow.ReadFixAssignment(ctx, q)
	if err != nil {
		return b, err
	}
	history, err := s.rt.agents.store.QueryExecution(ctx, string(q.Project), 0, 1)
	if err != nil {
		return b, err
	}
	prior := sessionPredecessor(q, assignment, history.Runs)
	if prior.ID == "" {
		return b, studio.ErrConflict
	}
	b.FixPreviousLane = &prior.Lane
	m, err := s.rt.agents.store.Manifest(ctx, prior.Lane, prior.ID)
	if err != nil {
		return b, err
	}
	m, err = s.sessionContinuation(ctx, q, history.Runs, m)
	if err != nil {
		return b, err
	}
	if assignment.Mode == "original_implementer_resume" || q.ContinuationRun != "" {
		workspace, err := studio.ReadWorktreeReceipt(ctx, m.Admission.Execution.Workspace)
		if err != nil {
			return b, err
		}
		b.Development.Workspace = &workspace
		b.Execution = m.Admission.Execution
	}
	if assignment.Mode == "original_implementer_resume" || q.ContinuationRun != "" {
		b.Crew, err = s.exactSessionCrew(ctx, m)
		if err != nil {
			return b, err
		}
	} else if q.ContinuationRun == "" {
		return s.claimScratch(ctx, q, b)
	}
	return b, nil
}

func sessionPredecessor(q flow.ExecutionRequest, assignment flow.FixAssignment, runs []studio.ExecutionRun) studio.ExecutionRun {
	for _, run := range runs {
		if string(run.ID) == assignment.Lineage.PreviousRun && run.NodeRun == assignment.Lineage.PreviousNodeRun && run.Goal == string(q.Goal) && run.Task == string(q.Task) {
			return run
		}
	}
	return studio.ExecutionRun{}
}

func (s *developmentSession) sessionContinuation(ctx context.Context, q flow.ExecutionRequest, runs []studio.ExecutionRun, previous studio.RunManifest) (studio.RunManifest, error) {
	if q.ContinuationRun == "" {
		return previous, nil
	}
	for _, run := range runs {
		if run.NodeRun == q.ContinuationRun && run.Node == string(q.Node) && run.Task == string(q.Task) && run.Goal == string(q.Goal) {
			return s.rt.agents.store.Manifest(ctx, run.Lane, run.ID)
		}
	}
	return studio.RunManifest{}, studio.ErrConflict
}

func (s *developmentSession) exactSessionCrew(ctx context.Context, m studio.RunManifest) (crew.ResolveRequest, error) {
	var material crew.SnapshotMaterial
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return crew.ResolveRequest{}, err
	}
	q := crew.ResolveRequest{Project: material.Project, Revision: material.ConfigRevision, ConfigDigest: material.ConfigDigest, Profile: material.Profile.ID, Tools: material.Tools}
	snapshot, err := s.rt.root.crew.Resolve(ctx, q)
	if err != nil {
		return q, err
	}
	if snapshot.Digest() != m.Admission.CrewDigest {
		return q, studio.ErrConflict
	}
	return q, nil
}

func (s *developmentSession) claimScratch(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	path := filepath.Join(b.Execution.Scratch, sessionPath(q.RunID))
	if err := s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}}); err != nil {
		return b, err
	}
	if err := os.Mkdir(path, 0700); err != nil {
		return b, err
	}
	b.Execution.Scratch = path
	return b, nil
}
