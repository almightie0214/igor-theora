package flow

import "errors"

type DevelopmentStage string
type DevelopmentOutcome string

const (
	DevelopmentImplement DevelopmentStage = "implement"
	DevelopmentPrepare   DevelopmentStage = "prepare_integration"
	DevelopmentGate      DevelopmentStage = "structural_gate"
	DevelopmentReview    DevelopmentStage = "review"
	DevelopmentFix       DevelopmentStage = "fix"
	DevelopmentPublish   DevelopmentStage = "publish_integration"
)

const (
	DevelopmentImplemented      DevelopmentOutcome = "implemented"
	DevelopmentClean            DevelopmentOutcome = "clean"
	DevelopmentConflict         DevelopmentOutcome = "conflict"
	DevelopmentGatePassed       DevelopmentOutcome = "gate_passed"
	DevelopmentGateViolation    DevelopmentOutcome = "gate_violation"
	DevelopmentReviewPassed     DevelopmentOutcome = "pass"
	DevelopmentChangesRequested DevelopmentOutcome = "changes_requested"
	DevelopmentFixed            DevelopmentOutcome = "fixed"
	DevelopmentRefConfirmed     DevelopmentOutcome = "ref_confirmed"
	DevelopmentHeadChanged      DevelopmentOutcome = "head_changed"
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

// DevelopmentContract returns the current stage contract as a fresh value.
// Input material is supplied by upstream Artifact bindings, not by copying
// Studio references into Flow Artifact Sources.
func DevelopmentContract(stage DevelopmentStage) (DevelopmentStageContract, error) {
	c := DevelopmentStageContract{Stage: stage}
	switch stage {
	case DevelopmentImplement:
		c.Inputs = []Port{developmentPort("specification", "task_specification"), developmentPort("workspace", "workspace_receipt")}
		c.Outputs = []Port{developmentPort("implementation", "implementation")}
		c.Outcomes = []DevelopmentOutcome{DevelopmentImplemented}
	case DevelopmentPrepare:
		c.Inputs = []Port{developmentPort("implementation", "implementation"), developmentPort("target", "integration_target")}
		c.Outputs = []Port{developmentPort("preparation", "preparation_result")}
		c.Outcomes = []DevelopmentOutcome{DevelopmentClean, DevelopmentConflict}
	case DevelopmentGate:
		c.Inputs = []Port{developmentPort("preparation", "preparation_result")}
		c.Outputs = []Port{developmentPort("gate", "gate_report")}
		c.Outcomes = []DevelopmentOutcome{DevelopmentGatePassed, DevelopmentGateViolation}
	case DevelopmentReview:
		c.Inputs = []Port{developmentPort("specification", "task_specification"), developmentPort("implementation", "implementation"), developmentPort("preparation", "preparation_result"), developmentPort("gate", "gate_report")}
		c.Outputs = []Port{developmentPort("review", "review_result")}
		c.Outcomes = []DevelopmentOutcome{DevelopmentReviewPassed, DevelopmentChangesRequested}
	case DevelopmentFix:
		// Assignment normalizes gate/review findings into one required input; it is
		// not an AND join of mutually exclusive gate and review branches.
		c.Inputs = []Port{developmentPort("assignment", "fix_assignment"), developmentPort("implementation", "implementation")}
		c.Outputs = []Port{developmentPort("implementation", "implementation")}
		c.Outcomes = []DevelopmentOutcome{DevelopmentFixed}
	case DevelopmentPublish:
		c.Inputs = []Port{developmentPort("preparation", "preparation_result"), developmentPort("gate", "gate_report"), developmentPort("review", "review_result")}
		c.Outputs = []Port{developmentPort("publication", "publication_result")}
		c.Outcomes = []DevelopmentOutcome{DevelopmentRefConfirmed, DevelopmentHeadChanged}
		c.CompletionLeaf = true
	default:
		return c, ErrDevelopmentContract
	}
	return c, nil
}

func developmentPort(name, kind string) Port {
	return Port{Name: name, Type: "flow.development." + kind, Version: 1}
}

// DevelopmentDecision describes a semantic successor, not scheduler admission.
// Next is diagnostic while parked. Review pass awaits ReadyIntegration's trusted
// evidence check; only ConfirmIntegration can accept exact-ref publication.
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
	c, err := DevelopmentContract(stage)
	if err != nil {
		return DevelopmentDecision{}, err
	}
	n := Node{Outputs: c.Outputs}
	for _, outcome := range c.Outcomes {
		n.Outcomes = append(n.Outcomes, string(outcome))
	}
	if err := validateResultUTF8(result); err != nil {
		return DevelopmentDecision{}, err
	}
	if err := validateSuccess(result, n); err != nil {
		return DevelopmentDecision{}, err
	}
	return developmentSuccess(DevelopmentOutcome(result.Outcome)), nil
}

func developmentSuccess(outcome DevelopmentOutcome) DevelopmentDecision {
	d := DevelopmentDecision{TaskState: TaskActive}
	switch outcome {
	case DevelopmentImplemented:
		d.Next = DevelopmentPrepare
	case DevelopmentClean:
		d.Next = DevelopmentGate
	case DevelopmentGatePassed:
		d.Next = DevelopmentReview
	case DevelopmentConflict:
		d.ParkReason = "integration_conflict"
	case DevelopmentGateViolation, DevelopmentChangesRequested:
		d.Next, d.ParkReason = DevelopmentFix, "expansion_unavailable"
	case DevelopmentFixed, DevelopmentHeadChanged:
		d.Next, d.ParkReason = DevelopmentPrepare, "expansion_unavailable"
	case DevelopmentReviewPassed:
		d.Next, d.ParkReason = DevelopmentPublish, "integration_readiness_required"
	case DevelopmentRefConfirmed:
		d.ParkReason = "publish_unavailable"
	}
	if d.ParkReason != "" {
		d.TaskState = TaskParked
	}
	return d
}
