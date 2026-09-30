package flow

import (
	"context"
	"database/sql"
)

// Existing context keys already identify an implementation/fix/perspective
// family. Review candidates and independent siblings have different keys.
func preservedSourceAccountingContext(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow, wanted string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT json_extract(definition,'$.ContextKey'),json_extract(definition,'$.Work.Stage') FROM flow_work_units WHERE project=? AND workflow_id=? AND session_purpose!=''`, project, workflow)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	all := map[string]bool{}
	implementation := map[string]bool{}
	for rows.Next() {
		var key, stage string
		if err = rows.Scan(&key, &stage); err != nil {
			return "", err
		}
		all[key] = true
		if stage == string(DevelopmentImplement) || stage == string(DevelopmentFix) {
			implementation[key] = true
		}
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if wanted != "" {
		if !all[wanted] {
			return "", ErrWorkUnit
		}
		return wanted, nil
	}
	if len(implementation) == 1 {
		for key := range implementation {
			return key, nil
		}
	}
	if len(all) == 1 {
		for key := range all {
			return key, nil
		}
	}
	if len(all) == 0 {
		return "", nil
	}
	return "", ErrWorkUnit
}
