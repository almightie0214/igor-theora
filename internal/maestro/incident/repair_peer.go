package incident

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func (p *processFlowPeer) AssessConflictRepair(ctx context.Context, project flow.ProjectKey, source string) (out RepairAssessment, err error) {
	var raw json.RawMessage
	err = p.call(ctx, "repair/assessment", struct {
		Project flow.ProjectKey
		Command string
	}{project, source}, &raw)
	if err != nil {
		return out, err
	}
	if err = validateAssessmentFields(raw); err != nil {
		return out, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(&out); err != nil {
		return out, err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return out, errors.New("incomplete repair assessment")
	}
	if out.Project != project || out.Notification != source {
		return out, ErrConflictIncident
	}
	return out, nil
}

func validateAssessmentFields(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, name := range []string{"Project", "Goal", "Task", "Notification", "Revision", "Target", "Head", "EffectsSettled", "BudgetAvailable", "PolicyReference", "ScopeReference", "AuthorityReference", "BudgetReference", "RemainingRepairs", "WithinScope", "GoalChange", "AuthorityChange", "IntegrationPolicyChange", "GraphRedesign", "Allowed", "Lineage"} {
		if value, ok := fields[name]; !ok || bytes.Equal(value, []byte("null")) {
			return errors.New("incomplete repair assessment")
		}
	}
	return nil
}
