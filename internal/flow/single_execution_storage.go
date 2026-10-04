package flow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// WithStorageTransaction is the startup-only owner boundary for the approved
// execution identity transition. Callers must already exclude all old writers.
// Foreign keys are disabled only on this dedicated connection, before BEGIN;
// every owner's data is checked before the paired transaction can commit.
func WithStorageTransaction(ctx context.Context, db *sql.DB, apply func(*sql.Tx) error) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer func() {
		_, restoreErr := conn.ExecContext(context.Background(), "PRAGMA foreign_keys=ON")
		err = errors.Join(err, restoreErr)
	}()
	var enabled int
	if err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 0 {
		return errors.New("execution storage transition requires foreign keys disabled before BEGIN")
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err = apply(tx); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	invalid := rows.Next()
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return err
	}
	if invalid {
		return errors.New("execution storage transition would violate a foreign key")
	}
	return tx.Commit()
}

type executionTableTransition struct {
	name, columns, oldColumns string
}

var executionTableTransitions = []executionTableTransition{
	{"flow_executions", "sequence,project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,fixed_inputs,fixed_policy,replay_class,origin", "sequence,project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin"},
	{"flow_execution_observations", "project,run_id,result_id,result_digest,result,receipt", "project,run_id,result_id,epoch,claim_token,result_digest,result,receipt"},
	{"flow_execution_resources", "project,run_id,resources", "project,run_id,resources"},
	{"flow_execution_stopped_dispatches", "project,run_id", "project,run_id,epoch,claim_token"},
}

// TransitionExecutionStorage removes obsolete execution authority columns and
// rebuilds their foreign keys. Original JSON/BLOB evidence is copied in SQL,
// never decoded or rewritten. Historical project-scoped IDs are retained.
func TransitionExecutionStorage(ctx context.Context, tx *sql.Tx) error {
	var old int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('flow_executions') WHERE name='epoch'`).Scan(&old); err != nil {
		return err
	}
	if old == 0 {
		return nil
	}
	var enabled int
	if err := tx.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 0 {
		return errors.New("execution transition must use WithStorageTransaction")
	}
	definitions, err := executionTransitionDefinitions(ctx)
	if err != nil {
		return err
	}
	var rebuild []executionTableTransition
	for _, table := range executionTableTransitions {
		exists, err := checkExecutionTransitionColumns(ctx, tx, table)
		if err != nil {
			return err
		}
		if exists {
			rebuild = append(rebuild, table)
		} else if _, err = tx.ExecContext(ctx, definitions[table.name]); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DROP VIEW flow_execution_records;
 DROP TRIGGER IF EXISTS flow_execution_operation_slot_fence;
 DROP TRIGGER IF EXISTS flow_execution_operation_insert_hold;
 DROP TRIGGER IF EXISTS flow_execution_operation_update_hold;
 DROP TRIGGER IF EXISTS flow_stopped_dispatch_slot_update;`); err != nil {
		return err
	}
	for _, table := range rebuild {
		if err = rebuildExecutionTable(ctx, tx, table, definitions[table.name]); err != nil {
			return err
		}
	}
	// Install the global identity constraint only after historical duplicate IDs
	// in different projects have been copied. New inserts cannot reuse any ID.
	restore := "DROP TABLE flow_claims; DROP TABLE flow_epochs;"
	for _, name := range executionTransitionObjects {
		restore += definitions[name] + ";"
	}
	_, err = tx.ExecContext(ctx, restore)
	return err
}

func checkExecutionTransitionColumns(ctx context.Context, tx *sql.Tx, table executionTableTransition) (bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM pragma_table_info(?) ORDER BY cid", table.name)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(names) == 0 && (table.name == "flow_execution_resources" || table.name == "flow_execution_stopped_dispatches") {
		return false, nil
	}
	if strings.Join(names, ",") != table.oldColumns {
		return false, fmt.Errorf("unsupported execution transition shape: %s", table.name)
	}
	return true, nil
}

func rebuildExecutionTable(ctx context.Context, tx *sql.Tx, table executionTableTransition, ddl string) error {
	if ddl == "" {
		return fmt.Errorf("missing execution table definition: %s", table.name)
	}
	// Only the obsolete dispatch authority tuple collapses to an execution stop
	// marker. Its original stop receipts remain unchanged in the command journal.
	distinct := ""
	if table.name == "flow_execution_stopped_dispatches" {
		distinct = "DISTINCT "
	}
	backup := "temp_execution_identity"
	query := "CREATE TEMP TABLE " + backup + " AS SELECT " + distinct + table.columns + " FROM " + table.name + ";"
	query += "DROP TABLE " + table.name + ";" + ddl + ";"
	query += "INSERT INTO " + table.name + "(" + table.columns + ") SELECT " + table.columns + " FROM " + backup + ";"
	query += "DROP TABLE " + backup + ";"
	_, err := tx.ExecContext(ctx, query)
	return err
}

var executionTransitionObjects = []string{
	"flow_execution_global_identity", "flow_executions_no_update", "flow_executions_no_delete",
	"flow_execution_observations_no_update", "flow_execution_observations_no_delete", "flow_execution_records",
}

// Resolve exact SQLite-normalized definitions from the current compiled owner
// DDL; table renaming would change quoting and undermine exact schema checking.
func executionTransitionDefinitions(ctx context.Context) (map[string]string, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, schemaSQL+executionResourceSchemaSQL+scopedExecutionControlSchemaSQL); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT name,sql FROM sqlite_master WHERE sql IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	definitions := make(map[string]string)
	for rows.Next() {
		var name, ddl string
		if err = rows.Scan(&name, &ddl); err != nil {
			return nil, err
		}
		definitions[name] = ddl
	}
	return definitions, rows.Err()
}
