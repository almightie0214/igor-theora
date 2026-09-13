package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const MaxToolOutputBytes = 32 * 1024
const MaxToolSourceBytes = 4 * 1024 * 1024

type ToolStatus string

const (
	ToolSucceeded     ToolStatus = "succeeded"
	ToolFailed        ToolStatus = "failed"
	ToolEffectUnknown ToolStatus = "effect_unknown"
)

// ToolCall is supplied by the authenticated Run executor, not an authority grant.
// Source names a prior successful ToolCall in the same Run. Writes are create-only.
type ToolCall struct {
	Lane       LaneRef
	Run        AgentRunID
	Invocation string
	ID         string
	Tool       string
	Path       string
	Content    []byte
	Source     string
	Offset     int
	Limit      int
	Files      []PatchFile
	Executable string
	Args       []string
}
type ToolResult struct {
	Run        AgentRunID
	Invocation string
	Call       string
	Status     ToolStatus
	Output     []byte
	Digest     [32]byte
	Size       int
	Truncated  bool
	Error      string
	FileEffect *FileEffect `json:",omitempty"`
}

// DispatchTool checks the immutable Crew allowlist even for direct calls. Durable
// intent precedes I/O; an interrupted call is never blindly replayed. This does
// not authorize process execution. ReconcileToolEffects reports unknown receipts
// through the trusted Flow quarantine port after executor admission stops.
func (s *Store) DispatchTool(ctx context.Context, c ToolCall) (ToolResult, error) {
	return s.dispatchTool(ctx, c, nil)
}

func (s *Store) dispatchTool(ctx context.Context, c ToolCall, authority *ProcessToolAuthority) (ToolResult, error) {
	if err := validateLoopEffect(ctx); err != nil {
		return ToolResult{}, err
	}
	if c.Tool == "process.run" {
		if authority == nil {
			return ToolResult{}, errors.New("Tool denied")
		}
		return s.dispatchProcessTool(ctx, c, *authority)
	}
	m, err := s.authorizeTool(ctx, c)
	if err != nil {
		return ToolResult{}, err
	}
	ctx, cancelBudget, err := s.budgetEffectContext(ctx, m)
	if err != nil {
		return ToolResult{}, err
	}
	defer cancelBudget()
	data, err := json.Marshal(c)
	if err != nil {
		return ToolResult{}, err
	}
	digest := sha256.Sum256(data)
	r := ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolEffectUnknown}
	fresh := false
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := fenceToolExecutor(ctx, tx, c.Run, c.ID, false); e != nil {
			return e
		}
		var old, receipt []byte
		e := tx.QueryRowContext(ctx, `SELECT request_digest,receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, c.ID).Scan(&old, &receipt)
		if e == nil {
			if string(old) != string(digest[:]) {
				return ErrConflict
			}
			return decodeConfirmedFileResult(ctx, tx, c.Run, c.ID, receipt, &r)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		receipt, e = json.Marshal(r)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, c.ID, digest[:], receipt)
		fresh = e == nil
		return e
	})
	if err != nil || !fresh {
		return r, err
	}
	var source []byte
	err = validateLoopEffect(ctx)
	attempted := err == nil
	returned := false
	if attempted {
		ctx, err = s.fileExecutionContext(ctx, m, c, data)
		if err == nil {
			source, err = s.executeFileTool(ctx, m, c)
			returned = true
		}
	}
	if trace := fileTrace(ctx); trace != nil {
		r.FileEffect = &trace.effect
	}
	source = fileToolResult(c, &r, source, err)
	if !attempted {
		r.Status = ToolFailed
	} // This intent owner never entered the filesystem effect.
	err = s.persistFileResult(ctx, c, r, source, returned)
	if err != nil {
		return ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolEffectUnknown}, err
	}
	return r, nil
}

func (s *Store) toolSource(ctx context.Context, c ToolCall) (out []byte, err error) {
	if !validKey(c.Source) || c.Limit < 1 {
		return nil, errors.New("exact source and bounded range required")
	}
	if strings.HasPrefix(c.Source, "input:") {
		m, e := s.Manifest(ctx, c.Lane, c.Run)
		if e != nil {
			return nil, e
		}
		material := m.Admission.Origin.NodeRun.Material
		if material == nil {
			return nil, ErrConflict
		}
		input, ok := material.Inputs[strings.TrimPrefix(c.Source, "input:")]
		if !ok || sha256.Sum256(input.Payload) != input.Digest || c.Offset > len(input.Payload) {
			return nil, ErrConflict
		}
		return slices.Clone(input.Payload[c.Offset : c.Offset+min(c.Limit, len(input.Payload)-c.Offset)]), nil
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var receipt, source []byte
		if e := tx.QueryRowContext(ctx, `SELECT receipt,source FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, c.Source).Scan(&receipt, &source); e != nil {
			return e
		}
		var r ToolResult
		if e := json.Unmarshal(receipt, &r); e != nil {
			return e
		}
		if r.Status != ToolSucceeded || sha256.Sum256(source) != r.Digest || c.Offset > len(source) {
			return errors.New("source unavailable")
		}
		out = slices.Clone(source[c.Offset : c.Offset+min(c.Limit, len(source)-c.Offset)])
		return nil
	})
	return
}

func (s *Store) authorizeTool(ctx context.Context, c ToolCall) (RunManifest, error) {
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return RunManifest{}, err
	}
	if m.Admission.Review != nil && c.Tool != "workspace.read" {
		return RunManifest{}, errors.New("Reviewer Tool denied")
	}
	var crew struct{ Tools []string }
	if err = json.Unmarshal(m.Admission.Crew, &crew); err != nil {
		return RunManifest{}, err
	}
	if !slices.Contains(crew.Tools, c.Tool) || !slices.Contains([]string{"workspace.read", "workspace.write", "workspace.patch", "process.run", "source.read"}, c.Tool) {
		return RunManifest{}, errors.New("Tool denied")
	}
	if !validKey(c.ID) || !validKey(c.Invocation) || len(c.Content) > MaxToolSourceBytes || c.Offset < 0 || c.Limit < 0 || c.Limit > MaxToolOutputBytes {
		return RunManifest{}, errors.New("invalid Tool call bounds")
	}
	if c.Tool == "workspace.patch" {
		err = validatePatch(c.Files)
	}
	if c.Tool == "process.run" {
		err = validateProcessRequest(processRequest{Call: c.ID, Invocation: c.Invocation, Executable: c.Executable, Args: c.Args})
	}
	return m, err
}

func fileToolResult(c ToolCall, r *ToolResult, source []byte, err error) []byte {
	r.Status = ToolSucceeded
	if err != nil {
		r.Status = ToolFailed
		r.Error = err.Error()
		if errors.Is(err, errFileUnknown) || errors.Is(err, errPatchUnknown) {
			r.Status = ToolEffectUnknown
			if r.FileEffect != nil {
				r.FileEffect.State = "unknown"
			}
		}
		if c.Tool != "workspace.patch" {
			source = nil
		}
		if c.Tool == "workspace.write" && r.FileEffect != nil {
			source, _ = json.Marshal(struct {
				Error  string
				Effect *FileEffect
			}{r.Error, r.FileEffect})
		}
		if len(source) == 0 {
			source = []byte(r.Error)
		}
	}
	r.Size = len(source)
	r.Digest = sha256.Sum256(source)
	r.Output = source
	if len(r.Output) > MaxToolOutputBytes && c.Tool != "workspace.patch" {
		r.Output = r.Output[:MaxToolOutputBytes]
		r.Truncated = true
	}
	return source
}
