package flow

import (
	"errors"
)

type DevelopmentStage string
type DevelopmentOutcome string

const (
	DevelopmentImplement DevelopmentStage = "implement"
	DevelopmentFinalize  DevelopmentStage = "finalize_implementation"
	DevelopmentPrepare   DevelopmentStage = "prepare_integration"
	DevelopmentGate      DevelopmentStage = "structural_gate"
	DevelopmentReview    DevelopmentStage = "review"
	DevelopmentFix       DevelopmentStage = "fix"
	DevelopmentPublish   DevelopmentStage = "publish_integration"
)

const (
	DevelopmentSubmitted        DevelopmentOutcome = "submitted"
	DevelopmentFinalized        DevelopmentOutcome = "finalized"
	DevelopmentClean            DevelopmentOutcome = "clean"
	DevelopmentConflict         DevelopmentOutcome = "conflict"
	DevelopmentGatePassed       DevelopmentOutcome = "gate_passed"
	DevelopmentGateViolation    DevelopmentOutcome = "gate_violation"
	DevelopmentReviewPassed     DevelopmentOutcome = "pass"
	DevelopmentChangesRequested DevelopmentOutcome = "changes_requested"
	DevelopmentRefConfirmed     DevelopmentOutcome = "ref_confirmed"
	DevelopmentHeadChanged      DevelopmentOutcome = "head_changed"
	DevelopmentMainFallback     DevelopmentOutcome = "main_fallback"
)

var ErrDevelopmentContract = errors.New("invalid_development_contract")

// DevelopmentStageContract uses Flow's existing required, single-bound ports.
// Result ports contain outcome evidence even when no candidate was produced;
// consumers must select the matching typed outcome before using that evidence.
// CompletionLeaf denotes eligibility, not proof of publication or success.
// This contract is not a dispatchable static GoalBundle: result/expansion must
// be committed atomically before runtime activation.
type DevelopmentStageContract struct {
	Stage          DevelopmentStage
	Inputs         []Port
	Outputs        []Port
	Outcomes       []DevelopmentOutcome
	CompletionLeaf bool
}

type developmentStageDefinition struct {
	Contract  DevelopmentStageContract
	Work      WorkContract
	Decisions map[DevelopmentOutcome]DevelopmentDecision
	Advance   DevelopmentOutcome
}

// developmentDefinition is the single normal-workflow definition. Kernel
// validation and Bridge composition consume projections of this value; neither
// layer carries a second stage-to-role or outcome-to-successor table.
func developmentDefinition(stage DevelopmentStage) (developmentStageDefinition, error) {
	d := developmentStageDefinition{Contract: DevelopmentStageContract{Stage: stage}, Work: WorkContract{Kind: "deterministic", Stage: stage}, Decisions: map[DevelopmentOutcome]DevelopmentDecision{}}
	switch stage {
	case DevelopmentImplement:
		d.Contract.Inputs = []Port{developmentPort("specification", "task_specification"), developmentPort("workspace", "workspace_receipt")}
		d.Contract.Outputs = []Port{developmentPort("submission", "implementation_submission")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentSubmitted}
		d.Advance = DevelopmentSubmitted
		d.Work.Kind, d.Work.Role, d.Work.Output = "agent", "implementer", "implementation_result"
		d.Decisions[DevelopmentSubmitted] = DevelopmentDecision{Next: DevelopmentFinalize, TaskState: TaskActive}
	case DevelopmentFinalize:
		d.Contract.Inputs = []Port{developmentPort("submission", "implementation_submission")}
		d.Contract.Outputs = []Port{developmentPort("implementation", "implementation")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentFinalized}
		d.Advance = DevelopmentFinalized
		d.Decisions[DevelopmentFinalized] = DevelopmentDecision{Next: DevelopmentPrepare, TaskState: TaskActive}
	case DevelopmentPrepare:
		d.Contract.Inputs = []Port{developmentPort("implementation", "implementation"), developmentPort("target", "integration_target")}
		d.Contract.Outputs = []Port{developmentPort("preparation", "preparation_result")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentClean, DevelopmentConflict}
		d.Advance = DevelopmentClean
		d.Decisions[DevelopmentClean] = DevelopmentDecision{Next: DevelopmentGate, TaskState: TaskActive}
		d.Decisions[DevelopmentConflict] = developmentPark("integration_conflict")
	case DevelopmentGate:
		d.Contract.Inputs = []Port{developmentPort("preparation", "preparation_result")}
		d.Contract.Outputs = []Port{developmentPort("gate", "gate_report")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentGatePassed, DevelopmentGateViolation}
		d.Advance = DevelopmentGatePassed
		d.Decisions[DevelopmentGatePassed] = DevelopmentDecision{Next: DevelopmentReview, TaskState: TaskActive}
		d.Decisions[DevelopmentGateViolation] = DevelopmentDecision{Next: DevelopmentFix, TaskState: TaskParked, ParkReason: "expansion_unavailable"}
	case DevelopmentReview:
		d.Contract.Inputs = []Port{developmentPort("specification", "task_specification"), developmentPort("implementation", "implementation"), developmentPort("preparation", "preparation_result"), developmentPort("gate", "gate_report")}
		d.Contract.Outputs = []Port{developmentPort("review", "review_result")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentReviewPassed, DevelopmentChangesRequested}
		d.Advance = DevelopmentReviewPassed
		d.Work.Kind, d.Work.Role, d.Work.Output = "agent", "reviewer", "findings_and_verdict"
		d.Decisions[DevelopmentReviewPassed] = DevelopmentDecision{Next: DevelopmentPublish, TaskState: TaskParked, ParkReason: "integration_readiness_required"}
		d.Decisions[DevelopmentChangesRequested] = DevelopmentDecision{Next: DevelopmentFix, TaskState: TaskParked, ParkReason: "expansion_unavailable"}
	case DevelopmentFix:
		d.Contract.Inputs = []Port{developmentPort("assignment", "fix_assignment"), developmentPort("implementation", "implementation")}
		d.Contract.Outputs = []Port{developmentPort("submission", "implementation_submission")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentSubmitted}
		d.Advance = DevelopmentSubmitted
		d.Work.Kind, d.Work.Role, d.Work.Output = "agent", "fixer", "revised_artifact"
		d.Decisions[DevelopmentSubmitted] = DevelopmentDecision{Next: DevelopmentFinalize, TaskState: TaskActive}
	case DevelopmentPublish:
		d.Contract.Inputs = []Port{developmentPort("preparation", "preparation_result"), developmentPort("gate", "gate_report"), developmentPort("review", "review_result")}
		d.Contract.Outputs = []Port{developmentPort("publication", "publication_result")}
		d.Contract.Outcomes = []DevelopmentOutcome{DevelopmentRefConfirmed, DevelopmentHeadChanged, DevelopmentMainFallback}
		d.Contract.CompletionLeaf = true
		d.Decisions[DevelopmentRefConfirmed] = developmentPark("publish_unavailable")
		d.Decisions[DevelopmentHeadChanged] = DevelopmentDecision{Next: DevelopmentPrepare, TaskState: TaskParked, ParkReason: "expansion_unavailable"}
		d.Decisions[DevelopmentMainFallback] = DevelopmentDecision{Next: DevelopmentPrepare, TaskState: TaskParked, ParkReason: "expansion_unavailable"}
	default:
		return d, ErrDevelopmentContract
	}
	return d, nil
}

func developmentPark(reason string) DevelopmentDecision {
	return DevelopmentDecision{TaskState: TaskParked, ParkReason: reason}
}

// DevelopmentContract returns the current stage contract as a fresh value.
// Input material is supplied by upstream Artifact bindings, not by copying
// Studio references into Flow Artifact Sources.
func DevelopmentContract(stage DevelopmentStage) (DevelopmentStageContract, error) {
	d, err := developmentDefinition(stage)
	if err != nil {
		return DevelopmentStageContract{Stage: stage}, err
	}
	return d.Contract, nil
}

func developmentPort(name, kind string) Port {
	return Port{Name: name, Type: "flow.development." + kind}
}

// DevelopmentDecision describes a semantic successor, not scheduler admission.
// Next is diagnostic while parked. Review settlement atomically applies trusted
// readiness; only ConfirmIntegration can accept exact-ref publication.
// Generic ref_confirmed assertions remain parked in this pure decision.
type DevelopmentDecision struct {
	Next       DevelopmentStage
	TaskState  TaskState
	ParkReason string
}

// DecideDevelopmentResult checks the current outer result contract using the
// same Artifact integrity rules as settlement. It does not authenticate payload
// evidence, write a result, expand a graph, or authorize dispatch/publication.
// Operational failures and unknown effects belong to the normal failure owner,
// never to the clean/conflict or pass/violation business outcome path.
func DecideDevelopmentResult(stage DevelopmentStage, result SettleCommand) (DevelopmentDecision, error) {
	d, err := developmentDefinition(stage)
	if err != nil {
		return DevelopmentDecision{}, err
	}
	n := WorkUnit{Outputs: d.Contract.Outputs}
	for _, outcome := range d.Contract.Outcomes {
		n.Outcomes = append(n.Outcomes, string(outcome))
	}
	if err := validateResultUTF8(result); err != nil {
		return DevelopmentDecision{}, err
	}
	if err := validateSuccess(result, n); err != nil {
		return DevelopmentDecision{}, err
	}
	decision, ok := d.Decisions[DevelopmentOutcome(result.Outcome)]
	if !ok {
		return DevelopmentDecision{}, ErrDevelopmentContract
	}
	return decision, nil
}
