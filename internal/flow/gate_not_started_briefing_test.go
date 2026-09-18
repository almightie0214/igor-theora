package flow

import "testing"

func TestGateNotStartedBriefingRequestsTaskExecution(t *testing.T) {
	brief := TaskExecutionBriefing{
		CurrentRuns: []string{"gate-run"},
		RunInterruptions: map[string][]ExecutionInterruption{
			"gate-run": {flowInterruption(string(DevelopmentGate), "parked", 0)},
		},
	}
	run := RunHistory{Task: "task", Run: "gate-run", Stage: string(DevelopmentGate),
		Result: &RunResultObservation{Class: "parked", EffectState: "settled", Reason: "gate_not_started"}}
	projectRunInterruptions(&brief, "task", []RunHistory{run})
	values := brief.RunInterruptions[run.Run]
	if len(values) != 1 {
		t.Fatal("typed no-start did not replace the generic parked interruption", values)
	}
	value := values[0]
	if value.Cause != "gate_not_started" || value.Owner != "operator" || value.NextAction != "request_task_execution" {
		t.Fatal("typed no-start hid the available Task execution request", value)
	}
	if value.Wake.Kind != "operator_action" || value.Wake.Automatic || value.InvestigationRequired {
		t.Fatal("typed no-start became automatic retry or unspecified investigation", value)
	}
}
