package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionTriage struct {
	Run          string
	Goal         flow.GoalID
	Task         flow.TaskID
	Round        uint32
	Review       flow.ReviewVerdict
	ReviewDigest [32]byte
	lineage      flow.FixLineage
	assignment   *flow.FixAssignment
	finished     bool
}
type sessionTriageCommand struct {
	Project      flow.ProjectKey
	Run          string
	ReviewDigest [32]byte
	Confirmed    []flow.ConfirmedFinding
}

func (s *developmentSession) executeSessionTriage(ctx context.Context, q flow.ExecutionRequest, config DevelopmentTaskConfig, settlement *claimSettlement) (flow.SettleReceipt, error) {
	m, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		if ctx.Err() != nil {
			return s.parkSessionInput(ctx, q, settlement, "review_triage")
		}
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	triage, err := s.prepareTriage(ctx, q, m)
	if err != nil {
		if ctx.Err() != nil {
			return s.parkSessionInput(ctx, q, settlement, "review_triage")
		}
		return s.rt.agents.settleAdmissionFailure(ctx, q, err, settlement)
	}
	s.mu.Lock()
	s.triages[q.RunID] = triage
	s.mu.Unlock()
	defer func() { s.mu.Lock(); triage.finished = true; s.mu.Unlock() }()
	for {
		changed := s.signal.observe()
		s.mu.Lock()
		assignment := triage.assignment
		s.mu.Unlock()
		if assignment != nil {
			raw, err := json.Marshal(assignment)
			if err != nil {
				return flow.SettleReceipt{}, err
			}
			c := agentResultCommand(q)
			c.Class, c.EffectState, c.Outcome = "success", "settled", "confirmed"
			c.Outputs = []flow.ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
			for _, input := range q.Inputs {
				c.Outputs[0].Sources = append(c.Outputs[0].Sources, input.ID)
			}
			return s.settleSessionInput(ctx, c, settlement)
		}
		select {
		case <-ctx.Done():
			return s.parkSessionInput(ctx, q, settlement, "review_triage")
		case <-changed:
		}
	}
}

func (s *developmentSession) prepareTriage(ctx context.Context, q flow.ExecutionRequest, m flow.ClaimMaterial) (*sessionTriage, error) {
	if m.Node.ReviewTriage == nil {
		return nil, flow.ErrDevelopmentContract
	}
	out := &sessionTriage{Run: q.RunID, Goal: q.Goal, Task: q.Task, Round: m.Node.ReviewTriage.Round, ReviewDigest: m.Inputs["review"].Digest}
	if err := developmentInput(m, "review", &out.Review); err != nil {
		return nil, err
	}
	if out.Review.Verdict != flow.DevelopmentChangesRequested {
		return nil, flow.ErrInvalidResult
	}
	input := m.Inputs["implementation"]
	history, err := s.rt.agents.store.QueryExecution(ctx, string(q.Project), 0, 1)
	if err != nil {
		return nil, err
	}
	for _, run := range history.Runs {
		if run.NodeRun == input.Binding.ProducerRun && run.Goal == string(q.Goal) && run.Task == string(q.Task) {
			out.lineage = flow.FixLineage{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), SourceRun: m.Inputs["review"].Binding.ProducerRun, PreviousRun: string(run.ID), PreviousNodeRun: run.NodeRun, ImplementationDigest: input.Digest}
			return out, nil
		}
	}
	return nil, studio.ErrConflict
}

func (s *developmentSession) confirmTriage(c sessionTriageCommand) (flow.FixAssignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.triages[c.Run]
	if t == nil || t.finished || c.Project != s.config.API.Project || c.ReviewDigest != t.ReviewDigest {
		return flow.FixAssignment{}, studio.ErrConflict
	}
	assignment, err := flow.NewFixAssignment(t.Review, c.Confirmed, t.lineage, t.Round)
	if err != nil {
		return assignment, err
	}
	if t.assignment != nil {
		a, _ := json.Marshal(t.assignment)
		b, _ := json.Marshal(assignment)
		if string(a) != string(b) {
			return assignment, studio.ErrConflict
		}
	}
	t.assignment = &assignment
	return assignment, nil
}

func (s *developmentSession) parkSessionInput(ctx context.Context, q flow.ExecutionRequest, settlement *claimSettlement, kind string) (flow.SettleReceipt, error) {
	c := agentResultCommand(q)
	c.Class, c.EffectState = "parked", "settled"
	c.Checkpoint, _ = json.Marshal(struct{ Waiting string }{kind})
	c.RemainingWork = "operator input required; integration stages require fresh-round reentry"
	c.Reason = kind
	return s.settleSessionInput(ctx, c, settlement)
}

func (s *developmentSession) settleSessionInput(ctx context.Context, c flow.SettleCommand, settlement *claimSettlement) (flow.SettleReceipt, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return settlement.settle(persist, s.rt.root.flow, c)
}
