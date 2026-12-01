package engine

import (
	"sync"
	"testing/synctest"
)

var gateSignals sync.Map

func closeOnce(ch chan struct{}) {
	value, _ := gateSignals.LoadOrStore(ch, &sync.Once{})
	value.(*sync.Once).Do(func() { close(ch) })
}

func awaitAttempt(f *fixture, j *job) {
	t := f.t
	if j == nil {
		t.Fatal("attempt did not start")
	}
	// A synchronous tick can already have consumed this job's outcome.
	if f.e.active[taskKey{j.task.GoalID, j.task.ID}] != j {
		return
	}
	select {
	case out := <-j.done:
		j.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("attempt did not finish")
	}
}

// The merge holder is blocked by the test, so quiescence leaves this run waiting for its lock.
func awaitMergeWait(f *fixture, id string) {
	synctest.Wait()
	runs := runsAt(f.runs(id), "merge")
	if len(runs) == 0 || runs[len(runs)-1].Status != "running" {
		f.t.Fatalf("attempt %s is not waiting to merge: %+v", id, runs)
	}
}
