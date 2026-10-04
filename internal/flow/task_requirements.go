package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

var ErrRequirementsStale = errors.New("requirements_changed: confirm the new difference")
var ErrRequirementsPending = errors.New("requirements_waiting_for_safe_boundary")

type TaskRequirementsQuery struct {
	Project              ProjectKey
	Goal                 GoalID
	Task                 TaskID
	Original, Effective  string
	RequirementsRevision uint64
	Graph                GraphRevision
	WorkflowRun          string
	Amendments           []TaskRequirementsReceipt
}

type TaskRequirementsPreview struct {
	Project              ProjectKey
	Goal                 GoalID
	Task                 TaskID
	Effective, Proposed  string
	RequirementsRevision uint64
	Graph                GraphRevision
	WorkflowRun          string
	Observation          [32]byte
	Sources              []WorkRecoveryBinding
}

type TaskRequirementsCommand struct {
	CommandID string
	Preview   TaskRequirementsPreview
}

type TaskRequirementsReceipt struct {
	Kind, CommandID, Principal, State string
	Preview                           TaskRequirementsPreview
	RequirementsRevision              uint64
	Graph                             GraphRevision
}

// QueryTaskRequirements keeps authored history distinct from current execution input.
func (r Root) QueryTaskRequirements(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) (out TaskRequirementsQuery, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		b, original, e := requirementsBundles(ctx, tx, project, goal, task)
		if e != nil {
			return e
		}
		t := lineageTask(b, task)
		out = TaskRequirementsQuery{Project: project, Goal: goal, Task: task, Original: objectiveMaterial(original.Objective, original.Description), Effective: objectiveMaterial(t.Objective, t.Description), RequirementsRevision: b.Graph.Revision, Graph: b.Graph, WorkflowRun: t.Workflow.WorkflowRun}
		out.Amendments, e = requirementsReceipts(ctx, tx, project, goal, task)
		if e != nil {
			return e
		}
		for i := range out.Amendments {
			receipt := &out.Amendments[i]
			if receipt.State == "adopted" {
				continue
			}
			current, previewErr := previewTaskRequirements(ctx, tx, project, goal, task, receipt.Preview.Proposed)
			if previewErr != nil && !errors.Is(previewErr, ErrInvalidResult) {
				return previewErr
			}
			if previewErr != nil || commandDigest("preview", current) != commandDigest("preview", receipt.Preview) {
				receipt.State = "confirmation_required"
			}
		}
		return nil
	})
	return
}

func (r Root) PreviewTaskRequirements(ctx context.Context, caller ExecutionControlCaller, project ProjectKey, goal GoalID, task TaskID, proposed string) (out TaskRequirementsPreview, err error) {
	if err = caller.validate(project); err != nil {
		return
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if blank(proposed) || !utf8.ValidString(proposed) || len(proposed) > 128*1024 {
		return out, ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = previewTaskRequirements(ctx, tx, project, goal, task, proposed)
		return e
	})
	return
}

func (r Root) ApproveTaskRequirements(ctx context.Context, caller ExecutionControlCaller, c TaskRequirementsCommand) (out TaskRequirementsReceipt, err error) {
	p := c.Preview
	if err = caller.validate(p.Project); err != nil {
		return
	}
	if err = validateCommandIdentity(p.Project, c.CommandID); err != nil {
		return
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("task_requirements_approval", struct {
		Command   TaskRequirementsCommand
		Principal string
	}{c, caller.Principal})
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, p.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		current, e := previewTaskRequirements(ctx, tx, p.Project, p.Goal, p.Task, p.Proposed)
		if e != nil {
			return e
		}
		if commandDigest("preview", current) != commandDigest("preview", p) {
			return ErrRequirementsStale
		}
		out = TaskRequirementsReceipt{Kind: "task_requirements_approved", CommandID: c.CommandID, Principal: caller.Principal, State: "approved_pending", Preview: p, RequirementsRevision: p.RequirementsRevision, Graph: p.Graph}
		return persistCommand(ctx, tx, p.Project, c.CommandID, string(p.Task), "", digest, out)
	})
	return
}

// ApplyTaskRequirements changes requirements only. Start is a separate command.
// guard must fence Studio invocation/effect writers across commit, and must not reenter Flow.
func (r Root) ApplyTaskRequirements(ctx context.Context, caller ExecutionControlCaller, project ProjectKey, command string, guard func([]WorkRecoveryBinding, func([]WorkRecoveryBinding) error) error) (out TaskRequirementsReceipt, err error) {
	if err = caller.validate(project); err != nil {
		return
	}
	if r.store == nil || guard == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	var approved TaskRequirementsReceipt
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		approved, e = readRequirementsApproval(ctx, tx, project, command)
		if e != nil {
			return e
		}
		out, e = readRequirementsAdoption(ctx, tx, approved)
		return e
	})
	if err != nil || out.State == "adopted" {
		return
	}
	err = guard(approved.Preview.Sources, func(groups []WorkRecoveryBinding) error {
		return r.store.write(ctx, func(tx *sql.Tx) error {
			var e error
			out, e = adoptTaskRequirements(ctx, tx, &r.store.runtime, approved, groups)
			return e
		})
	})
	if err != nil {
		out = approved
	}
	return
}

func readRequirementsApproval(ctx context.Context, tx *sql.Tx, project ProjectKey, command string) (out TaskRequirementsReceipt, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT result_identity FROM flow_receipts WHERE project=? AND command_id=?`, project, command).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err == nil && (out.Kind != "task_requirements_approved" || out.Preview.Project != project || out.CommandID != command) {
		err = ErrIdempotencyConflict
	}
	return
}
func readRequirementsAdoption(ctx context.Context, tx *sql.Tx, approved TaskRequirementsReceipt) (out TaskRequirementsReceipt, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='task_requirements_adopted' AND json_extract(evidence,'$.CommandID')=?`, approved.Preview.Project, approved.Preview.Task, approved.CommandID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}
