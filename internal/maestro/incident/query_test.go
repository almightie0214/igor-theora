package incident

import (
	"context"
	"reflect"
	"testing"
)

func TestQueryProjectObservationReadOnly(t *testing.T) {
	ctx := context.Background()
	s, _, peer := incidentFixture(t)
	if err := s.Reconcile(ctx, peer, "p"); err != nil {
		t.Fatal(err)
	}
	before, err := s.Query(ctx, "p", "source")
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.QueryProject(ctx, "p")
	if err != nil || len(items) != 1 || items[0].Identity != before.Identity || items[0].AnalysisNode != before.Analysis.Node {
		t.Fatal(items, err)
	}
	after, err := s.Query(ctx, "p", "source")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("query mutated incident", after, err)
	}
	other, err := s.QueryProject(ctx, "other")
	if err != nil || len(other) != 0 {
		t.Fatal("cross Project incident", other, err)
	}
}
