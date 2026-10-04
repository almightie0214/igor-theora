//go:build theora_fixture && windows

package bridge

import (
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func startStoppedConcurrentReplay(t *testing.T, f *sessionFixture, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	t.Helper()
	type result struct {
		receipt flow.ExecutionStartReceipt
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			receipt, err := f.server.development.startExecution(t.Context(), f.server.handler.flowCaller(), command)
			results <- result{receipt, err}
		}()
	}
	first, second := <-results, <-results
	if err := errors.Join(first.err, second.err); err != nil {
		return first.receipt, err
	}
	if !reflect.DeepEqual(first.receipt, second.receipt) {
		t.Fatal("concurrent exact Start replay changed its receipt")
	}
	return first.receipt, nil
}
