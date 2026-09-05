package flow

import "testing"

func TestFrontierLinear(t *testing.T) {
	b := validBundle()
	s := DecisionSnapshot{Bundle: b, Nodes: map[NodeID]NodeSnapshot{"n-a": {State: NodePending}, "n-b": {State: NodePending}}}
	d, err := DecideFrontier(b.Project, b.ID, s, DecisionObservation{Capacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ready) != 1 || d.Ready[0].Node != "n-a" {
		t.Fatalf("frontier: %+v", d)
	}
	s.Nodes["n-a"] = NodeSnapshot{State: NodeSucceeded, AcceptedRun: "run", Outcome: "left", Outputs: map[string]ArtifactBinding{"out": {ID: "artifact", Project: b.Project, ProducerRun: "run", Type: "text", Version: 1}}}
	d, err = DecideFrontier(b.Project, b.ID, s, DecisionObservation{Capacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ready) != 1 || d.Ready[0].Node != "n-b" {
		t.Fatalf("frontier: %+v", d)
	}
	if d.Ready[0].Inputs["in"].ID != "artifact" {
		t.Fatal("binding lost")
	}
	for _, bad := range []ArtifactBinding{
		{ID: "artifact", Project: "other", ProducerRun: "run", Type: "text", Version: 1},
		{ID: "artifact", Project: b.Project, ProducerRun: "old-run", Type: "text", Version: 1},
		{ID: "artifact", Project: b.Project, ProducerRun: "run", Type: "wrong", Version: 1},
	} {
		s.Nodes["n-a"].Outputs["out"] = bad
		if _, err = DecideFrontier(b.Project, b.ID, s, DecisionObservation{Capacity: 1}); err == nil {
			t.Fatal("invalid accepted Artifact must fail closed")
		}
	}
	delete(s.Nodes["n-a"].Outputs, "out")
	if _, err = DecideFrontier(b.Project, b.ID, s, DecisionObservation{Capacity: 1}); err == nil {
		t.Fatal("missing accepted output must be integrity error")
	}
}
