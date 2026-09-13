package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// ConflictRepairFacts contains current Flow-owned observations, not a repair
// decision or an execution grant. Studio/Crew observations are composed outside
// this read transaction and all Flow fences are checked again on application.
type ConflictRepairFacts struct {
	Source                           IntegrationConflictNotification
	Revision                         GraphRevision
	Policy                           *ConflictRepairPolicy
	Scope                            ExecutionScopeReceipt
	ExecutionPolicy                  ExecutionPolicyReceipt
	Implementation                   ClaimArtifact
	Target                           ClaimArtifact
	WithinScope                      bool
	EffectsSettled                   bool
	RemainingRepairs                 uint32
	IntentDigest, SourceIntentDigest [32]byte
}

func (r Root) QueryConflictRepairFacts(ctx context.Context, project ProjectKey, notification string) (out ConflictRepairFacts, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(project, notification); err != nil {
		return out, err
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	return loadConflictRepairFacts(ctx, tx, project, notification)
}

func loadConflictRepairFacts(ctx context.Context, tx *sql.Tx, project ProjectKey, notification string) (out ConflictRepairFacts, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_integration_conflicts WHERE project=? AND identity=?`, project, notification).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out.Source); err != nil {
		return out, err
	}
	n := out.Source
	if n.Project != project || n.Identity != notification {
		return out, ErrConflictRepair
	}
	bundle, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, ExecutionRequest{Project: project, Goal: n.Goal, Task: n.Task}, 1)
	if err != nil {
		return out, err
	}
	out.Revision, out.Policy = graph.Revision, graph.Development.ConflictRepair
	out.IntentDigest = TaskIntentDigest(bundle, lineageTask(bundle, n.Task))
	out.SourceIntentDigest, err = repairSourceIntent(ctx, tx, n)
	if err != nil {
		return out, err
	}
	out.Implementation, err = repairImplementation(ctx, tx, n)
	if err != nil {
		return out, err
	}
	out.Target, err = repairSourceInput(ctx, tx, n, "target")
	if err != nil {
		return out, err
	}
	out.EffectsSettled, err = repairEffectsCurrent(ctx, tx, n, graph, snapshot)
	if err != nil {
		return out, err
	}
	if err = loadRepairScope(ctx, tx, &out); err != nil {
		return out, err
	}
	if err = loadRepairCountBudget(ctx, tx, graph, &out); err != nil {
		return out, err
	}
	return out, nil
}

func loadRepairCountBudget(ctx context.Context, tx *sql.Tx, graph ExecutionGraph, out *ConflictRepairFacts) error {
	if out.Policy != nil {
		var used uint64
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_conflict_repairs WHERE project=? AND task_id=?`, out.Source.Project, out.Source.Task).Scan(&used)
		if err != nil {
			return err
		}
		out.Policy.Allowed = slices.Clone(out.Policy.Allowed)
		if used < uint64(out.Policy.MaxRepairs) {
			out.RemainingRepairs = out.Policy.MaxRepairs - uint32(used)
		}
		binding, ok := developmentBinding(graph, out.Source.Node)
		if !ok || binding.Round >= graph.Development.Policy.MaxRounds {
			out.RemainingRepairs = 0
		} else {
			out.RemainingRepairs = min(out.RemainingRepairs, graph.Development.Policy.MaxRounds-binding.Round)
		}
	}
	return nil
}

func repairSourceIntent(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification) ([32]byte, error) {
	var raw, digest []byte
	err := tx.QueryRowContext(ctx, `SELECT g.definition,g.content_digest FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.task_graph_id AND g.revision=r.task_graph_revision WHERE r.project=? AND r.id=? AND r.node_id=?`, n.Project, n.RunID, n.Node).Scan(&raw, &digest)
	if err != nil {
		return [32]byte{}, err
	}
	var bundle GoalBundle
	if err = json.Unmarshal(raw, &bundle); err != nil {
		return [32]byte{}, err
	}
	if bundle.Project != n.Project || bundle.ID != n.Goal || !equalDigest(digest, canonicalBundle(bundle).Graph.ContentDigest) {
		return [32]byte{}, ErrConflictRepair
	}
	task := lineageTask(bundle, n.Task)
	if task.ID != n.Task {
		return [32]byte{}, ErrConflictRepair
	}
	return TaskIntentDigest(bundle, task), nil
}

func loadRepairScope(ctx context.Context, tx *sql.Tx, out *ConflictRepairFacts) error {
	var err error
	out.Scope, err = loadExecutionScope(ctx, tx, out.Source.Project)
	if err != nil {
		return err
	}
	out.WithinScope = slices.Contains(out.Scope.Members, ScopeTaskRef{Goal: out.Source.Goal, Task: out.Source.Task})
	out.ExecutionPolicy, err = loadExecutionPolicy(ctx, tx, out.Source.Project, 0)
	return err
}

func repairEffectsCurrent(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification, graph ExecutionGraph, snapshot DevelopmentExpansionSnapshot) (bool, error) {
	if n.EffectState != "settled" {
		return false, nil
	}
	if err := validateAnalysisSource(n, graph, snapshot); err != nil {
		if errors.Is(err, ErrConflictAnalysis) {
			return false, nil
		}
		return false, err
	}
	if err := validateAnalysisEffects(ctx, tx, n, graph); err != nil {
		if errors.Is(err, ErrConflictAnalysis) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// ConflictRepairReceiptFor permits receipt recovery before rechecking external
// observations. An already-applied command cannot be repeated as a fresh effect
// merely because its approval expired or the current head subsequently moved.
func (r Root) ConflictRepairReceiptFor(ctx context.Context, c ConflictRepairCommand) (out ConflictRepairReceipt, found bool, err error) {
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	if err = validateRepairCommand(c); err != nil {
		return out, false, err
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, false, err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback()
	found, err = loadCommandReceipt(ctx, tx, c.Project, c.CommandID, commandDigest("conflict_repair", c), &out)
	return
}
