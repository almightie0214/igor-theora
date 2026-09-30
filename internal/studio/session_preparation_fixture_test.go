package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Unit fixtures invoke the real preparation command explicitly before admission.
// The formal Bridge fixture obtains the independent Flow selection receipt.
func admitSessionFixture(s *Store, ctx context.Context, c AdmissionCommand) (RunManifest, error) {
	if c.Origin.Kind != OriginWorkExecution || c.Origin.WorkExecution == nil {
		return s.Admit(ctx, c)
	}
	q := *c.Origin.WorkExecution
	if q.ContextKey == "" {
		q.ContextKey = q.SessionPurpose
	}
	var p WorkSessionPreparation
	var err error
	if q.ContextSourceRun != "" {
		m, e := s.WorkExecutionManifest(ctx, q.Project, q.ContextSourceRun)
		if e != nil {
			return RunManifest{}, e
		}
		if m.Admission.SessionPreparation == nil {
			return RunManifest{}, ErrConflict
		}
		p = *m.Admission.SessionPreparation
	} else {
		facts, e := json.Marshal(q.Material)
		if e != nil {
			return RunManifest{}, e
		}
		command := fmt.Sprintf("fixture-preparation-%x", sha256.Sum256([]byte(q.RunID+"/"+q.WorkflowRun+"/"+q.SessionPurpose+"/"+q.ContextKey)))
		p, err = s.PrepareWorkSession(ctx, PrepareWorkSessionCommand{Project: q.Project, CommandID: command, WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Facts: facts}})
		if err != nil {
			return RunManifest{}, err
		}
	}
	bindFixtureSessionPreparation(&q, p)
	if saved, e := s.WorkExecutionManifest(ctx, q.Project, q.RunID); e == nil {
		q.SelectionCommand = saved.Admission.Origin.WorkExecution.SelectionCommand
	} else if !errors.Is(e, sql.ErrNoRows) {
		return RunManifest{}, e
	}
	c.Origin.WorkExecution = &q
	return s.Admit(ctx, c)
}

func bindFixtureSessionPreparation(q *WorkExecutionRequest, p WorkSessionPreparation) {
	if q.ContextKey == "" {
		q.ContextKey = q.SessionPurpose
	}
	q.SelectedSession, q.SelectionRevision, q.SelectionCommand, q.SessionPreparation, q.SessionHandoffDigest = p.Session, 1, "fixture-selection-"+q.RunID, p.ID, p.Digest
}
