package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// A retry of the same review retains only that reviewer's session. An exact
// candidate/packet change requires new review work and never imports this Lane.
func (s *Store) continueReviewer(ctx context.Context, request NodeRunRequest, c AdmissionCommand) (RunManifest, error) {
	if request.ContinuationRun == "" && len(request.ReplacedRuns) == 0 {
		return s.Admit(ctx, c)
	}
	previous, err := s.WorkSession(ctx, request)
	if errors.Is(err, sql.ErrNoRows) && request.ContinuationRun == "" {
		request.ReplacedRuns = nil
		c.Lane, err = s.reviewerWorkLane(ctx, ReviewerCommand{Request: request, Crew: c.Crew})
		if err != nil {
			return RunManifest{}, err
		}
		return s.Admit(ctx, c)
	}
	if err != nil {
		return RunManifest{}, err
	}
	old := previous.Admission
	if old.Review == nil {
		return RunManifest{}, ErrConflict
	}
	a, _ := json.Marshal(old.Review)
	b, _ := json.Marshal(c.review)
	if sha256.Sum256(a) != sha256.Sum256(b) {
		return RunManifest{}, ErrConflict
	}
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return RunManifest{}, err
	}
	if !continuationCrewAllowed(previous, result, c.Crew) {
		return RunManifest{}, ErrConflict
	}
	c.Lane, c.Execution, c.ContextView = old.Lane, old.Execution, old.ContextView
	c.Budget.PreviousRun = previous.ID
	if result.Run == "" {
		c.Budget.PreviousRun = previous.Admission.Budget.PreviousRun
	}
	q := c.Origin.NodeRun
	q.ContinuationRun, q.ReplacedRuns = request.ContinuationRun, request.ReplacedRuns
	q.Checkpoint, _ = json.Marshal(result.Progress)
	if result.Budget != nil {
		q.RemainingWork = result.Budget.RemainingWork
	}
	if err = s.recoverWorkLane(ctx, &c, previous); err != nil {
		return RunManifest{}, err
	}
	return s.Admit(ctx, c)
}

func (s *Store) reviewerWorkLane(ctx context.Context, c ReviewerCommand) (LaneRef, error) {
	q := c.Request
	if q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 {
		return LaneRef{}, nil
	}
	key := sha256.Sum256([]byte(q.Project + "\x00" + q.RunID))
	room, err := s.CreateRoom(ctx, q.Project, fmt.Sprintf("review-%x", key))
	if err != nil {
		return LaneRef{}, err
	}
	return s.CreateLane(ctx, room, c.Crew.agent, fmt.Sprintf("%x", c.Crew.contractDigest), "reviewer")
}
