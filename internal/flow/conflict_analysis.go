package flow

import "errors"

var ErrConflictAnalysis = errors.New("conflict_analysis_admission_rejected")

// ConflictAnalysisPolicy configures the common Investigation Conductor for
// conflict/stop analysis. It is graph policy, not a second conflict lifecycle.
type ConflictAnalysisPolicy struct {
	InvestigateStops bool
	ExecutorKey      string
	BudgetReference  string
	MaxAnalyses      uint32
	Retry            RetryPolicy
}
