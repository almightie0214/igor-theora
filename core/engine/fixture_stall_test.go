package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/graph"
)

// fixtureBubble은 t.Run의 본문을 별도 bubble에서 실행한다. 바깥 closure가 아니라
// 전달받은 본문 안에서 fixture와 신호를 만들어 bubble의 자원 소유를 유지한다.
func fixtureBubble(body func(*testing.T)) func(*testing.T) {
	return func(t *testing.T) { synctest.Test(t, body) }
}

func parallelFixtureBubble(body func(*testing.T)) func(*testing.T) {
	return func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, body)
	}
}

// 정상 fixture의 wake+provider 최대 합 87에 여유를 둔다(설계 §1-5).
const fixtureActivityLimit = 1000

// 엔진 goroutine에서 호출되므로 FailNow 대신 실패를 기록하고 엔진만 취소한다.
func (f *fixture) recordActivity(name string) {
	f.activityMu.Lock()
	f.activities++
	f.recent = append(f.recent, name)
	if len(f.recent) > 8 {
		f.recent = f.recent[len(f.recent)-8:]
	}
	n := f.activities
	if n != fixtureActivityLimit+1 {
		f.activityMu.Unlock()
		return
	}
	recent := strings.Join(f.recent, ", ")
	f.activityMu.Unlock()
	f.t.Errorf("engine activity limit exceeded: %d activities; recent: %s; %s", n, recent, f.runSummary())
	f.cancel()
}

func (f *fixture) runSummary() string {
	ctx := context.Background()
	tasks, err := f.db.Tasks(ctx, f.goalID)
	if err != nil {
		return fmt.Sprintf("task list: %v", err)
	}
	var b strings.Builder
	for _, task := range tasks {
		fmt.Fprintf(&b, "%s/%s (%s):", f.goalID, task.ID, task.Status)
		runs, err := f.db.Runs(ctx, graph.TaskRef{GoalID: f.goalID, ID: task.ID}, nil)
		if err != nil {
			fmt.Fprintf(&b, " read error: %v; ", err)
			continue
		}
		for _, run := range runs {
			fmt.Fprintf(&b, " [%d %s %s %s]", run.ID, run.Stage, run.Status, run.Failure)
		}
		b.WriteString("; ")
	}
	return "runs: " + b.String()
}

func (f *fixture) logTail() string {
	lines := strings.Split(strings.TrimRight(f.log.String(), "\n"), "\n")
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	return strings.Join(lines, "\n")
}
