package studio

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestProcessGroupSignalBeforeReap(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(map[bool]string{false: "natural", true: "cancel"}[canceled], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if canceled {
				cancel()
			}
			var events []string
			checks := 0
			r := processReceipt{Status: ToolEffectUnknown}
			settleProcessGroup(ctx, &r, func() (bool, error) { checks++; return !canceled || checks > 1, nil }, func() error { events = append(events, "signal"); return nil }, func() processExit { events = append(events, "reap"); return processExit{Exited: true} })
			want := []string{"signal", "reap"}
			if canceled {
				want = []string{"signal", "signal", "reap"}
			}
			if !reflect.DeepEqual(events, want) || !r.Exited {
				t.Fatalf("order: %v receipt: %+v", events, r)
			}
			if canceled && r.StopReason != "canceled" {
				t.Fatalf("cancel lost: %+v", r)
			}
		})
	}
}

func TestProcessGroupSignalFailureStillReaps(t *testing.T) {
	r := processReceipt{Status: ToolEffectUnknown}
	reaps := 0
	settleProcessGroup(context.Background(), &r, func() (bool, error) { return true, nil }, func() error { return errors.New("signal failed") }, func() processExit { reaps++; return processExit{Exited: true} })
	if reaps != 1 || !r.Exited || r.DescendantError != "signal failed" || r.Status != ToolEffectUnknown {
		t.Fatalf("lost signal evidence: %+v reaps=%d", r, reaps)
	}
}

func TestProcessGroupObservationFailureDoesNotSignal(t *testing.T) {
	r := processReceipt{Status: ToolEffectUnknown}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reaps := 0
	settleProcessGroup(ctx, &r, func() (bool, error) { return false, errors.New("ownership unavailable") }, func() error { t.Fatal("signal without ownership"); return nil }, func() processExit { reaps++; return processExit{Err: errors.New("wait failure")} })
	if reaps != 1 || r.DescendantError == "" || r.WaitError == "" || r.Status != ToolEffectUnknown {
		t.Fatalf("evidence: %+v reaps=%d", r, reaps)
	}
}
