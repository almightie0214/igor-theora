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
	g := &reordered.Tasks[0].Graph
	g.Nodes[0], g.Nodes[1] = g.Nodes[1], g.Nodes[0]
	g.Nodes[1].Outcomes = []string{"right", "left"}
	g.Nodes[0].Outputs = []Port{}
	g.Revision.ContentDigest[0] = 42
	reordered.Graph.ContentDigest[0] = 99
	if !reflect.DeepEqual(normalized, canonicalBundle(reordered)) {
		t.Fatal("noncanonical collection or digest")
	}
	normalized.Tasks[0].Graph.Nodes[0].Policy.MaxRetries = 99
	if original.Tasks[0].Graph.Nodes[0].Policy.MaxRetries != 0 {
		t.Fatal("borrowed policy pointer")
	}
	changed := validBundle()
	changed.Tasks[0].Graph.Nodes[0].ExecutorKey = "another executor"
	if canonicalBundle(changed).Graph.ContentDigest == canonicalBundle(original).Graph.ContentDigest {
		t.Fatal("semantic change lost")
	}
}
