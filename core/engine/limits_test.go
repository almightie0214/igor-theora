package engine

import (
	"strings"
	"testing"
)

func TestResetRejectsMissingLimitsBeforeStartingWork(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 0
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err == nil || !strings.Contains(err.Error(), "MaxAttempts") {
		t.Fatalf("missing limit accepted or obscured: %v", err)
	}
	if len(f.runs("t1")) != 0 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("invalid configuration started work")
	}
}
