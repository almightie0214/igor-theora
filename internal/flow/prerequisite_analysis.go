package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type PrerequisiteRequest struct {
	Project           ProjectKey
	CommandID, Source string
}

func fmtIntent(b GoalBundle, task TaskID) string {
	return fmt.Sprintf("%x", TaskIntentDigest(b, lineageTask(b, task)))
}

func (r Root) QueryPrerequisites(ctx context.Context, project ProjectKey) (out []PrerequisiteQuery, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT source FROM flow_prerequisites WHERE project=? ORDER BY source`, project)
		if e != nil {
			return e
		}
		var ids []string
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
			ids = append(ids, id)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		for _, id := range ids {
			item, e := readPrerequisite(ctx, tx, project, id)
			if e != nil {
				return e
			}
			if e = readPrerequisiteProposal(ctx, tx, &item); e != nil {
				return e
			}
			out = append(out, item)
		}
		return nil
	})
	return
}

func readPrerequisiteProposal(ctx context.Context, tx *sql.Tx, out *PrerequisiteQuery) error {
	if out.Analysis == nil {
		return nil
	}
	var state NodeState
	n := out.Source
	err := tx.QueryRowContext(ctx, `SELECT n.state,COALESCE(n.accepted_run_id,'') FROM flow_nodes n JOIN flow_tasks t ON t.project=n.project AND t.graph_id=n.graph_id AND t.graph_revision=n.graph_revision WHERE t.project=? AND t.id=? AND n.id=?`, n.Project, n.Task, out.Analysis.Node).Scan(&state, &out.AcceptedRun)
	if err != nil {
		return err
	}
	if state != NodeSucceeded {
		return readPrerequisiteRedesign(ctx, tx, out, state)
	}
	outputs, err := readRunArtifacts(ctx, tx, n.Project, out.AcceptedRun)
	if err != nil {
		return err
	}
	a, err := readClaimArtifact(ctx, tx, n.Project, outputs["repair_proposal"])
	if err != nil {
		return err
	}
	out.Proposal = &a
	return readPrerequisiteAdmission(ctx, tx, out)
}

// Registration history is immutable. A redesigned accepted Run can have a newer
// admission; expose that exact historical definition, never an arbitrary latest.
func readPrerequisiteAdmission(ctx context.Context, tx *sql.Tx, out *PrerequisiteQuery) error {
	n := out.Source
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT r.graph_id,r.graph_revision,g.schema_version,g.content_digest FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision WHERE r.project=? AND r.id=? AND r.node_id=? AND r.state='succeeded' AND g.goal_id=? AND g.task_id=?`, n.Project, out.AcceptedRun, out.Analysis.Node, n.Goal, n.Task).Scan(&out.AcceptedRevision.ID, &out.AcceptedRevision.Revision, &out.AcceptedRevision.SchemaVersion, &digest)
	if err != nil {
		return err
	}
	if len(digest) != 32 {
		return ErrPrerequisite
	}
	copy(out.AcceptedRevision.ContentDigest[:], digest)
	return nil
}

func (r Root) RequestPrerequisiteAnalysis(ctx context.Context, c PrerequisiteRequest) (out PrerequisiteReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("prerequisite_analysis", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		item, e := readPrerequisite(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if item.Analysis != nil {
			out = *item.Analysis
			return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		out, e = registerPrerequisiteAnalysis(ctx, tx, item.Source, r.store.runtime.policy.Capacity)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_prerequisites SET analysis=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

func registerPrerequisiteAnalysis(ctx context.Context, tx *sql.Tx, n PrerequisiteSource, capacity int) (out PrerequisiteReceipt, err error) {
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, Node: n.Node, RunID: n.Run}
	b, g, s, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return out, err
	}
	if err = prerequisitePolicy(ctx, tx, b, g, q); err != nil {
		return out, err
	}
	if err = prerequisiteSourceEffects(ctx, tx, q, g, s); err != nil {
		return out, err
	}
	if TaskIntentDigest(b, lineageTask(b, n.Task)) != n.Intent {
		return out, ErrPrerequisite
	}
	id := NodeID(n.Run + "/prerequisite-analysis")
	p := g.Development.ConflictAnalysis
	definition := Node{ID: id, Key: NodeKey(id), ExecutorKey: p.ExecutorKey, Policy: &p.Retry, Outcomes: []string{"analyzed"}, Outputs: []Port{{Name: "repair_proposal", Type: "repair_proposal", Version: 1}}, PrerequisiteAnalysis: &PrerequisiteAnalysisMaterial{Source: n, ExpectedRevision: g.Revision}}
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID != n.Task {
			continue
		}
		graph := &next.Tasks[i].Graph
		graph.Nodes = append(graph.Nodes, definition)
		graph.Edges = append(graph.Edges, Edge{From: id, To: n.Node, Kind: RequiresSuccess})
		graph.Revision.Revision++
	}
	next.Graph.Revision++
	next = canonicalBundle(next)
	if err = ValidateBundle(n.Project, next); err != nil {
		return out, err
	}
	plan := DevelopmentExpansionPlan{Identity: string(id), Source: n.Node, NextRevision: g.Revision.Revision + 1, ExpectedRevision: g.Revision, TaskState: TaskActive, AddNodes: []DevelopmentExpansionNode{{ID: id, State: NodePending}}}
	q.ExecutionGraph = g.Revision
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err = settleProjections(ctx, tx, q, capacity); err != nil {
		return out, err
	}
	return PrerequisiteReceipt{Source: n.Run, Node: id, Revision: lineageTask(next, n.Task).Graph.Revision}, nil
}

func prerequisiteDesignPayload(a ClaimArtifact) (PrerequisiteDesign, error) {
	var envelope struct {
		Prerequisite *PrerequisiteDesign `json:"prerequisite"`
	}
	if err := json.Unmarshal(a.Payload, &envelope); err != nil {
		return PrerequisiteDesign{}, err
	}
	if envelope.Prerequisite == nil {
		return PrerequisiteDesign{}, ErrPrerequisite
	}
	return *envelope.Prerequisite, nil
}
