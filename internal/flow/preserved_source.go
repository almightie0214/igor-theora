package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
)

const preservedSourceSchema = `
CREATE TABLE IF NOT EXISTS flow_preserved_source_intents (
 source TEXT PRIMARY KEY, project TEXT NOT NULL, workflow TEXT NOT NULL, task TEXT NOT NULL,
 context_key TEXT NOT NULL, command TEXT NOT NULL, request BLOB NOT NULL,
 connected INTEGER NOT NULL DEFAULT 0 CHECK(connected IN (0,1))
);
CREATE TABLE IF NOT EXISTS flow_preserved_sources (
 source TEXT PRIMARY KEY, path TEXT NOT NULL UNIQUE, request BLOB NOT NULL,
 receipt BLOB NOT NULL, connection BLOB, failure TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS flow_preserved_source_holds (
 source TEXT NOT NULL REFERENCES flow_preserved_sources(source), identity TEXT NOT NULL,
 resources BLOB NOT NULL, native BLOB NOT NULL, kind TEXT NOT NULL,
 PRIMARY KEY(source,identity)
);
CREATE TABLE IF NOT EXISTS flow_preserved_source_commands (
 source TEXT NOT NULL REFERENCES flow_preserved_sources(source), command TEXT NOT NULL,
 request BLOB NOT NULL, receipt BLOB NOT NULL, PRIMARY KEY(source,command)
);
`

type PreservedSourceFile struct {
	Path    string
	Size    int64
	Digest  [32]byte
	Missing bool
}

type PreservedSourceCommand struct {
	Source, Command, Path string
	Digest                [32]byte
	OrchestrationDigest   [32]byte
	Files                 []PreservedSourceFile
}

type PreservedSourceWorkflow struct {
	Project  ProjectKey
	Workflow string
	Goal     GoalID
	Task     TaskID
}

type PreservedSourceProtectionReceipt struct {
	Source, Command, Path string
	Digest, ReceiptDigest [32]byte
	Workflows             []PreservedSourceWorkflow
	Holds                 int
	ProgressLimitation    string
}

type preservedSourceHold struct {
	Identity, Kind string
	Resources      ExecutionResources
	Native         json.RawMessage
}

// ProtectPreservedSource installs actual native reservations before Studio
// accounting or workspace connection. Partial connection never grants admission.
func (r Root) ProtectPreservedSource(ctx context.Context, c PreservedSourceCommand, guard func(context.Context, string) error) (out PreservedSourceProtectionReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if blank(c.Source) || blank(c.Command) || guard == nil {
		return out, ErrStaleRun
	}
	request, _ := json.Marshal(c)
	var replay bool
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior, raw []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_sources WHERE source=?`, c.Source).Scan(&prior, &raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if string(prior) != string(request) {
			return ErrStaleRun
		}
		replay = true
		return json.Unmarshal(raw, &out)
	})
	if err != nil || replay {
		return out, err
	}
	if err = guard(ctx, c.Path); err != nil {
		return out, err
	}
	if err = verifyPreservedSourceFiles(c); err != nil {
		return out, err
	}
	snapshot, cleanup, err := PreservedSourceNativeSnapshot(ctx, c.Path, r.store.db)
	if err != nil {
		return out, err
	}
	defer cleanup()
	holds, workflows, err := readPreservedFlowSource(ctx, snapshot)
	if err != nil {
		return out, err
	}
	if err = verifyPreservedSourceFiles(c); err != nil {
		return out, err
	}
	out = PreservedSourceProtectionReceipt{Source: c.Source, Command: c.Command, Path: c.Path, Digest: c.Digest, Workflows: workflows, Holds: len(holds), ProgressLimitation: "original Node progress is retained as evidence; current work requires explicit registration or fresh Start"}
	identity, _ := json.Marshal(out)
	out.ReceiptDigest = sha256.Sum256(identity)
	raw, _ := json.Marshal(out)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior, saved []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_sources WHERE source=?`, c.Source).Scan(&prior, &saved)
		if e == nil {
			if string(prior) != string(request) {
				return ErrStaleRun
			}
			return json.Unmarshal(saved, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO flow_preserved_sources(source,path,request,receipt) VALUES(?,?,?,?)`, c.Source, c.Path, request, raw); e != nil {
			return e
		}
		for _, hold := range holds {
			resources, _ := json.Marshal(hold.Resources)
			if _, e = tx.ExecContext(ctx, `INSERT INTO flow_preserved_source_holds VALUES(?,?,?,?,?)`, c.Source, hold.Identity, resources, []byte(hold.Native), hold.Kind); e != nil {
				return e
			}
		}
		return nil
	})
	return out, err
}

func verifyPreservedSourceFiles(c PreservedSourceCommand) error {
	if !filepath.IsAbs(c.Path) || len(c.Files) != 3 {
		return ErrStaleRun
	}
	physical, err := filepath.EvalSymlinks(c.Path)
	if err != nil || filepath.Clean(physical) != filepath.Clean(c.Path) {
		return errors.Join(ErrStaleRun, err)
	}
	raw, _ := json.Marshal(c.Files)
	if sha256.Sum256(raw) != c.Digest {
		return ErrStaleRun
	}
	for i, suffix := range []string{"", "-wal", "-shm"} {
		item := c.Files[i]
		if item.Path != c.Path+suffix || (i == 0 && item.Missing) {
			return ErrStaleRun
		}
		if err = verifyPreservedSourceFile(item); err != nil {
			return err
		}
	}
	return nil
}

func verifyPreservedSourceFile(item PreservedSourceFile) error {
	file, err := os.Open(item.Path)
	if item.Missing {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if file != nil {
			_ = file.Close()
		}
		return ErrStaleRun
	}
	if err != nil {
		return err
	}
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	err = errors.Join(err, file.Close())
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	if err != nil || size != item.Size || digest != item.Digest {
		return errors.Join(ErrStaleRun, err)
	}
	return nil
}

func openPreservedFlowSource(ctx context.Context, path string) (*sql.DB, error) {
	p := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	query := u.Query()
	query.Set("mode", "ro")
	query.Add("_pragma", "query_only(1)")
	u.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = db.PingContext(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

func readPreservedFlowSource(ctx context.Context, path string) (holds []preservedSourceHold, workflows []PreservedSourceWorkflow, err error) {
	db, err := openPreservedFlowSource(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	shape, e := db.QueryContext(ctx, `SELECT u.node_id,c.source_attempt FROM flow_work_units u LEFT JOIN flow_completion_checkpoints c ON c.workflow_id=u.workflow_id LIMIT 0`)
	if e != nil {
		return nil, nil, e
	}
	if e = shape.Close(); e != nil {
		return nil, nil, e
	}
	holds, err = readPreservedFlowHolds(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT project,id,goal_id,task_id FROM flow_workflows ORDER BY project,id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var workflow PreservedSourceWorkflow
		if err = rows.Scan(&workflow.Project, &workflow.Workflow, &workflow.Goal, &workflow.Task); err != nil {
			return nil, nil, err
		}
		workflows = append(workflows, workflow)
	}
	return holds, workflows, rows.Err()
}

func readPreservedFlowHolds(ctx context.Context, db *sql.DB) (out []preservedSourceHold, err error) {
	rows, err := db.QueryContext(ctx, `SELECT 'slot',project||'/'||run_id,resources,resources FROM flow_execution_resources
 UNION ALL SELECT 'handoff',project||'/'||source_run,resources,resources FROM flow_development_handoffs WHERE claimed_run IS NULL
 UNION ALL SELECT 'operation',o.project||'/'||o.run_id||'/'||o.operation_id,
 json_object('EffectKeys',json_array(o.effect_key)),o.claim FROM flow_execution_operations o WHERE o.state!='settled' ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item preservedSourceHold
		var resources []byte
		if err = rows.Scan(&item.Kind, &item.Identity, &resources, &item.Native); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(resources, &item.Resources); err != nil {
			return nil, err
		}
		item.Resources.OperationKeys = nil
		item.Resources, err = normalizeResourceScope(item.Resources)
		if err != nil {
			return nil, err
		}
		item.Identity = item.Kind + "/" + item.Identity
		out = append(out, item)
	}
	return out, rows.Err()
}
