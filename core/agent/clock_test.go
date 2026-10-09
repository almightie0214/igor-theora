package agent

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type cancellationProvider struct {
	t       *testing.T
	trigger func()
	calls   int
}

func (p *cancellationProvider) Complete(ctx context.Context, _ codex.Request) (codex.Response, error) {
	p.calls++
	p.trigger()
	select {
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	default:
		p.t.Fatal("in-flight provider context remains active after cancellation")
		return codex.Response{}, nil
	}
}

func TestClockCancelsInFlightProvider(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"duration", "parent"} {
		t.Run(cause, func(t *testing.T) {
			s, _ := testSpec(t)
			s.Limits.MaxRunDuration = time.Minute
			c := s.Clock.(*fixedClock)
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := &cancellationProvider{t: t, trigger: func() { c.advance(time.Minute) }}
			want := "budget_exhausted"
			if cause == "parent" {
				p.trigger = cancel
				want = "interrupted"
			}
			s.Provider = p
			_, err := Run(parent, s)
			assertFailure(t, err, want)
			if p.calls != 1 {
				t.Fatalf("provider calls=%d", p.calls)
			}
		})
	}
}
