package studio

import (
	"testing"
	"time"
)

func waitLoopSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("Runs serialized across HTTP")
	}
}
