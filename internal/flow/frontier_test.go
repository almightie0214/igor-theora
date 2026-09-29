package flow

import "testing"

func TestFrontierLinear(t *testing.T) {
	b := validBundle()
	s := DecisionSnapshot{Bundle: b, Units: map[WorkID]WorkSnapshot{"n-a": {State: WorkPending}, "n-b": {State: WorkPending}}}
	d, err := DecideFrontier(b.Project, b.ID, s, DecisionObservation{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ready) != 1 || d.Ready[0].WorkUnit != "n-a" {
		t.Fatalf("frontier: %+v", d)
	}
	s.Units["n-a"] = WorkSnapshot{State: WorkSucceeded, AcceptedRun: "run", Outcome: "left", Outputs: map[string]ArtifactBinding{"out": {ID: "artifact", Project: b.Project, ProducerRun: "run", Type: "text"}}}
	d, err = DecideFrontier(b.Project, b.ID, s, DecisionObservation{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ready) != 1 || d.Ready[0].WorkUnit != "n-b" {
		t.Fatalf("frontier: %+v", d)
	}
	if d.Ready[0].Inputs["in"].ID != "artifact" {
		t.Fatal("binding lost")
	}
	for _, bad := range []ArtifactBinding{
		{ID: "artifact", Project: "other", ProducerRun: "run", Type: "text"},
		{ID: "artifact", Project: b.Project, ProducerRun: "old-run", Type: "text"},
		{ID: "artifact", Project: b.Project, ProducerRun: "run", Type: "wrong"},
	} {
		s.Units["n-a"].Outputs["out"] = bad
		if _, err = DecideFrontier(b.Project, b.ID, s, DecisionObservation{}); err == nil {
			t.Fatal("invalid accepted Artifact must fail closed")
		}
	}
	delete(s.Units["n-a"].Outputs, "out")
	if _, err = DecideFrontier(b.Project, b.ID, s, DecisionObservation{}); err == nil {
		t.Fatal("missing accepted output must be integrity error")
	}
}
