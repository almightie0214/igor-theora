package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func agentResultCommand(q flow.ExecutionRequest, manifests ...studio.RunManifest) flow.SettleCommand {
	c := flow.SettleCommand{Project: q.Project, CommandID: "agent-settle-" + q.RunID, ResultID: "agent-result-" + q.RunID, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ReplayClass: q.ReplayClass}
	if len(manifests) == 0 {
		return c
	}
	m := manifests[0]
	var material crew.SnapshotMaterial
	if json.Unmarshal(m.Admission.Crew, &material) != nil || material.Agent.ID == "" || material.ConfigRevision == 0 || material.ConfigDigest == (crew.Digest{}) {
		return c
	}
	c.AgentRun, c.AssignedAgent = string(m.ID), string(material.Agent.ID)
	c.ManifestDigest, c.CrewRevision, c.CrewDigest = m.Digest, material.ConfigRevision, [32]byte(material.ConfigDigest)
	return c
}

// Missing accounting/settlement evidence is unknown, not a successful empty Run.
// Only the immutable Flow claim supplies the epoch/token and replay classification.
func normalizeAgentResult(q flow.ExecutionRequest, m studio.RunManifest, r studio.LoopResult, b AgentBinding, executeErr error) (flow.SettleCommand, error) {
	c := agentResultCommand(q, m)
	if r.Run != m.ID || r.ManifestDigest != m.Digest {
		return c, studio.ErrConflict
	}
	c.Class, c.EffectState = "parked", "settled"
	c.Reason = r.Outcome
	checkpoint, err := json.Marshal(agentWorkCheckpoint(r))
	if err != nil {
		return c, err
	}
	c.Checkpoint = checkpoint
	c.RemainingWork = "resume admitted work after reconciliation or correction"
	if r.Budget != nil {
		raw, err := json.Marshal(struct {
			Reference, Identity, ApprovalReference string
			CheckpointRun                          studio.AgentRunID
			InputTokens, OutputTokens              uint64
			ReasoningTokens, CostMicros            *uint64
			Unsettled                              bool
		}{"studio-run:" + string(r.Run) + "/budget", r.Budget.Identity, r.Budget.ApprovalReference, r.Budget.CheckpointRun, r.Budget.InputTokens, r.Budget.OutputTokens, r.Budget.ReasoningTokens, r.Budget.CostMicros, unsettledAgentResult(r)})
		if err != nil {
			return c, err
		}
		c.BudgetEvidence = string(raw)
		c.RemainingWork = r.Budget.RemainingWork
	}
	if r.Progress.Action == "investigate" && strings.TrimSpace(r.Progress.Report) != "" {
		c.RemainingWork = r.Progress.Report
	}
	normalizeAccountUnavailable(&c, r)
	if unsettledAgentResult(r) || slices.Contains([]string{"effect_unknown", "interrupted", "cancelled"}, r.Outcome) {
		c.Class, c.EffectState = "effect_unknown", "unknown"
		return c, nil
	}
	if executeErr != nil {
		return c, nil
	}
	switch r.Outcome {
	case "budget_exhausted":
		c.Class = "budget_exhausted"
		c.TokenAssessment = r.Budget.TokenAssessment
	case "completed":
		return agentSuccessResult(c, q, r, b)
	}
	return c, nil
}

func agentCallObservations(operations []studio.CallOperationEvidence) []flow.ExecutionCallObservation {
	out := make([]flow.ExecutionCallObservation, 0, len(operations))
	for _, operation := range operations {
		out = append(out, flow.ExecutionCallObservation{
			AgentRun: string(operation.AgentRun), Invocation: operation.Invocation, Dispatch: operation.Dispatch,
			Provider: operation.Route.Provider, Group: operation.Route.Group, Account: string(operation.Account), Model: operation.Route.Model,
			Purpose: operation.Purpose, State: operation.Outcome, Reference: operation.Reference, EvidenceDigest: operation.Digest,
		})
	}
	return out
}

func normalizeAccountUnavailable(c *flow.SettleCommand, r studio.LoopResult) {
	if r.Outcome != "account_unavailable" {
		return
	}
	c.Reason = "cancelled"
	if strings.TrimSpace(c.RemainingWork) == "" {
		c.RemainingWork = "review account blockers and explicitly request Task execution"
	}
}

func unsettledAgentResult(r studio.LoopResult) bool {
	if r.Budget == nil || len(r.Budget.Unsettled) > 0 || len(r.Budget.UnsettledEffects) > 0 || len(r.Budget.CostUnsettled) > 0 || len(r.Budget.ReasoningUnsettled) > 0 {
		return true
	}
	return false
}

// Flow resumes work, whereas a zero-step Run's Progress only describes that
// attempt. Select inherited work without changing its origin in BudgetEvidence.
func agentWorkCheckpoint(r studio.LoopResult) studio.ProgressCheckpoint {
	if r.Progress.Step != 0 || r.Budget == nil || r.Budget.CheckpointRun == "" {
		return r.Progress
	}
	return r.Budget.Checkpoint
}

func agentSuccessResult(c flow.SettleCommand, q flow.ExecutionRequest, r studio.LoopResult, b AgentBinding) (flow.SettleCommand, error) {
	if r.Output == nil || b.Output.Name == "" || b.Outcome == "" {
		return c, studio.ErrConflict
	}
	raw, err := json.Marshal(r.Output)
	if err != nil {
		return c, err
	}
	if sha256.Sum256(raw) != r.OutputDigest {
		return c, studio.ErrConflict
	}
	if r.Output.Stop != nil {
		stop := r.Output.Stop
		c.Reason, c.RemainingWork = "work_blocked", strings.Join(stop.Remaining, "\n")
		c.Stop = &flow.WorkStop{Reason: stop.Reason, Completed: slices.Clone(stop.Completed), Remaining: slices.Clone(stop.Remaining), Evidence: slices.Clone(stop.Evidence), ResumeCondition: stop.ResumeCondition, NextAction: stop.NextAction}
		if report := stop.MissingPrerequisite; report != nil {
			if b.Development != nil && b.Development.Stage == flow.DevelopmentImplement {
				c.Reason = "missing_prerequisite"
				c.Prerequisite = &flow.MissingPrerequisite{Summary: r.Output.Summary, Reason: report.Reason, Resume: report.Resume}
				c.Stop.MissingPrerequisite = c.Prerequisite
			}
		}
		return c, nil
	}
	// Flow lineage accepts only existing project-scoped Artifact IDs.
	// Studio's exact external reference stays in the canonical payload.
	sources := []string{}
	seen := map[string]bool{}
	for _, input := range q.Inputs {
		if !seen[input.ID] {
			sources = append(sources, input.ID)
			seen[input.ID] = true
		}
	}
	c.Class, c.Outcome = "success", b.Outcome
	c.Outputs = []flow.ArtifactOutput{{Port: b.Output.Name, Type: b.Output.Type, Payload: raw, Digest: r.OutputDigest, Sources: sources}}
	return c, nil
}
