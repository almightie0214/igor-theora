package studio

import (
	"context"
	"testing"
)

func TestLoopInterruptedFence(t *testing.T) {
	s, c, _ := loopFixture(t)
	if _, fresh, err := s.beginLoop(context.Background(), c); err != nil || !fresh {
		t.Fatal(err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = reopened.beginLoop(context.Background(), c); err == nil {
		t.Fatal("interrupted Run replayed")
	}
}
