package incident

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// ConflictFlow is the typed command/query boundary supplied by trusted
// composition. It has no dispatch, graph-write, Git, or supervisor authority.
// flow.Root satisfies it; a remote adapter must preserve these same identities.
type ConflictFlow interface {
	QueryIntegrationConflicts(context.Context, flow.ProjectKey, bool) ([]flow.IntegrationConflictNotification, error)
	QueryBundle(context.Context, flow.ProjectKey, flow.GoalID, uint64) (flow.GoalBundle, error)
	RequestConflictAnalysis(context.Context, flow.RequestConflictAnalysisCommand) (flow.ConflictAnalysisReceipt, error)
	QueryConflictAnalysis(context.Context, flow.ProjectKey, string) (flow.ConflictAnalysisQuery, error)
}

var _ ConflictFlow = flow.Root{}

// Reconcile consumes durable notifications then resumes local requests, including
// requests whose Flow acknowledgment preceded a lost admission response. Rejection
// leaves the original request intact and visible as an error, not a process-health
// failure. Independent incidents still advance. Flow alone owns admission/retries.
func (s *ConflictIncidents) Reconcile(ctx context.Context, peer ConflictFlow, project flow.ProjectKey) error {
	notifications, err := peer.QueryIntegrationConflicts(ctx, project, false)
	if err != nil {
		return err
	}
	var failures []error
	for _, n := range notifications {
		if err := s.accept(ctx, project, n); err != nil {
			// Do not dispatch persisted work after evidence/consumer binding conflict.
			return fmt.Errorf("accept conflict %s: %w", n.Identity, err)
		}
	}
	sources, err := s.sources(ctx, project)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if err := s.request(ctx, peer, project, source); err != nil {
			failures = append(failures, fmt.Errorf("analyze conflict %s: %w", source, err))
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) sources(ctx context.Context, project flow.ProjectKey) ([]string, error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	rows, err := s.db.QueryContext(ctx, "SELECT source FROM maestro_conflict_incidents WHERE project=? ORDER BY source", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, err
		}
		out = append(out, source)
	}
	return out, rows.Err()
}

func (s *ConflictIncidents) request(ctx context.Context, peer ConflictFlow, project flow.ProjectKey, source string) error {
	item, err := s.Query(ctx, project, source)
	if err != nil {
		return err
	}
	if item.Analysis != nil {
		return nil
	}
	if item.Command == nil {
		command, err := analysisCommand(ctx, peer, item)
		if err != nil {
			return err
		}
		item, err = s.sealCommand(ctx, command)
		if err != nil {
			return err
		}
	}
	receipt, err := peer.RequestConflictAnalysis(ctx, *item.Command)
	if err != nil {
		return err
	}
	return s.sealAnalysis(ctx, item, receipt)
}

func analysisCommand(ctx context.Context, peer ConflictFlow, item ConflictIncident) (flow.RequestConflictAnalysisCommand, error) {
	n := item.Source
	b, err := peer.QueryBundle(ctx, n.Project, n.Goal, 0)
	if err != nil {
		return flow.RequestConflictAnalysisCommand{}, err
	}
	if b.Project != n.Project || b.ID != n.Goal {
		return flow.RequestConflictAnalysisCommand{}, ErrConflictIncident
	}
	for _, task := range b.Tasks {
		if task.ID != n.Task {
			continue
		}
		if task.Graph.Development == nil || task.Graph.Development.ConflictAnalysis == nil {
			break
		}
		return flow.RequestConflictAnalysisCommand{
			Project: n.Project, Goal: n.Goal, Task: n.Task,
			CommandID: item.Identity + "/analysis", Incident: item.Identity,
			Notification: n.Identity, SourceRevision: n.Revision,
			ExpectedRevision: task.Graph.Revision,
			BudgetReference:  task.Graph.Development.ConflictAnalysis.BudgetReference,
		}, nil
	}
	return flow.RequestConflictAnalysisCommand{}, flow.ErrConflictAnalysis
}

// ObserveAnalysis reads only Flow's current accepted result. It does not resolve
// an incident: proposal validation and bounded repair decisions are separate.
func (s *ConflictIncidents) ObserveAnalysis(ctx context.Context, peer ConflictFlow, project flow.ProjectKey, source string) (flow.ConflictAnalysisQuery, error) {
	item, err := s.Query(ctx, project, source)
	if err != nil {
		return flow.ConflictAnalysisQuery{}, err
	}
	if item.Analysis == nil {
		return flow.ConflictAnalysisQuery{}, flow.ErrNotFound
	}
	out, err := peer.QueryConflictAnalysis(ctx, project, source)
	if err != nil {
		return flow.ConflictAnalysisQuery{}, err
	}
	if out.Receipt != *item.Analysis {
		return flow.ConflictAnalysisQuery{}, ErrConflictIncident
	}
	return out, nil
}
