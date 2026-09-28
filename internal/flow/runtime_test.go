package flow

import (
	"context"
	"testing"
	"time"
)

func assertInvalidRuntimePolicies(t *testing.T, r Root) {
	t.Helper()
	for _, p := range []RuntimePolicy{{LeaseDuration: time.Second}, {LeaseDuration: 0}, {LeaseDuration: time.Second}} {
		if err := r.Initialize(context.Background(), p); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
}
