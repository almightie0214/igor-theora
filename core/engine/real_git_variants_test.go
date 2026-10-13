package engine

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

type fixtureMaker func(*testing.T, []graph.Task, []graph.Edge) *fixture

type gitVariant struct {
	name string
	real bool
}

// These rows are consumed by the matrix tests, not a separate inventory.
func gitVariantRows(test string) []gitVariant {
	return map[string][]gitVariant{
		"TestE2EGoalReviewFindingsFixedInRounds":     {{"false", true}, {"true", false}},
		"TestRebuildTriggersOnCoreChange":            {{"core/change.go", true}, {"cmd/theora/change.go", false}, {"go.mod", false}, {"go.sum", false}, {"docs/change.md", false}, {"build failure", true}, {"version failure", false}},
		"TestE2EDesignCommittedOnRegistration":       {{"", false}, {"Design A\n", false}, {"Design A\r\n", true}},
		"TestE2EMergeRetriesWhenRemoteMainMoved":     {{"1", true}, {"3", false}, {"4", false}},
		"TestE2EMergeAckLostOnLastTry":               {{"accepted", true}, {"offline", false}, {"absent", false}, {"middle", false}},
		"TestCaptureConflictKeepsReviewDispositions": {{"head_sync/live", true}, {"head_sync/boundary", false}, {"head_sync/requested", false}, {"head_sync/submitted", false}, {"markers/live", true}, {"markers/boundary", false}, {"markers/requested", false}, {"markers/submitted", false}},
		"TestMergedContinueKeepsReviewDispositions":  {{"live", true}, {"merge boundary", false}, {"requested", false}, {"submitted", false}},
		"TestRestartAfterMergedGateContinue":         {{"merge boundary", true}, {"before request", false}, {"requested", true}},
		"TestSettingsReloadBabysitter":               {{"disable", true}, {"enable", true}, {"snapshot model", true}, {"snapshot off", true}},
	}[test]
}

func (v gitVariant) maker() fixtureMaker {
	if v.real {
		return newGitFixture
	}
	return newFixture
}

func TestRealGitVariants(t *testing.T) {
	t.Parallel()
	want := map[string][]string{
		"TestE2EGoalReviewFindingsFixedInRounds":     {"false"},
		"TestRebuildTriggersOnCoreChange":            {"core/change.go", "build failure"},
		"TestE2EDesignCommittedOnRegistration":       {"Design A\r\n"},
		"TestE2EMergeRetriesWhenRemoteMainMoved":     {"1"},
		"TestE2EMergeAckLostOnLastTry":               {"accepted"},
		"TestCaptureConflictKeepsReviewDispositions": {"head_sync/live", "markers/live"},
		"TestMergedContinueKeepsReviewDispositions":  {"live"},
		"TestRestartAfterMergedGateContinue":         {"merge boundary", "requested"},
		"TestSettingsReloadBabysitter":               {"disable", "enable", "snapshot model", "snapshot off"},
	}
	for name, expected := range want {
		var actual []string
		seen := map[string]bool{}
		for _, row := range gitVariantRows(name) {
			if seen[row.name] {
				t.Fatalf("%s: duplicate variant %q", name, row.name)
			}
			seen[row.name] = true
			if row.real {
				actual = append(actual, row.name)
			}
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s real variants = %q, want %q", name, actual, expected)
		}
	}
}
