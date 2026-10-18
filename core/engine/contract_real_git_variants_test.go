package engine

import (
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
)

func gitVariantRows(test string) []gitVariant {
	return map[string][]gitVariant{
		"caseGoalReviewFindingsFixedInRounds":        {{"false"}, {"true"}},
		"TestRebuildTriggersOnCoreChange":            {{"core/change.go"}, {"cmd/theora/change.go"}, {"go.mod"}, {"go.sum"}, {"docs/change.md"}, {"build failure"}, {"version failure"}},
		"TestE2EDesignCommittedOnRegistration":       {{""}, {"Design A\n"}, {"Design A\r\n"}},
		"TestE2EMergeRetriesWhenRemoteMainMoved":     {{"1"}, {"3"}, {"4"}},
		"TestE2EMergeAckLostOnLastTry":               {{"accepted"}, {"offline"}, {"absent"}, {"middle"}},
		"TestCaptureConflictKeepsReviewDispositions": {{"head_sync/live"}, {"head_sync/boundary"}, {"head_sync/requested"}, {"head_sync/submitted"}, {"markers/live"}, {"markers/boundary"}, {"markers/requested"}, {"markers/submitted"}},
		"TestMergedContinueKeepsReviewDispositions":  {{"live"}, {"merge boundary"}, {"requested"}, {"submitted"}},
		"TestRestartAfterMergedGateContinue":         {{"merge boundary"}, {"before request"}, {"requested"}},
	}[test]
}

func (v gitVariant) maker() fixtureMaker { return newFixture }

type fixtureMaker func(*testing.T, []graph.Task, []graph.Edge) *fixture

type gitVariant struct{ name string }
