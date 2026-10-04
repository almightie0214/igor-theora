package flow

import (
	"context"
	"errors"
	"testing"
)

func assertInvalidRuntimePolicies(t *testing.T, r Root) {
	t.Helper()
	if err := (Root{}).Initialize(context.Background(), RuntimePolicy{}); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal("unavailable runtime accepted", err)
	}
}
