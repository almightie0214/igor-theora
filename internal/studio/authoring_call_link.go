package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

func validateAuthoringCallLink(ctx context.Context, tx *sql.Tx, edit AuthoringEdit) error {
	if edit.CallID == "" {
		return nil
	}
	var id string
	var revision uint64
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT c.case_id,c.revision,r.evidence FROM studio_authoring_call_links l JOIN studio_authoring_calls c USING(project,principal,request_id) JOIN studio_http_responses r ON r.call_id=l.call_id AND r.kind='response' WHERE l.project=? AND l.principal=? AND l.call_id=?`, edit.Project, edit.Principal, edit.CallID).Scan(&id, &revision, &raw)
	if err != nil {
		return err
	}
	if id != edit.Case || revision > edit.ExpectedRevision {
		return ErrConflict
	}
	var out DispatchEvidence
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	if parseAuthoringCallResult(edit.CallID, out, edit.Draft.GoalRevision).State != "completed" {
		return ErrConflict
	}
	return nil
}
