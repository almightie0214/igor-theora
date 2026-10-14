package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestSchedulerStartsGoalWithoutIssue(t *testing.T) {
	t.Parallel()
	f := newIssueFixture(t, oneTask(), nil, 0)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Fixture","spec":"Offline task lifecycle","design":"Published design","tasks":[{"id":"t1","title":"t1","spec":"Implement t1","touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.done()
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.Issue != 0 || goal.DesignPublished != store.DesignHash(goal.Design) {
		t.Fatal(goal, err)
	}
	if f.provider.count("t1/implementer") != 1 || f.task("t1").Attempt != 1 {
		t.Fatal(f.task("t1"), f.runs("t1"))
	}
}

func TestMergeSkipsIssueWithoutHosting(t *testing.T) {
	t.Parallel()
	for _, issue := range []int{0, 9} {
		t.Run(fmt.Sprint(issue), func(t *testing.T) {
			t.Parallel()
			f := newIssueFixture(t, oneTask(), nil, issue)
			f.e.deps.Hosting = nil
			f.done()
			task := f.task("t1")
			if task.Status != graph.Done || task.MergedCommit == "" {
				t.Fatal(task)
			}
			if strings.Contains(f.log.String(), "Goal issue update failed") || f.e.issueLocks != nil {
				t.Fatal(f.log.String(), f.e.issueLocks)
			}
		})
	}
}
