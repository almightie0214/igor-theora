package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Retired results close original occupancy only. This path never binds current
// Crew, takes over a claim, resumes a Session or invokes an executor.
func (a *agentRuntime) observeRetiredResults(ctx context.Context, project flow.ProjectKey) error {
	requests, err := a.root.flow.PendingRetiredExecutionRequests(ctx, project)
	if err != nil {
		return err
	}
	for _, q := range requests {
		if a.dispatchActive(q) {
			continue
		}
		m, err := a.store.WorkExecutionManifest(ctx, string(project), q.RunID)
		if unavailableRetiredEvidence(err) {
			continue
		}
		if err != nil {
			return err
		}
		c, found, err := a.retiredResultObservation(ctx, q, m)
		if unavailableRetiredEvidence(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if _, err = a.root.flow.ObserveExecution(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

// Invalid retained evidence cannot release its original fence, and cannot gate
// unrelated current admission. Database and context errors still propagate.
func unavailableRetiredEvidence(err error) bool {
	var syntax *json.SyntaxError
	var value *json.UnmarshalTypeError
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, studio.ErrConflict) || errors.As(err, &syntax) || errors.As(err, &value)
}

func (a *agentRuntime) retiredResultObservation(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest) (flow.SettleCommand, bool, error) {
	if !matchesRetiredOrigin(q, m.Admission.Origin.WorkExecution) {
		return flow.SettleCommand{}, false, studio.ErrConflict
	}
	r, found, err := a.store.CompletedLoop(ctx, m)
	if err != nil || !found {
		return flow.SettleCommand{}, false, err
	}
	// Successful development submissions require additional owner-sealed effects.
	// A loop submission alone cannot reconstruct their final Flow result.
	if r.Outcome == "completed" || r.Budget == nil {
		return flow.SettleCommand{}, false, nil
	}
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil {
		return c, false, err
	}
	operations, err := a.store.CallOperationEvidenceForRun(ctx, m.Admission.Lane, m.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	c.Calls = agentCallObservations(operations)
	return c, true, nil
}

func matchesRetiredOrigin(q flow.ExecutionRequest, o *studio.WorkExecutionRequest) bool {
	return o != nil && o.Project == string(q.Project) && o.Goal == string(q.Goal) && o.Task == string(q.Task) && o.WorkflowRun == q.WorkflowRun && o.WorkUnit == string(q.WorkUnit) && o.RunID == q.RunID && o.Epoch == q.Epoch && o.ClaimToken == q.ClaimToken
}
