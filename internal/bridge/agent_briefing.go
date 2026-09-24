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
	f, err := a.root.flow.QueryExecution(ctx, q.Project, q.Goal, 0, 500)
	if err != nil {
		return nil, err
	}
	c, crewErr := a.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
	s, err := a.store.QueryExecutionRuns(ctx, string(q.Project), []string{q.RunID}, 0, studio.MaxQueryEntries)
	if err != nil {
		return nil, err
	}
	for i := range s.Runs {
		if s.Runs[i].ID == manifest.ID && s.Runs[i].NodeRun == q.RunID {
			s.Runs[i].Workspace = a.store.ObserveExecutionWorkspace(ctx, s.Runs[i])
		}
	}
	if err = studio.RefreshExecutionRevision(&s); err != nil {
		return nil, err
	}
	previous := a.previousBriefingRevisions(ctx, manifest)
	projection := ExecutionProjection{ObservedAt: time.Now().UTC()}
	projection.Flow = projectionPartAt(f, nil, f.Revision, previous["flow"], f.ObservedAt)
	projection.Crew = projectionPart(c, crewErr, projectionDigest(c), previous["crew"])
	projection.Studio = projectionPartAt(s, nil, s.Revision, previous["studio"], s.ObservedAt)
	projection.Maestro = a.queryMaestro(ctx, q.Project, previous["maestro"])
	briefings := composeExecutionBriefings(projection)
	for i := range briefings {
		brief := briefings[i]
		if brief.Run != q.RunID || brief.AgentRun != manifest.ID {
			continue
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
	return nil, studio.ErrConflict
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
	return brief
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
		ownerID := strings.HasPrefix(item.ID, "protected-context-") || strings.HasSuffix(item.ID, "-owner-briefing")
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
