package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// CheckAttemptSplit runs the application writer without retaining its effects,
// so a rejected split can be corrected before the advisor commits its choice.
func (s *Store) CheckAttemptSplit(ctx context.Context, ref graph.TaskRef, sourceID int64, body, choice string, at time.Time) (notice string, err error) {
	if sourceID <= 0 || at.IsZero() {
		return "", fmt.Errorf("split check requires source and time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() {
		rollback(tx, &err)
		if err != nil {
			notice = ""
		}
	}()
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return "", err
	}
	if err := checkAttemptAdvice(source, body); err != nil {
		return "", err
	}
	if err := checkAttemptAnswer(ctx, tx, source, body); err != nil {
		return "", err
	}
	var request int64
	if err := tx.QueryRowContext(ctx, `SELECT seq FROM events WHERE run_id=? AND kind='note' AND payload=? ORDER BY seq LIMIT 1`, sourceID, body).Scan(&request); err != nil {
		return "", err
	}
	d := Decision{Situation: body, Choice: choice}
	task, generation, err := attemptSplitExecution(ctx, tx, source, d)
	if err == nil {
		var value advisorValue
		if decode := json.Unmarshal([]byte(choice), &value); decode != nil {
			return decode.Error(), nil
		}
		if check := value.check(request, "failure", "succeeded"); check != nil {
			return check.Error(), nil
		}
		if value.Verdict != "split" {
			return "split check requires a split verdict", nil
		}
		err = writeAttemptSplit(ctx, tx, task, sourceID, d, generation, at)
	}
	var invalid *graph.SpecError
	if errors.As(err, &invalid) {
		return invalid.Error(), nil
	}
	return "", err
}
