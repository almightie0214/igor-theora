package engine

import (
	"testing"
	"time"
)

func TestEngineIdleWithoutWake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	r := startOwnRun(t, f)
	awaitSignal(t, r.ticks) // Startup still reads the engine's inputs once.
	f.clock.advance(10 * time.Minute)
	select {
	case <-r.ticks:
		t.Fatal("idle engine ticked without a wake")
	case <-time.After(50 * time.Millisecond):
	}
	if waits := clockWaitCount(f.clock); waits != 0 {
		t.Fatalf("idle engine scheduled %d clock waits", waits)
	}
	f.e.Wake()
	awaitSignal(t, r.ticks)
	select {
	case <-r.ticks:
		t.Fatal("one wake caused more than one tick")
	case <-time.After(50 * time.Millisecond):
	}
}
