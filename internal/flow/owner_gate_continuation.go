package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
)

// OwnerGateSource is an observation of the current stopped Gate, including when
// its operation already settled or approval stopped before an operation existed.
// Bridge binds physical owner evidence; only Flow selects the workflow source.
type OwnerGateSource struct {
	Request       ExecutionRequest
	Material      ClaimMaterial
	Result        SettleCommand
	ResultDigest  [32]byte
	Revision      GraphRevision
	ResumeCommand string
}

type ContinueOwnerGateCommand struct {
	Project                     ProjectKey
	CommandID, SourceRun        string
	ExpectedRevision            GraphRevision
	ResultDigest, ReceiptDigest [32]byte
	Gate                        ReviewGateReference
	Outcome                     string
	Cancelled                   bool
	ResumeCommand               string
}

type OwnerGateContinuationReceipt struct {
	SourceRun string
	Revision  GraphRevision
	Prepare   NodeID
	Replayed  bool
}

// QueryOwnerGateSources uses Flow's current node/result binding. An operation
// collection alone would lose a stopped Gate as soon as its receipt settled.
func (r Root) QueryOwnerGateSources(ctx context.Context, project ProjectKey) (out []OwnerGateSource, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		ids, err := ownerGateSources(ctx, tx, project)
		if err != nil {
			return err
		}
		for _, id := range ids {
			source, err := readOwnerGateSource(ctx, tx, project, id)
			if err != nil {
				return err
			}
			out = append(out, source)
		}
		return nil
	})
	return out, err
}

func ownerGateSources(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id FROM flow_runs r
 JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision AND n.id=r.node_id
 JOIN flow_graphs g ON g.project=t.project AND g.id=t.graph_id AND g.revision=t.graph_revision
 WHERE r.project=? AND r.state='suspended' AND n.state='parked'
 AND r.id=(SELECT x.id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY x.graph_revision DESC,x.ordinal DESC LIMIT 1)
 AND EXISTS(SELECT 1 FROM json_each(g.definition,'$.Development.Nodes') b
 WHERE json_extract(b.value,'$.ID')=r.node_id AND json_extract(b.value,'$.Stage')=? AND NOT json_extract(b.value,'$.Retired'))
 ORDER BY r.id`, project, DevelopmentGate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func readOwnerGateSource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (OwnerGateSource, error) {
	var out OwnerGateSource
	source, err := readGateRecoverySource(ctx, tx, project, run)
	if err != nil {
		return out, err
	}
	out.Request, out.Material, out.ResultDigest = source.Request, source.Material, source.ResultDigest
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT result FROM flow_runs WHERE project=? AND id=?`, project, run).Scan(&raw); err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out.Result); err != nil {
		return out, err
	}
	_, graph, _, err := loadDevelopmentSnapshot(ctx, tx, source.Request, 1)
	if err != nil {
		return out, err
	}
	out.Revision = graph.Revision
	wake, err := readExecutionWake(ctx, tx, project, run)
	if err == nil {
		out.ResumeCommand = wake.CommandID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	return out, nil
}

// ContinueOwnerGate consumes verified owner evidence after effect confirmation.
// It creates a fresh logical attempt with the same semantic round and budget.
// Neither original Run results nor accepted implementation artifacts are edited.
// Outcome and Cancelled are trusted Studio facts, never public request fields.
// New checks require a current task execution request; completed receipt replay
// and physical confirmation stay automatic at their existing owner boundaries.
func (r Root) ContinueOwnerGate(ctx context.Context, c ContinueOwnerGateCommand) (out OwnerGateContinuationReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("owner_gate_continuation", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if found {
			out.Replayed = true
			return nil
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		source, err := readOwnerGateSource(ctx, tx, c.Project, c.SourceRun)
		if err != nil {
			return err
		}
		if err = validateOwnerGateContinuation(ctx, tx, source, c); err != nil {
			return err
		}
		out, err = installOwnerGateContinuation(ctx, tx, source, c, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(source.Request.Task), c.SourceRun, digest, out)
	})
	return out, err
}

func validateOwnerGateContinuation(ctx context.Context, tx *sql.Tx, source OwnerGateSource, c ContinueOwnerGateCommand) error {
	if c.Outcome != "operational_failure" && c.Outcome != "not_started" {
		return ErrResumeDenied
	}
	if source.ResultDigest != c.ResultDigest || c.ResultDigest == [32]byte{} || source.Revision != c.ExpectedRevision {
		return ErrStaleRun
	}
	result := source.Result
	if result.Class == "budget_exhausted" || result.Reason == "gate_repair_required" || result.Stop != nil || result.Outcome != "" {
		return ErrResumeDenied
	}
	if result.Class != "parked" && result.Class != "effect_unknown" {
		return ErrResumeDenied
	}
	q := source.Request
	if _, _, err := ownerContinuationAdmission(ctx, tx, q.Project, q.Goal, q.Task); err != nil {
		return err
	}
	if c.ResumeCommand == "" || c.ResumeCommand != source.ResumeCommand {
		return ErrExecutionResumeBlocked
	}
	return validateOwnerGateReceipt(ctx, tx, source, c)
}

func validateOwnerGateReceipt(ctx context.Context, tx *sql.Tx, source OwnerGateSource, c ContinueOwnerGateCommand) error {
	operation, err := readExecutionOperationSource(ctx, tx, c.Project, c.SourceRun, "gate")
	if errors.Is(err, sql.ErrNoRows) {
		// A sealed approval wait proves no Gate execution was requested. No fake
		// operation or physical receipt is manufactured for this N/A boundary.
		if ownerGateNotStarted(source, c) {
			return ownerGateEffectsSettled(ctx, tx, source.Request)
		}
		return ErrResumeDenied
	}
	if err != nil {
		return err
	}
	if operation.Operation.State != "settled" {
		return ErrIntegrationReconciliationRequired
	}
	if ownerGateReservedNotStarted(source, operation, c) {
		return ownerGateEffectsSettled(ctx, tx, source.Request)
	}
	if c.ReceiptDigest == [32]byte{} {
		return ErrIntegrationReconciliationRequired
	}
	var digest []byte
	if err = tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='gate'`, c.Project, c.SourceRun).Scan(&digest); err != nil {
		return err
	}
	if !equalDigest(digest, c.ReceiptDigest) || c.Outcome != "operational_failure" || c.Gate.Path == "" || c.Gate.Digest != c.ReceiptDigest {
		return ErrInvalidResult
	}
	return ownerGateEffectsSettled(ctx, tx, source.Request)
}

// The operation reader authenticates the original claim. Only the typed result
// produced by that same claim can prove the reserved Gate never started. The
// Bridge has just observed no Studio intent/receipt; absence alone is insufficient.
func ownerGateReservedNotStarted(source OwnerGateSource, operation ExecutionOperationSource, c ContinueOwnerGateCommand) bool {
	result, q := source.Result, operation.Request
	if c.Outcome != "not_started" || c.ReceiptDigest != [32]byte{} || c.Gate != (ReviewGateReference{}) {
		return false
	}
	if result.Class != "parked" || result.EffectState != "settled" || result.Reason != "gate_not_started" {
		return false
	}
	return result.Project == q.Project && result.RunID == q.RunID && result.Epoch == q.Epoch &&
		result.ClaimToken == q.ClaimToken && operation.ResultDigest == source.ResultDigest
}

func ownerGateNotStarted(source OwnerGateSource, c ContinueOwnerGateCommand) bool {
	return c.Outcome == "not_started" && source.Result.Class == "parked" && source.Result.EffectState == "settled" &&
		(source.Result.Reason == "gate_approval" || source.Result.Reason == "executor_preflight_failed") && c.ReceiptDigest == [32]byte{} && c.Gate == (ReviewGateReference{})
}

func ownerGateEffectsSettled(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	unknown, err := unresolvedCalls(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, q.Project, q.RunID).Scan(&pending); err != nil {
		return err
	}
	if unknown || pending != 0 {
		return ErrIntegrationReconciliationRequired
	}
	return nil
}

func installOwnerGateContinuation(ctx context.Context, tx *sql.Tx, source OwnerGateSource, c ContinueOwnerGateCommand, capacity int) (OwnerGateContinuationReceipt, error) {
	var out OwnerGateContinuationReceipt
	q := source.Request
	bundle, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return out, err
	}
	q.ExecutionGraph = graph.Revision
	next, plan, err := planOwnerGateContinuation(bundle, graph, snapshot, source)
	if err != nil {
		return out, err
	}
	if err = releaseOwnerGateReservation(ctx, tx, q, graph); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM flow_slots WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='quarantined'`, q.Project, q.RunID, q.Epoch, q.ClaimToken); err != nil {
		return out, err
	}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err = settleProjections(ctx, tx, q, capacity); err != nil {
		return out, err
	}
	return OwnerGateContinuationReceipt{SourceRun: c.SourceRun, Revision: lineageTask(next, q.Task).Graph.Revision, Prepare: plan.AddNodes[0].ID}, nil
}

func releaseOwnerGateReservation(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) error {
	if q.Integration == nil {
		return ErrIntegrationSettlement
	}
	entry := *q.Integration
	if err := tx.QueryRowContext(ctx, `SELECT reserved FROM flow_integration_queue WHERE identity=? AND project=? AND graph_id=? AND prepare_node=?`, entry.Identity, q.Project, g.Revision.ID, entry.Prepare).Scan(&entry.Reserved); err != nil {
		return err
	}
	var unknownIntent bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_integration_intents i
 LEFT JOIN flow_integration_settlements s ON s.intent=i.identity WHERE i.reservation=? AND s.intent IS NULL)`, entry.Identity).Scan(&unknownIntent); err != nil {
		return err
	}
	if unknownIntent {
		return ErrIntegrationReconciliationRequired
	}
	// Only this source's operation was confirmed above and only its stopped
	// descendants are replaced. Other Runs keep their resource/call holds; the
	// scheduler checks collisions when admitting the fresh Prepare. Unrelated
	// active investigations must not turn settlement into a graph-wide barrier.
	if entry.Reserved {
		return persistIntegrationReservationSettlement(ctx, tx, q.Project, entry, q.RunID, IntegrationReservationReceipt{Reservation: entry.Identity, Released: true})
	}
	var source string
	if err := tx.QueryRowContext(ctx, `SELECT source_run FROM flow_integration_releases WHERE reservation=?`, entry.Identity).Scan(&source); err != nil {
		return err
	}
	if source != q.RunID {
		return ErrIntegrationSettlement
	}
	return nil
}

func planOwnerGateContinuation(b GoalBundle, g ExecutionGraph, s DevelopmentExpansionSnapshot, source OwnerGateSource) (GoalBundle, DevelopmentExpansionPlan, error) {
	q := source.Request
	binding, ok := developmentBinding(g, q.Node)
	if !ok || binding.Retired || binding.Stage != DevelopmentGate || q.Integration == nil {
		return b, DevelopmentExpansionPlan{}, ErrResumeDenied
	}
	identity := commandDigest("owner_gate_attempt", struct {
		Project ProjectKey
		Run     string
		Result  [32]byte
	}{q.Project, q.RunID, source.ResultDigest})
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(identity[:]), Source: q.Node, ResultDigest: source.ResultDigest,
		Template: s.Template, ExpectedRevision: g.Revision, SnapshotDigest: developmentSnapshotDigest(s), NextRevision: g.Revision.Revision + 1,
		TaskState: TaskActive, ReplaceReason: "owner_gate_continuation"}
	var err error
	p.ReplaceNodes, err = ownerGateReplacements(s, binding)
	if err != nil {
		return b, p, err
	}
	p.AddNodes, p.AddEdges, err = ownerGateAttemptNodes(p.Identity, binding)
	if err != nil {
		return b, p, err
	}
	p.CompletionNodes = developmentCompletion(s.CompletionNodes, p.ReplaceNodes, p.AddNodes[len(p.AddNodes)-1].ID)
	prerequisites := ownerGatePrerequisites(g, binding, p.ReplaceNodes, q.Integration.Prepare)
	if err = validateIntegrationReentryClosure(g, p, binding, prerequisites); err != nil {
		return b, p, err
	}
	for _, edge := range prerequisites {
		edge.To = p.AddNodes[0].ID
		p.AddEdges = append(p.AddEdges, edge)
	}
	inputs, err := conflictRepairBindings(g, p, "", q.Integration.Prepare)
	if err != nil {
		return b, p, err
	}
	next, err := buildDevelopmentRevision(b, g, q.Task, DevelopmentExpansionApplication{Plan: p, Bindings: inputs}, nil)
	return next, p, err
}

func ownerGateReplacements(s DevelopmentExpansionSnapshot, source DevelopmentNodeBinding) ([]NodeID, error) {
	var out []NodeID
	for _, n := range s.Nodes {
		if n.BranchID != source.BranchID || n.Round != source.Round || !integrationStage(n.Stage) {
			continue
		}
		if n.State != NodePending && n.State != NodeParked {
			continue
		}
		if n.ID != source.ID && n.EffectState != "settled" {
			return nil, ErrIntegrationReconciliationRequired
		}
		out = append(out, n.ID)
	}
	if !slices.Contains(out, source.ID) {
		return nil, ErrResumeDenied
	}
	return out, nil
}

func ownerGateAttemptNodes(identity string, source DevelopmentNodeBinding) ([]DevelopmentExpansionNode, []Edge, error) {
	stages, outcomes, err := developmentWorkflowPath(DevelopmentPrepare)
	if err != nil {
		return nil, nil, err
	}
	var nodes []DevelopmentExpansionNode
	var edges []Edge
	for i, stage := range stages {
		n := DevelopmentExpansionNode{ID: NodeID(identity + "/" + string(stage)), Stage: stage, Round: source.Round, BranchID: source.BranchID, State: NodePending, EffectState: "settled"}
		if i == len(stages)-1 {
			n.State = NodeParked
		}
		if i > 0 {
			edges = append(edges, Edge{From: nodes[i-1].ID, To: n.ID, Kind: OnOutcome, Outcome: string(outcomes[i-1])})
		}
		nodes = append(nodes, n)
	}
	return nodes, edges, nil
}

// Reuse every external prerequisite of the actual source path. The predecessor
// source need not succeed for a new attempt; no incoming dependency is discarded.
func ownerGatePrerequisites(g ExecutionGraph, source DevelopmentNodeBinding, replaced []NodeID, prepare NodeID) []Edge {
	var out []Edge
	for _, edge := range g.Edges {
		if edge.Kind == Consumes || edge.To != prepare && !slices.Contains(replaced, edge.To) {
			continue
		}
		from, managed := developmentBinding(g, edge.From)
		if managed && from.BranchID == source.BranchID && from.Round == source.Round && integrationStage(from.Stage) {
			continue
		}
		if !slices.Contains(out, edge) {
			out = append(out, edge)
		}
	}
	return out
}
