package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"slices"
)

func loadTaskRecoverySnapshot(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (GoalBundle, WorkflowSpecification, error) {
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
	g := lineageTask(s.Bundle, q.Task).Workflow
	return s.Bundle, g, err
}

// A fresh execution copies the authored unfinished closure at its current work
// boundary. Accepted ancestors and their exact artifact inputs remain retained;
// recovery does not invent a new workflow template or discard earlier proof.
func buildTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g WorkflowSpecification, digest [32]byte, noSend bool) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(digest[:]), Source: q.WorkUnit, WorkflowRun: g.WorkflowRun, TaskState: TaskActive, ReplaceReason: "task_completion_restart"}
	closure, err := taskCompletionClosure(ctx, tx, q, g, noSend)
	if err != nil {
		return b, p, err
	}
	p.ReplaceUnits = closure
	ids := make(map[WorkID]WorkID)
	// Put the next work first for the recovery receipt; all other identities
	// derive deterministically from the original node, independently of order.
	for _, id := range append([]WorkID{q.WorkUnit}, closure...) {
		if ids[id] != "" || id != q.WorkUnit && restartAnalysisNode(g, id, q.RunID) {
			continue
		}
		ids[id] = WorkID(p.Identity + "/" + string(id))
		binding, _ := developmentBinding(g, id)
		state := WorkPending
		if binding.Stage == DevelopmentPublish {
			state = WorkParked
		}
		p.AddUnits = append(p.AddUnits, DevelopmentExpansionWork{ID: ids[id], Stage: binding.Stage, Round: binding.Round, BranchID: binding.BranchID, State: state, EffectState: "settled"})
	}
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID == q.Task {
			graph := &next.Tasks[i].Workflow
			successorRecoveryWork(graph, g, ids)
			restartContextFamilies(graph, g, ids, p.Identity)

			graph.Requirements = append(graph.Requirements, successorRecoveryDependencies(g, q.WorkUnit, ids, closure)...)
			for j, id := range graph.Required {
				if ids[id] != "" {
					graph.Required[j] = ids[id]
				}
			}
			p.Required = graph.Required
		}
	}
	next = canonicalBundle(next)
	return next, p, ValidateBundle(next.Project, next)
}

// Only a fresh Task completion restart starts a new context family. Normalize
// the original work before replacing IDs so implicit purposes keep their groups.
func restartContextFamilies(next *WorkflowSpecification, prior WorkflowSpecification, ids map[WorkID]WorkID, identity string) {
	keys := make(map[WorkID]string)
	for _, unit := range registeredSpecification(prior, prior.WorkflowRun).Units {
		if id := ids[unit.ID]; id != "" && unit.ContextKey != "" {
			digest := sha256.Sum256([]byte(identity + "/" + unit.ContextKey))
			keys[id] = hex.EncodeToString(digest[:])
		}
	}
	for i := range next.Units {
		if key := keys[next.Units[i].ID]; key != "" {
			next.Units[i].ContextKey = key
		}
	}
}

func successorRecoveryWork(next *WorkflowSpecification, prior WorkflowSpecification, ids map[WorkID]WorkID) {
	for _, original := range prior.Units {
		if id := ids[original.ID]; id != "" {
			original.SourceWork = original.ID
			original.ID, original.Key = id, WorkKey(id)
			next.Units = append(next.Units, original)
		}
	}
	if next.Development == nil {
		return
	}
	for i, binding := range next.Development.Units {
		if id := ids[binding.ID]; id != "" {
			next.Development.Units[i].Retired = true
			binding.ID = id
			binding.Retired = false
			next.Development.Units = append(next.Development.Units, binding)
		}
	}
}

func successorRecoveryDependencies(g WorkflowSpecification, source WorkID, ids map[WorkID]WorkID, retired []WorkID) []WorkDependency {
	var out []WorkDependency
	for _, edge := range g.Requirements {
		if ids[edge.To] == "" {
			continue
		}
		edge.To = ids[edge.To]
		if ids[edge.From] != "" {
			edge.From = ids[edge.From]
		} else if edge.Kind != Consumes {
			edge.To = ids[source]
			if slices.Contains(retired, edge.From) && edge.Kind == RequiresSuccess {
				edge.Kind = RequiresTerminal
			}
		}
		if !slices.Contains(out, edge) {
			out = append(out, edge)
		}
	}
	if g.Development == nil {
		// The prior generic closure is retained as terminal history. Its leaves
		// precede the replacement work without satisfying its success criterion.
		for _, leaf := range g.Required {
			if ids[leaf] != "" {
				out = append(out, WorkDependency{From: leaf, To: ids[source], Kind: RequiresTerminal})
			}
		}
	}
	return out
}

// New fixed material belongs to new registered work. Replace only the source's
// dependent closure; retained accepted ancestors and independent siblings keep
// their original registrations and current executions.
func registerMaterialSuccessors(g *WorkflowSpecification, source WorkID, identity string) (WorkID, []WorkID) {
	prior := *g
	closure := []WorkID{source}
	for i := 0; i < len(closure); i++ {
		for _, d := range prior.Requirements {
			if d.From == closure[i] && !slices.Contains(closure, d.To) {
				closure = append(closure, d.To)
			}
		}
	}
	ids := make(map[WorkID]WorkID, len(closure))
	for _, id := range closure {
		ids[id] = WorkID(identity + "/" + string(id))
	}
	g.Development = canonicalDevelopment(g.Development)
	successorRecoveryWork(g, prior, ids)
	g.Requirements = append(g.Requirements, successorRecoveryDependencies(prior, source, ids, closure)...)
	for i, id := range g.Required {
		if ids[id] != "" {
			g.Required[i] = ids[id]
		}
	}
	return ids[source], closure
}
