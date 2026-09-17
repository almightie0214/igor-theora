package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var ErrConflictAnalysis = errors.New("conflict_analysis_admission_rejected")

// ConflictAnalysisPolicy is pinned by trusted graph publication. MaxAnalyses is
// a Task admission budget, not an Agent step cap. Missing policy denies analysis.
type ConflictAnalysisPolicy struct {
	InvestigateStops bool
	ExecutorKey      string
	BudgetReference  string
	MaxAnalyses      uint32
	Retry            RetryPolicy
}

// RequestConflictAnalysisCommand is Maestro's scoped request, not a Run or Tool
// grant. SourceRevision is immutable; ExpectedRevision fences the current graph.
type RequestConflictAnalysisCommand struct {
	Project                           ProjectKey
	Goal                              GoalID
	Task                              TaskID
	CommandID, Notification, Incident string
	SourceRevision, ExpectedRevision  GraphRevision
	BudgetReference                   string
}

type ConflictAnalysisMaterial struct {
	Source                    IntegrationConflictNotification
	Incident, BudgetReference string
	ExpectedRevision          GraphRevision
}

// Receipt identifies the installed Node. QueryRuntime exposes its progress and
// accepted output bindings; QueryConflictAnalysis returns the accepted payload.
type ConflictAnalysisReceipt struct {
	Notification string
	Node         NodeID
	Revision     GraphRevision
}

// RequestConflictAnalysis atomically installs one analysis Node, Publish waiting
// edges, revision/projections, outbox ack and command receipt. It never dispatches
// a model; only ordinary Claim/Dispatch may start the installed executor.
func (r Root) RequestConflictAnalysis(ctx context.Context, c RequestConflictAnalysisCommand) (ConflictAnalysisReceipt, error) {
	var out ConflictAnalysisReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	for _, value := range []string{string(c.Goal), string(c.Task), c.Notification, c.Incident, c.BudgetReference} {
		if !validIntegrationKey(value) {
			return out, ErrConflictAnalysis
		}
	}
	digest := commandDigest("conflict_analysis", c)
	semantic := c
	semantic.CommandID = ""
	admissionDigest := commandDigest("conflict_analysis_admission", semantic)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		found, err = loadConflictAnalysis(ctx, tx, c, admissionDigest, &out)
		if err != nil {
			return err
		}
		if !found {
			if r.store.runtime.epoch == 0 {
				return ErrRuntimeUnavailable
			}
			out, err = admitConflictAnalysis(ctx, tx, c, admissionDigest, r.store.runtime.policy.Capacity)
			if err != nil {
				return err
			}
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(out.Node), "", digest, out)
	})
	if err != nil {
		return ConflictAnalysisReceipt{}, err
	}
	return out, nil
}

func loadConflictAnalysis(ctx context.Context, tx *sql.Tx, c RequestConflictAnalysisCommand, digest [32]byte, out *ConflictAnalysisReceipt) (bool, error) {
	var stored, raw []byte
	err := tx.QueryRowContext(ctx, "SELECT digest,evidence FROM flow_conflict_analyses WHERE project=? AND identity=?", c.Project, c.Notification).Scan(&stored, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !equalDigest(stored, digest) {
		return false, ErrIdempotencyConflict
	}
	return true, json.Unmarshal(raw, out)
}

func admitConflictAnalysis(ctx context.Context, tx *sql.Tx, c RequestConflictAnalysisCommand, digest [32]byte, capacity int) (ConflictAnalysisReceipt, error) {
	var out ConflictAnalysisReceipt
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_integration_conflicts WHERE project=? AND identity=?", c.Project, c.Notification).Scan(&raw); err != nil {
		return out, err
	}
	var n IntegrationConflictNotification
	if err := json.Unmarshal(raw, &n); err != nil {
		return out, err
	}
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, Node: n.Node, RunID: n.RunID}
	b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return out, err
	}
	if err := validateConflictAnalysisAdmission(ctx, tx, c, n, g, snapshot); err != nil {
		return out, err
	}
	idDigest := commandDigest("conflict_analysis_node", []string{string(c.Project), n.Identity})
	id := NodeID(hex.EncodeToString(idDigest[:]) + "/analysis")
	next, err := buildConflictAnalysisRevision(b, c, n, id)
	if err != nil {
		return out, err
	}
	q.ExecutionGraph = g.Revision
	plan := DevelopmentExpansionPlan{Identity: string(id), Source: n.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, TaskState: TaskActive, AddNodes: []DevelopmentExpansionNode{{ID: id, State: NodePending}}}
	if err := persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err := settleProjections(ctx, tx, q, capacity); err != nil {
		return out, err
	}
	if err := persistConflictReceipt(ctx, tx, IntegrationConflictReceipt{Identity: n.Identity, Revision: n.Revision, Incident: c.Incident}); err != nil {
		return out, err
	}
	out = ConflictAnalysisReceipt{Notification: n.Identity, Node: id, Revision: lineageTask(next, c.Task).Graph.Revision}
	_, err = tx.ExecContext(ctx, "INSERT INTO flow_conflict_analyses(identity,project,task_id,digest,evidence) VALUES(?,?,?,?,?)", n.Identity, c.Project, c.Task, digest[:], canonicalJSON(out))
	return out, err
}
