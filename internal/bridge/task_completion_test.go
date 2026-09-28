package bridge

import (
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestTaskCompletionSourceUsesLineageWithoutRepeatingRetiredWork(t *testing.T) {
	for _, test := range []struct {
		name       string
		retired    bool
		latest     string
		wantSource string
	}{
		{name: "failed_analysis_does_not_hide_original", wantSource: "original"},
		{name: "retired_source_does_not_repeat", retired: true},
		{name: "latest_success_supersedes_old_failure", latest: "success"},
		{name: "latest_failure_is_exact_source", latest: "parked", wantSource: "latest"},
	} {
		t.Run(test.name, func(t *testing.T) {
			bundle := flow.GoalBundle{Tasks: []flow.Task{{ID: "task", Graph: flow.ExecutionGraph{Development: &flow.DevelopmentGraphTemplate{Nodes: []flow.DevelopmentNodeBinding{{ID: "source", Stage: flow.DevelopmentImplement, Retired: test.retired}}}}}}}
			lineage := flow.TaskCompletionLineage{Runs: []flow.TaskCompletionRun{
				{Run: "original", Node: "source", Stage: flow.DevelopmentImplement, Class: "parked", ResultDigest: [32]byte{1}},
				{Run: "failed-analysis", Node: "analysis", Class: "fatal_failure", ResultDigest: [32]byte{2}},
			}}
			if test.latest != "" {
				lineage.Runs = append(lineage.Runs, flow.TaskCompletionRun{Run: "latest", Node: "source", Stage: flow.DevelopmentImplement, Class: test.latest, ResultDigest: [32]byte{3}})
			}
			source, err := taskCompletionSource(bundle, "task", lineage)
			if source.Run != test.wantSource || (test.wantSource == "" && !errors.Is(err, flow.ErrNotFound)) || (test.wantSource != "" && err != nil) {
				t.Fatal(source, err)
			}
		})
	}
}
