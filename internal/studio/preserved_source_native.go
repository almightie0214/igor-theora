package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func readPreservedNativeEvidence(ctx context.Context, c PreservedSourceCommand, files []PreservedSourceFile, current *sql.DB) (out PreservedSourceSeal, err error) {
	out = PreservedSourceSeal{Source: c.Source, Path: c.Path, Digest: c.Digest, Files: files, WriterEnded: true, WorkspacePreserved: true}
	preservedSourceLimitation(&out, "original Node progress has no current work contract; explicit fresh Start must retain this source")
	snapshot, cleanup, err := flow.PreservedSourceNativeSnapshot(ctx, c.Path, current)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, cleanup()) }()
	db, err := openPreservedNativeSource(ctx, snapshot)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err = readPreservedManifests(ctx, db, &out); err != nil {
		return out, err
	}
	if err = readPreservedNativeWriters(ctx, db, &out); err != nil {
		return out, err
	}
	if err = readPreservedAccounts(ctx, db, &out); err != nil {
		return out, err
	}
	return out, readPreservedCheckpoints(ctx, db, &out)
}

func readPreservedManifests(ctx context.Context, db *sql.DB, out *PreservedSourceSeal) error {
	// This exact native shape is deliberately not an active admission parser.
	rows, err := db.QueryContext(ctx, `SELECT run_id,project,node_run,admission FROM studio_runs ORDER BY run_id`)
	if err != nil {
		return fmt.Errorf("unsupported original native manifest: %w", err)
	}
	defer rows.Close()
	paths := map[string][2]string{}
	for rows.Next() {
		var run, project, execution string
		var raw []byte
		if err = rows.Scan(&run, &project, &execution, &raw); err != nil {
			return err
		}
		var native struct {
			Execution struct{ Workspace, Scratch string }
			Origin    struct {
				NodeRun struct{ WorkflowRun, RunID string }
			}
		}
		if !validKey(run) || !validKey(project) || !validKey(execution) || json.Unmarshal(raw, &native) != nil {
			return ErrConflict
		}
		out.Evidence = append(out.Evidence, PreservedSourceEvidence{Kind: "original_manifest", Identity: run, Digest: sha256.Sum256(raw), Raw: raw})
		if native.Execution.Workspace != "" {
			paths[native.Execution.Workspace] = [2]string{native.Origin.NodeRun.WorkflowRun, native.Origin.NodeRun.RunID}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, path := range slices.Sorted(func(yield func(string) bool) {
		for path := range paths {
			if !yield(path) {
				return
			}
		}
	}) {
		workspace, e := preservedWorkspace(ctx, path)
		workspace.Execution = paths[path][1]
		if e == nil {
			var evidence []PreservedSourceEvidence
			workspace, evidence, e = readOriginalNativeWorkspacePreservation(ctx, workspace, paths[path][0], paths[path][1])
			out.Evidence = append(out.Evidence, evidence...)
		}
		if e != nil {
			out.WorkspacePreserved = false
			preservedSourceLimitation(out, "latest workspace/index unavailable at "+path+": "+e.Error())
			continue
		}
		out.Workspaces = append(out.Workspaces, workspace)
	}
	return nil
}

func readPreservedNativeWriters(ctx context.Context, db *sql.DB, out *PreservedSourceSeal) error {
	rows, err := db.QueryContext(ctx, `SELECT 'process',run_id,call_id,receipt,NULL FROM studio_process_calls
 UNION ALL SELECT 'file',run_id,call_id,receipt,request_digest FROM studio_tool_calls ORDER BY 1,2,3`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var effect ToolEffect
		var raw, digest []byte
		if err = rows.Scan(&effect.Kind, &effect.Run, &effect.Call, &raw, &digest); err != nil {
			return err
		}
		if err = decodeToolEffect(&effect, raw, digest); err != nil {
			return err
		}
		out.Evidence = append(out.Evidence, PreservedSourceEvidence{Kind: effect.Kind, Identity: string(effect.Run) + "/" + effect.Call, Digest: sha256.Sum256(raw), Raw: raw})
		if !effect.LocalWriterEnded {
			out.WriterEnded = false
			preservedSourceLimitation(out, "writer/descendant termination unproved for "+string(effect.Run)+"/"+effect.Call)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	// Durable terminal loop evidence is separate from process/descendant evidence.
	var executing int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM studio_loops WHERE state='executing' OR result IS NULL`).Scan(&executing); err != nil {
		return err
	}
	if executing != 0 {
		out.WriterEnded = false
		preservedSourceLimitation(out, "original model/Tool loop lacks terminal writer evidence")
	}
	return nil
}

func readPreservedAccounts(ctx context.Context, db *sql.DB, out *PreservedSourceSeal) error {
	rows, err := db.QueryContext(ctx, `SELECT b.identity,b.head,b.summary,coalesce(w.project,''),coalesce(w.workflow,'') FROM studio_budget_accounts b LEFT JOIN studio_workflow_budget_accounts w ON w.identity=b.identity ORDER BY b.identity,w.project,w.workflow`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var account PreservedSourceAccount
		var raw []byte
		if err = rows.Scan(&account.Identity, &account.Head, &raw, &account.Project, &account.Workflow); err != nil {
			return err
		}
		if json.Unmarshal(raw, &account.Summary) != nil || account.Summary.Identity != account.Identity || !validKey(account.Head) {
			return ErrConflict
		}
		account.Digest = sha256.Sum256(raw)
		out.Accounts = append(out.Accounts, account)
		out.Evidence = append(out.Evidence, PreservedSourceEvidence{Kind: "native_budget_account", Identity: account.Identity, Digest: account.Digest, Raw: raw})
	}
	if len(out.Accounts) == 0 {
		preservedSourceLimitation(out, "native cumulative accounting unavailable; usage remains unknown")
	}
	return rows.Err()
}

func readPreservedCheckpoints(ctx context.Context, db *sql.DB, out *PreservedSourceSeal) error {
	rows, err := db.QueryContext(ctx, `SELECT id,evidence FROM flow_completion_checkpoints ORDER BY project,id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return err
		}
		if !json.Valid(raw) {
			return ErrConflict
		}
		out.Evidence = append(out.Evidence, PreservedSourceEvidence{Kind: "original_checkpoint", Identity: id, Digest: sha256.Sum256(raw), Raw: raw})
	}
	return rows.Err()
}

func preservedWorkspace(ctx context.Context, path string) (out PreservedSourceWorkspace, err error) {
	if !filepath.IsAbs(path) {
		return out, ErrConflict
	}
	out.Path = path
	out.Head, err = worktreeCommand(ctx, path, "rev-parse", "--verify", "HEAD")
	if err != nil || !exactGitOID(out.Head) {
		return out, errors.Join(ErrConflict, err)
	}
	index, err := worktreeCommand(ctx, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return out, err
	}
	out.IndexDigest, _, err = preservedFileDigest(index)
	if err != nil {
		return out, err
	}
	first, err := preservedWorkspaceFiles(path)
	if err != nil {
		return out, err
	}
	second, err := preservedWorkspaceFiles(path)
	if err != nil || first != second {
		return out, errors.Join(ErrConflict, err)
	}
	after, _, err := preservedFileDigest(index)
	if err != nil || after != out.IndexDigest {
		return out, errors.Join(ErrConflict, err)
	}
	out.Digest = first
	return out, nil
}

func preservedWorkspaceFiles(path string) ([32]byte, error) {
	h := sha256.New()
	err := filepath.WalkDir(path, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(path, name)
		if err != nil {
			return err
		}
		if rel == ".git" && entry.IsDir() {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			return nil
		}
		var raw []byte
		if entry.Type()&os.ModeSymlink != 0 {
			target, e := os.Readlink(name)
			if e != nil {
				return e
			}
			raw = []byte(target)
		} else {
			digest, _, e := preservedFileDigest(name)
			if e != nil {
				return e
			}
			raw = digest[:]
		}
		fmt.Fprintf(h, "%d:%s:%s:", len(rel), filepath.ToSlash(rel), entry.Type())
		_, err = h.Write(raw)
		return err
	})
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest, err
}

func samePreservedImmutableEvidence(first, next PreservedSourceSeal) bool {
	if first.Source != next.Source || first.Path != next.Path {
		return false
	}
	for _, saved := range first.Evidence {
		if !strings.HasPrefix(saved.Kind, "original_") {
			continue
		}
		found := slices.ContainsFunc(next.Evidence, func(item PreservedSourceEvidence) bool {
			return item.Kind == saved.Kind && item.Identity == saved.Identity && item.Digest == saved.Digest
		})
		if !found {
			return false
		}
	}
	for _, saved := range first.Accounts {
		if !slices.ContainsFunc(next.Accounts, func(item PreservedSourceAccount) bool {
			return item.Identity == saved.Identity && item.Head == saved.Head
		}) {
			return false
		}
	}
	return true
}
