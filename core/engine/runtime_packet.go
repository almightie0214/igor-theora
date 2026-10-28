package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) addRuntimePacket(ctx context.Context, a *attemptState, role string, spec *agent.Spec) {
	if (role != "implementer" && role != "reviewer") || a.stage == "design_review" {
		return
	}
	observation := e.runtimePacket(ctx, a)
	spec.Packet += observation
	if spec.Prior != nil {
		spec.RoundMessage += observation
	}
}

// The observation uses the running process identity, not the checkout or installed file.
func (e *Engine) runtimePacket(ctx context.Context, a *attemptState) string {
	if !e.deps.TheoraRules {
		return ""
	}
	revision := e.deps.Revision()
	var out strings.Builder
	fmt.Fprintf(&out, "\n# Engine revision\n\nBinaryRevision: %s\n", revision)
	edges, err := e.deps.Store.Edges(ctx, a.task.GoalID)
	if err != nil {
		fmt.Fprintf(&out, "Direct dependencies: unknown (lookup failed: %v)\n", err)
		return out.String()
	}
	for _, edge := range edges {
		if edge.GoalID != a.task.GoalID || edge.To != a.task.ID {
			continue
		}
		ref := graph.TaskRef{GoalID: edge.SourceGoal(), ID: edge.From}
		task, err := e.deps.Store.Task(ctx, ref)
		if err != nil {
			fmt.Fprintf(&out, "- %s/%s: merged_commit unknown; unknown (lookup failed: %v)\n", ref.GoalID, ref.ID, err)
			continue
		}
		fmt.Fprintf(&out, "- %s/%s: merged_commit %s; %s\n", ref.GoalID, ref.ID, task.MergedCommit, e.runtimeContains(ctx, revision, task.MergedCommit))
	}
	return out.String()
}

func (e *Engine) runtimeContains(ctx context.Context, revision, commit string) string {
	if len(revision) != 40 || !fullObjectID(revision) || len(commit) != 40 || !fullObjectID(commit) {
		return "unknown"
	}
	for _, id := range []string{revision, commit} {
		exists, err := e.deps.Git.CommitExists(ctx, id)
		if err != nil || !exists {
			return "unknown"
		}
	}
	included, err := e.deps.Git.IsAncestor(ctx, commit, revision)
	if err != nil {
		return "unknown"
	}
	if included {
		return "included"
	}
	return "not_included"
}
