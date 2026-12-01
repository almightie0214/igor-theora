package engine

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestCandidateChecksIdleTimeoutAndClock(t *testing.T) {
	t.Parallel()
	for _, idle := range []time.Duration{0, 17 * time.Minute} {
		t.Run(idle.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tasks := oneTask()
				tasks[0].Checks = [][]string{gateArgs("pass")}
				f := newFixture(t, tasks, nil)
				removeFixtureGate(t, f)
				recorder := &gateOptionsRecorder{}
				f.deps.Gate = recorder
				f.deps.RunIdleTimeout = idle
				f.e = New(f.deps)
				f.done()
				if len(recorder.opts) != 1 {
					t.Fatalf("candidate check runs = %d, want 1", len(recorder.opts))
				}
				got := recorder.opts[0]
				if got.IdleTimeout != idle {
					t.Errorf("candidate check IdleTimeout = %v, want %v", got.IdleTimeout, idle)
				}
				if got.Clock != f.clock {
					t.Errorf("candidate check Clock = %v, want fixture clock", got.Clock)
				}
			})
		})
	}
}
