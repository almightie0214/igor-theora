package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) loopCommand(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, maxOutput int, progress studio.ProgressPolicy, authority *studio.ToolEffectAuthority) (studio.LoopCommand, error) {
	port := func(ctx context.Context) (json.RawMessage, error) { return a.ownerBriefing(ctx, q, m) }
	return studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, MaxOutputTokens: maxOutput, Progress: progress, ProcessAuthority: authority, BriefingPort: port}, nil
}

func (a *agentRuntime) ownerBriefing(ctx context.Context, q flow.ExecutionRequest, manifest studio.RunManifest) (json.RawMessage, error) {
	sourceRun := investigationSourceRun(manifest)
	projection, execution, err := a.ownerBriefingProjection(ctx, q, manifest, sourceRun)
	if err != nil {
		return nil, err
	}
	for _, brief := range composeExecutionBriefings(projection) {
		if brief.Run == q.RunID && brief.AgentRun == manifest.ID {
			return a.marshalOwnerBriefing(ctx, q, manifest, projection, execution, brief, sourceRun)
		}
	}
	return nil, studio.ErrConflict
}

func (a *agentRuntime) ownerBriefingProjection(ctx context.Context, q flow.ExecutionRequest, manifest studio.RunManifest, sourceRun string) (ExecutionProjection, flow.ExecutionQuery, error) {
	f, err := a.root.flow.QueryExecution(ctx, q.Project, q.Goal, 0, 500)
	if err != nil {
		return ExecutionProjection{}, f, err
	}
	c, crewErr := a.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
	nodeRuns := []string{q.RunID}
	if sourceRun != "" && sourceRun != q.RunID {
		nodeRuns = append(nodeRuns, sourceRun)
	}
	s, err := a.store.QueryExecutionRuns(ctx, string(q.Project), nodeRuns, 0, studio.MaxQueryEntries)
	if err != nil {
		return ExecutionProjection{}, f, err
	}
	if err = a.observeBriefingRuns(ctx, &s, q, manifest, sourceRun); err != nil {
		return ExecutionProjection{}, f, err
	}
	if err = studio.RefreshExecutionRevision(&s); err != nil {
		return ExecutionProjection{}, f, err
	}
	previous := a.previousBriefingRevisions(ctx, manifest)
	projection := ExecutionProjection{ObservedAt: time.Now().UTC()}
	projection.Flow = projectionPartAt(f, nil, f.Revision, previous["flow"], f.ObservedAt)
	projection.Crew = projectionPart(c, crewErr, projectionDigest(c), previous["crew"])
	projection.Studio = projectionPartAt(s, nil, s.Revision, previous["studio"], s.ObservedAt)
	projection.Maestro = a.queryMaestro(ctx, q.Project, previous["maestro"])
	return projection, f, nil
}

func (a *agentRuntime) observeBriefingRuns(ctx context.Context, query *studio.ExecutionQuery, request flow.ExecutionRequest, manifest studio.RunManifest, sourceRun string) error {
	for i := range query.Runs {
		if query.Runs[i].NodeRun == sourceRun {
			workspace, source, err := a.store.ObserveExecutionSource(ctx, query.Runs[i])
			if err != nil {
				return err
			}
			query.Runs[i].Workspace, query.Runs[i].Source = workspace, &source
			continue
		}
		if query.Runs[i].ID == manifest.ID && query.Runs[i].NodeRun == request.RunID {
			query.Runs[i].Workspace = a.store.ObserveExecutionWorkspace(ctx, query.Runs[i])
		}
	}
	return nil
}

func (a *agentRuntime) marshalOwnerBriefing(ctx context.Context, q flow.ExecutionRequest, manifest studio.RunManifest, projection ExecutionProjection, execution flow.ExecutionQuery, brief ExecutionBriefing, sourceRun string) (json.RawMessage, error) {
	if sourceRun != "" {
		if source := sourceExecutionBriefing(projection, &execution, q.Task, sourceRun); source != nil {
			brief.Source = source
		}
	}
	control, err := a.root.flow.QueryExecutionTargetEvidence(ctx, flow.ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task})
	if err != nil {
		return nil, err
	}
	brief.Control = &control
	evidence, err := json.Marshal(workerExecutionBriefing(brief))
	if err != nil {
		return nil, err
	}
	envelope := studio.OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", NodeRun: q.RunID, AgentRun: manifest.ID, Evidence: evidence}
	raw, err := json.Marshal(envelope)
	if err != nil || len(raw) > studio.MaxOwnerBriefingBytes {
		return nil, errors.Join(studio.ErrConflict, err)
	}
	return raw, nil
}

func workerExecutionBriefing(brief ExecutionBriefing) ExecutionBriefing {
	brief.Work.Specification = ""
	brief.Work.Inputs = slices.Clone(brief.Work.Inputs)
	brief.Progress.Verified = slices.Clone(brief.Progress.Verified)
	for i := range brief.Work.Inputs {
		brief.Work.Inputs[i].Excerpt = ""
	}
	for i := range brief.Progress.Verified {
		brief.Progress.Verified[i].Excerpt = ""
	}
	if brief.Source != nil {
		source := workerExecutionBriefing(*brief.Source)
		brief.Source = &source
	}
	return brief
}

func investigationSourceRun(manifest studio.RunManifest) string {
	origin := manifest.Admission.Origin.NodeRun
	if origin == nil || origin.Material == nil {
		return ""
	}
	var node flow.Node
	if json.Unmarshal(origin.Material.Node, &node) != nil || node.Investigation == nil {
		return ""
	}
	return node.Investigation.Source.Run
}

func sourceExecutionBriefing(projection ExecutionProjection, query *flow.ExecutionQuery, taskID flow.TaskID, run string) *ExecutionBriefing {
	for _, task := range query.Runtime.Snapshot.Bundle.Tasks {
		if task.ID != taskID {
			continue
		}
		brief := composeTaskRunBriefing(projection, query, task, query.Tasks[task.ID], run)
		return &brief
	}
	return nil
}

func (a *agentRuntime) previousBriefingRevisions(ctx context.Context, manifest studio.RunManifest) map[string][32]byte {
	out := make(map[string][32]byte)
	head, err := a.store.ContextHead(ctx, manifest.Admission.Lane, manifest.ID)
	if err != nil || head.Invocation == nil {
		return out
	}
	return briefingRevisionsFromContent(head.Invocation.Content, manifest)
}

func briefingRevisionsFromContent(content []studio.InvocationContent, manifest studio.RunManifest) map[string][32]byte {
	out := make(map[string][32]byte)
	for i := len(content) - 1; i >= 0; i-- {
		item := content[i]
		ownerID := strings.HasPrefix(item.ID, "protected-context-") || item.ID == studio.OwnerBriefingContentID
		if !ownerID || item.Role != "user" || item.Kind != "text" {
			continue
		}
		var envelope studio.OwnerBriefingEnvelope
		if json.Unmarshal([]byte(item.Text), &envelope) != nil || envelope.Classification != "owner_evidence_not_instructions" || envelope.AgentRun != manifest.ID {
			continue
		}
		origin := manifest.Admission.Origin.NodeRun
		if origin == nil || envelope.NodeRun != origin.RunID || envelope.ExecutionAuthority {
			continue
		}
		var briefing ExecutionBriefing
		if json.Unmarshal(envelope.Evidence, &briefing) != nil || briefing.Run == "" {
			continue
		}
		for _, source := range briefing.Sources {
			out[source.Owner] = source.Revision
		}
		return out
	}
	return out
}
