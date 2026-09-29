package flow

import (
	"reflect"
	"testing"
)

func TestCanonicalBundleOwnsAndNormalizesContent(t *testing.T) {
	original := validBundle()
	before := validBundle()
	normalized := canonicalBundle(original)
	if !reflect.DeepEqual(original, before) {
		t.Fatal("canonicalization mutated caller")
	}
	reordered := validBundle()
	g := &reordered.Tasks[0].Workflow
	g.Units[0], g.Units[1] = g.Units[1], g.Units[0]
	g.Units[1].Outcomes = []string{"right", "left"}
	g.Units[0].Outputs = []Port{}
	reordered.Graph.ContentDigest[0] = 99
	if !reflect.DeepEqual(normalized, canonicalBundle(reordered)) {
		t.Fatal("noncanonical collection or digest")
	}
	normalized.Tasks[0].Workflow.Units[0].Policy.MaxRetries = 99
	if original.Tasks[0].Workflow.Units[0].Policy.MaxRetries != 0 {
		t.Fatal("borrowed policy pointer")
	}
	changed := validBundle()
	changed.Tasks[0].Workflow.Units[0].ExecutorKey = "another executor"
	if canonicalBundle(changed).Graph.ContentDigest == canonicalBundle(original).Graph.ContentDigest {
		t.Fatal("semantic change lost")
	}
}

func TestRegisteredSpecificationPreservesPublishDigest(t *testing.T) {
	candidate := canonicalBundle(validBundle())
	before := string(canonicalJSON(candidate))
	registered := registeredSpecification(candidate.Tasks[0].Workflow, "owned-workflow")
	if string(canonicalJSON(candidate)) != before || canonicalBundle(candidate).Graph.ContentDigest != candidate.Graph.ContentDigest {
		t.Fatal("registration mutated immutable publish candidate or its digest")
	}
	for _, unit := range registered.Units {
		if unit.WorkflowRun != "owned-workflow" || unit.Meaning == "" || unit.Work.Kind == "" {
			t.Fatal("registered work lacks exact runtime meaning", unit)
		}
	}
}
