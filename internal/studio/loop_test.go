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

func TestLoopActionContract(t *testing.T) {
	good := `{"kind":"terminal","output":{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}}`
	if _, err := decodeLoopAction(good, "findings_and_verdict"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{}`, good + ` {}`, `{"kind":"terminal","output":{"contract":"implementation_result","summary":"done"}}`, `{"kind":"tool","tool":{"name":"workspace.read","path":"a"},"output":{}}`, `{"kind":"terminal","output":{"contract":"findings_and_verdict","summary":"done","verdict":"maybe"}}`} {
		if _, err := decodeLoopAction(raw, "findings_and_verdict"); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
