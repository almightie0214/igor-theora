package flow

// TaskCompletionRecoveryDelivery distinguishes an owner receipt from a retryable
// owner wait or a command superseded by newer intent. A wait is never success.
type TaskCompletionRecoveryDelivery struct {
	Receipt                      *TaskCompletionRecoveryReceipt `json:",omitempty"`
	Owner, Reason, WakeCondition string
	Obsolete                     bool `json:",omitzero"`
}
