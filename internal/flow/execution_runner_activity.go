package flow

func (r *ExecutionRunner) beginActivity() (func(), bool) {
	if r.ports.BeginActivity != nil {
		return r.ports.BeginActivity()
	}
	return func() {}, true
}
