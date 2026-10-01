package bridge

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestExecutionStartFailurePreservesTypeWithoutRawError(t *testing.T) {
	cause := fmt.Errorf("private path and secret value: %w", flow.ErrDevelopmentExpansion)
	err := executionStartChildFailure("RecoverTaskCompletion", "flow", cause)
	var child *executionStartRecoveryError
	if !errors.As(err, &child) || !errors.Is(err, flow.ErrDevelopmentExpansion) || child.failure.ErrorKind != "development_expansion" {
		t.Fatal("typed failure lost", err)
	}
	if strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") {
		t.Fatal("raw cause exposed")
	}
	if status, code := localErrorCode(err); status != 409 || code != "owner_rejected" {
		t.Fatal("HTTP contract changed", status, code)
	}
	active := executionStartChildFailure("RecoverTaskCompletion", "flow", errors.Join(cause, flow.ErrTaskCompletionAnalysisActive))
	if !errors.As(active, &child) || child.failure.ErrorKind != "analysis_active" {
		t.Fatal("active analysis predicate lost", active)
	}
}
