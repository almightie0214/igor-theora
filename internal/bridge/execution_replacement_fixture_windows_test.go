//go:build theora_fixture && windows

package bridge

import (
	"database/sql"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Old receipt IDs stay unchanged; recovery must create a distinct current
// execution for the exact Project/Workflow/WorkUnit, never a cross-project match.
func hasReplacementExecution(t *testing.T, db *sql.DB, old flow.ExecutionRequest) bool {
	t.Helper()
	var found bool
	err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM flow_work_progress p
 JOIN flow_executions e ON e.project=p.project AND e.id=p.current_execution
 WHERE p.project=? AND p.workflow_id=? AND p.id=? AND e.id<>?)`,
		old.Project, old.WorkflowRun, old.WorkUnit, old.RunID).Scan(&found)
	if err != nil {
		t.Fatal(err)
	}
	return found
}
