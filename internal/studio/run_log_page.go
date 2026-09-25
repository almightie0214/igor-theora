package studio

// RunLogPage contains only the public observation DTO used by live delivery.
// Legacy fields remain empty until the browser reader moves to Batches in U5.
type RunLogPage struct {
	Manifest       ExecutionRun
	Executor       string
	Batches        []RunLogBatch
	Next           int64
	More           bool
	CoveredThrough int64
	Events         []ExecutionEvidence `json:"-"`
	Logs           []RunLogDetail      `json:"-"`
	Refreshed      int                 `json:"-"`
}
