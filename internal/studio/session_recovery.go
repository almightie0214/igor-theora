package studio

import "encoding/json"

type sessionRecoveryContext struct {
	Reason, Workflow, SourceRun string
	Checkpoint                  json.RawMessage
}

func rebuiltSessionContext(admission AdmissionSnapshot) *sessionRecoveryContext {
	if admission.SessionRecoveryReason == "" || admission.SessionSource != nil {
		return nil
	}
	q := admission.Origin.WorkExecution
	return &sessionRecoveryContext{Reason: admission.SessionRecoveryReason, Workflow: q.WorkflowRun, SourceRun: q.ContextSourceRun, Checkpoint: q.Checkpoint}
}
