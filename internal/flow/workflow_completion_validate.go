package flow

import (
	"encoding/json"
	"slices"
)

func validateWorkflowCompletion(unit WorkUnit, c SettleCommand, evidence CompletionEvidence) error {
	if err := validateCompletionEvidence(evidence); err != nil {
		return err
	}
	stage := DevelopmentStage(unit.Meaning)
	if !slices.Contains([]DevelopmentStage{DevelopmentImplement, DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish}, stage) {
		return nil
	}
	if err := validateWorkflowCodeSource(stage, c, evidence); err != nil {
		return err
	}
	if stage != DevelopmentGate && stage != DevelopmentReview && stage != DevelopmentPublish {
		return nil
	}
	if len(c.Outputs) != 1 {
		return ErrInvalidResult
	}
	var candidate struct{ Binding ReviewBinding }
	if err := json.Unmarshal(c.Outputs[0].Payload, &candidate); err != nil {
		return ErrInvalidResult
	}
	if candidate.Binding.Commit != evidence.Commit || candidate.Binding.Tree != evidence.Tree {
		return ErrInvalidResult
	}
	return nil
}

func validateWorkflowCodeSource(stage DevelopmentStage, c SettleCommand, evidence CompletionEvidence) error {
	if c.Completion == nil || !reviewObjectID(evidence.Commit) || !reviewObjectID(evidence.Tree) {
		return ErrInvalidResult
	}
	model := slices.Contains([]DevelopmentStage{DevelopmentImplement, DevelopmentFix, DevelopmentReview}, stage)
	if c.AgentRun != "" && model && evidence.Session == "" {
		return ErrInvalidResult
	}
	return nil
}
