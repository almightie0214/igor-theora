package gitops

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestIsAncestorDistinguishesReachabilityAndErrors(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "new", "candidate\n")
	candidate := capture(t, r, path, 1)
	for _, test := range []struct {
		ancestor, head string
		want           bool
	}{
		{base, candidate, true}, {candidate, candidate, true}, {candidate, base, false},
	} {
		got, err := r.IsAncestor(context.Background(), test.ancestor, test.head)
		if err != nil || got != test.want {
			t.Fatalf("%s -> %s: %v %v", test.ancestor, test.head, got, err)
		}
	}
	for _, test := range []struct{ ancestor, head string }{
		{"--bad", base}, {base, "HEAD"}, {strings.Repeat("0", 40), base},
	} {
		if got, err := r.IsAncestor(context.Background(), test.ancestor, test.head); err == nil || got {
			t.Fatalf("invalid input not rejected: %+v %v %v", test, got, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.IsAncestor(ctx, base, candidate); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
