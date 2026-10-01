package studio

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// TokenAllocationPort is installed by Bridge with authenticated Flow commands.
// Grant acquires Flow admission before entering the supplied Studio evidence
// guard, preserving the same Flow -> Studio lock order as execution admission.
type TokenAllocationPort struct {
	Read  func(context.Context, string, budgetplan.Policy) (budgetplan.Allocation, error)
	Grant func(context.Context, budgetplan.Request, budgetplan.Assessment, func(func() error) error) (budgetplan.Grant, error)
}

func (e *AgentExecutor) superviseTokens(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult) (bool, error) {
	m, err := e.store.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return false, err
	}
	policy := m.Admission.Budget.Allocation
	if policy == nil {
		return false, nil
	}
	if !validSupervisionPorts(c) {
		return false, ErrUnavailable
	}
	observation, err := e.store.tokenObservation(ctx, c, r, false)
	if err != nil {
		if errors.Is(err, budgetplan.ErrUnknown) {
			reason, reasonErr := e.store.tokenUsageWaitReason(ctx, c.Run)
			if reasonErr != nil {
				return false, reasonErr
			}
			return false, tokenWait(reason, err)
		}
		return false, err
	}
	allocation, err := c.AllocationPort.Read(ctx, observation.Account, *policy)
	if err != nil {
		return false, err
	}
	if terminalAllocation(allocation, c.Run) {
		return e.supervisionStop(ctx, c, r, allocation)
	}
	if err := e.store.recordTokenContinuation(ctx, c, r, allocation); err != nil {
		return false, err
	}
	request := budgetplan.Request{Allocation: allocation, Observation: observation}
	request.ID = request.Identity()
	return e.applyTokenCheck(ctx, c, input, r, request)
}

func validSupervisionPorts(c LoopCommand) bool {
	return c.AllocationPort != nil && c.AllocationPort.Read != nil && c.AllocationPort.Grant != nil && c.conductor != nil
}

func terminalAllocation(a budgetplan.Allocation, run AgentRunID) bool {
	return a.SourceRun == string(run) && (a.Decision == "complete" || a.Decision == "recovery_required")
}

func (e *AgentExecutor) applyTokenCheck(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult, request budgetplan.Request) (bool, error) {
	needed, err := request.NeedsAssessment()
	if err != nil {
		return false, err
	}
	if err := e.store.recordTokenCheck(ctx, c, request, *request.Observation.Used > request.Allocation.Total); err != nil {
		return false, err
	}
	if !needed {
		return false, e.store.appendWorkBudgetCorrection(ctx, c.Run, input, request.Allocation)
	}
	// A new supervisor call requires settled effects and usage evidence.
	if err := e.admitTokenAssessment(ctx, c, request.ID); err != nil {
		return false, err
	}
	detailed, err := e.store.tokenObservation(ctx, c, r, true)
	if err != nil {
		return false, err
	}
	if detailed.Meter != request.Observation.Meter || detailed.Work != request.Observation.Work {
		return false, budgetplan.ErrStale
	}
	request.Observation = detailed
	request, err = e.store.prepareTokenAssessment(ctx, c, request)
	if err != nil {
		return false, err
	}
	assessment, err := c.conductor(ctx, request)
	if err != nil {
		return false, err
	}
	return e.applyTokenAdvice(ctx, c, input, r, request, assessment)
}

// Apply evaluated advice through Flow's fenced ledger before worker continuation.
func (e *AgentExecutor) applyTokenAdvice(ctx context.Context, c LoopCommand, input *InvocationRequest, r *LoopResult, request budgetplan.Request, assessment budgetplan.Assessment) (bool, error) {
	grant, err := e.store.grantTokens(ctx, c, r, request, assessment)
	if err != nil {
		return false, tokenGrantError(ctx, c, request, assessment, err)
	}
	if grant.Allocation.Decision == "complete" || grant.Allocation.Decision == "recovery_required" {
		return e.supervisionStop(ctx, c, r, grant.Allocation)
	}
	if err := e.store.recordTokenContinuation(ctx, c, r, grant.Allocation); err != nil {
		return false, err
	}
	return false, e.store.appendWorkBudgetCorrection(ctx, c.Run, input, grant.Allocation)
}

func tokenGrantError(ctx context.Context, c LoopCommand, request budgetplan.Request, assessment budgetplan.Assessment, cause error) error {
	if errors.Is(cause, budgetplan.ErrStale) || errors.Is(cause, budgetplan.ErrInvalid) || errors.Is(cause, budgetplan.ErrCeiling) || errors.Is(cause, ErrConflict) || errors.Is(cause, ErrUnavailable) {
		return cause
	}
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return tokenWait(tokenAllocationReconciliationWait, cause)
	}
	expected, err := budgetplan.Decide(request, assessment)
	if err != nil {
		return cause
	}
	current, err := c.AllocationPort.Read(ctx, request.Observation.Account, request.Allocation.Policy)
	if err != nil || !reflect.DeepEqual(current, expected.Allocation) {
		return cause
	}
	return tokenWait(tokenAllocationReconciliationWait, cause)
}

func appendBudgetCorrection(input *InvocationRequest, a budgetplan.Allocation) {
	if a.Correction == "" && a.Plan == "" {
		return
	}
	id := "budget-correction-" + budgetplan.Digest(a)
	for _, item := range input.Content {
		if item.ID == id {
			return
		}
	}
	input.Content = append(input.Content, InvocationContent{ID: id, Kind: "text", Role: "user", Text: "Supervisory plan for the remaining work: " + a.Plan + "\nApproach correction: " + a.Correction})
}

// A supervisor cannot manufacture a worker Role result. Flow receives a park
// with evidence and decides completion validation or a new execution for recovery.
func (e *AgentExecutor) supervisionStop(ctx context.Context, c LoopCommand, r *LoopResult, allocation budgetplan.Allocation) (bool, error) {
	var raw []byte
	if err := e.store.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		return false, err
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, err
	}
	b.Reason = "token_supervision_" + allocation.Decision
	b.TokenAssessment = allocation.Event
	if allocation.Recovery != "" {
		b.RemainingWork = allocation.Recovery + "\n" + allocation.Plan + "\n" + allocation.Correction
	}
	b.Resumable = runBudgetSettled(b)
	r.Budget, r.Outcome = &b, "budget_exhausted"
	return true, nil
}

func tokenUsage(b BudgetSummary) (*uint64, []budgetplan.Sample, error) {
	if !runBudgetSettled(b) {
		return nil, nil, budgetplan.ErrUnknown
	}
	var used uint64
	var samples []budgetplan.Sample
	for _, meter := range b.InvocationMeters {
		if meter.Purpose == "token_supervision" {
			continue
		}
		u := b.settledInvocationUsage(meter)
		charge := b.modelRetryDebit(meter.Invocation)
		if !knownTotalTokens(u.Input) || !knownTotalTokens(u.Output) {
			if charge != 0 && math.MaxUint64-used >= charge {
				used += charge
				continue
			}
			return nil, samples, budgetplan.ErrUnknown
		}
		input, output := *u.Input.Value, *u.Output.Value
		if math.MaxUint64-input < output || math.MaxUint64-used < input+output {
			return nil, samples, budgetplan.ErrUnknown
		}
		debit := max(input+output, charge)
		if math.MaxUint64-used < debit {
			return nil, samples, budgetplan.ErrUnknown
		}
		used += debit
		samples = append(samples, budgetplan.Sample{Invocation: meter.Invocation, Input: input, Output: output})
	}
	return &used, samples, nil
}

func (b BudgetSummary) modelRetryDebit(invocation string) uint64 {
	for _, charge := range b.ModelRetryCharges {
		if charge.Invocation == invocation {
			return charge.Tokens
		}
	}
	return 0
}

func (b BudgetSummary) workerRetryCharges() []modelRetryCharge {
	supervisors := make(map[string]bool)
	for _, meter := range b.InvocationMeters {
		if meter.Purpose == "token_supervision" {
			supervisors[meter.Invocation] = true
		}
	}
	var charges []modelRetryCharge
	for _, charge := range b.ModelRetryCharges {
		if !supervisors[charge.Invocation] {
			charges = append(charges, charge)
		}
	}
	return charges
}

func knownTotalTokens(m InvocationMeasure) bool {
	return m.Value != nil && m.Unit == "tokens" && m.Inclusion == "total" && m.Source != ""
}
