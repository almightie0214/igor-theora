package flow

import (
	"database/sql"
	"strings"
	"testing"
)

// Preparing one work item must not sort or scan retained project executions.
// Test the production statement's SQLite access plan without timing thresholds.
func TestContinuationLookupUsesCurrentExecutionKey(t *testing.T) {
	ctx := t.Context()
	db := fileDatabase(t, storePath(t))
	s, err := newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, recordFixture); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO flow_work_units VALUES('p','eg','history','','unrelated history','implementation','{"ID":"history"}',x'01');
WITH RECURSIVE history(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM history WHERE n<500)
INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin)
SELECT 'p','historical-'||n,'eg','history','tg',1,1,'historical-token-'||n,x'01',x'02','side_effect_free',x'01' FROM history`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+currentContinuationQuery, "p", "eg", "n")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	keyedExecution := false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		t.Log(detail)
		if strings.Contains(detail, "TEMP B-TREE") || strings.HasPrefix(detail, "SCAN e") || (strings.HasPrefix(detail, "SEARCH e ") && !strings.Contains(detail, "project=? AND id=?")) {
			t.Errorf("continuation lookup grows with execution history: %s", detail)
		}
		keyedExecution = keyedExecution || (strings.HasPrefix(detail, "SEARCH e ") && strings.Contains(detail, "project=? AND id=?"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !keyedExecution {
		t.Error("continuation lookup did not use the current execution key")
	}
}
