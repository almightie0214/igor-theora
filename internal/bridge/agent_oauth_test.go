package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

func TestOAuthDispatchNormalizedOutcome(t *testing.T) {
	for _, tc := range []struct {
		e    studio.DispatchEvidence
		want flow.CallOutcome
	}{
		{studio.DispatchEvidence{OAuth: &studio.OAuthDispatchEvidence{NoDispatch: true}}, flow.CallNotDispatched},
		{studio.DispatchEvidence{OAuth: &studio.OAuthDispatchEvidence{Result: studio.InvocationResult{Terminal: studio.InvocationTerminal{Effect: "ended"}}}}, flow.CallTerminated},
		{studio.DispatchEvidence{OAuth: &studio.OAuthDispatchEvidence{}}, flow.CallEffectUnknown},
	} {
		if got := dispatchOutcome(tc.e); got != tc.want {
			t.Fatalf("got %v want %v", got, tc.want)
		}
	}
}
