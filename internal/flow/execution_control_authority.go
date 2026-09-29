package flow

import (
	"errors"
	"reflect"
)

var ErrExecutionControlAuthority = errors.New("execution_control_authority_required")

// ExecutionControlCaller is trusted server composition for operator-owned
// execution scope, Start/Stop, and pause controls.
type ExecutionControlCaller struct {
	Project           ProjectKey
	Principal         string
	Operator          bool
	AuthorityRevision string
}

func (a ExecutionControlCaller) validate(project ProjectKey) error {
	if !a.Operator || a.Project != project || blank(a.Principal) || blank(a.AuthorityRevision) {
		return ErrExecutionControlAuthority
	}
	if err := validateUTF8Value(reflect.ValueOf(a), "execution_control.caller"); err != nil {
		return err
	}
	return validateCommandIdentity(project, a.Principal)
}
