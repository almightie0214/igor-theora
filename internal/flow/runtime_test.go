package flow

import (
	"context"
	"testing"
	"time"
)

func assertInvalidRuntimePolicies(t *testing.T, r Root) {
	t.Helper()
	for _, p := range []RuntimePolicy{{Capacity: 0, LeaseDuration: time.Second}, {Capacity: 1, LeaseDuration: 0}, {Capacity: -1, LeaseDuration: time.Second}} {
		if err := r.Initialize(context.Background(), p); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
}
