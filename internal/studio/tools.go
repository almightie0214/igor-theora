package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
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
	RequestedTool, Reason, Impact string
	Lane                          LaneRef
	Run                           AgentRunID
	Invocation                    string
	ID                            string
	Tool                          string
	Path                          string
	Content                       []byte
	Source                        string
	Query                         string
	OriginRun                     AgentRunID `json:"origin_run,omitempty"`
	Offset                        int
	Limit                         int
	Files                         []PatchFile
	Executable                    string
	Args                          []string
	ActiveWork                    ActiveWorkUpdate
	dispatch                      string
}
type ToolResult struct {
	WriterEnded bool `json:",omitzero"`
	Run         AgentRunID
	Invocation  string
	Call        string
	Status      ToolStatus
	Output      []byte
	Digest      [32]byte
	Size        int
	Truncated   bool
	Error       string
}

// DispatchTool checks the immutable Crew allowlist even for direct calls. Durable
// intent precedes I/O; an interrupted call is never blindly replayed. This does
// not authorize process execution. ReconcileToolEffects reports unknown receipts
// through the trusted Flow quarantine port after executor admission stops.
func (s *Store) DispatchTool(ctx context.Context, c ToolCall) (ToolResult, error) {
	return s.dispatchTool(ctx, c, nil)
}

func (s *Store) dispatchTool(ctx context.Context, c ToolCall, authority *ToolEffectAuthority) (ToolResult, error) {
	if c.Tool == "process.run" && authority == nil {
		return ToolResult{}, errors.New("Tool denied")
	}
	if _, err := s.Manifest(ctx, c.Lane, c.Run); err != nil {
		return ToolResult{}, err
	}
	if c.Tool == "source.read" && validProjectSourceHandle(c.Source) {
		m, err := s.authorizeTool(ctx, c)
		if err != nil {
			return ToolResult{}, err
		}
		if _, err = s.readProjectSource(ctx, m.Admission.Lane.Room.Project, c.Source, c.Offset, c.Limit); err != nil {
			result := ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID}
			fileToolResult(c, &result, nil, err)
			return result, nil
		}
	}
	if c.Tool != "process.run" {
		if result, err := s.exactFileToolReceipt(ctx, c); !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
	}
	m, err := s.authorizeTool(ctx, c)
	if err != nil {
		return ToolResult{}, err
	}
	if err := validateLoopEffect(ctx); err != nil {
		return ToolResult{}, err
	}
	if c.Tool == "tool.request" {
		return s.dispatchTemporaryRequest(ctx, c, m)
	}
	var out ToolResult
	err = s.temporaryToolUse(ctx, m, c.Tool, func() error {
		var e error
		out, e = s.dispatchAuthorizedTool(ctx, c, authority)
		return e
	})
	return out, err
}

func (s *Store) dispatchAuthorizedTool(ctx context.Context, c ToolCall, authority *ToolEffectAuthority) (ToolResult, error) {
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
	return s.dispatchFileTool(ctx, m, c, authority)
}

func (s *Store) dispatchFileTool(ctx context.Context, m RunManifest, c ToolCall, authority *ToolEffectAuthority) (ToolResult, error) {
	var result ToolResult
	execute := func() (bool, error) {
		var err error
		result, err = s.executeFileToolCall(ctx, m, c)
		return result.Status != ToolEffectUnknown, err
	}
	var err error
	if workspaceMutatingTool(c.Tool) && authority != nil && authority.WithWorkspaceWrite != nil {
		err = authority.WithWorkspaceWrite(ctx, string(c.Run)+"-"+c.ID, execute)
	} else {
		_, err = execute()
	}
	if err != nil && result.Run == "" {
		result = ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolFailed}
	}
	return result, err
}

func (s *Store) executeFileToolCall(ctx context.Context, m RunManifest, c ToolCall) (ToolResult, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return ToolResult{}, err
	}
	digest := sha256.Sum256(data)
	r := ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolEffectUnknown}
	fresh, err := s.beginFileToolCall(ctx, c, digest, &r)
	if err != nil || !fresh {
		return r, err
	}
	var source []byte
	err = validateLoopEffect(ctx)
	attempted := err == nil
	if attempted {
		source, err = s.executeFileTool(ctx, m, c)
	}
	source = fileToolResult(c, &r, source, err)
	r.WriterEnded = true // The synchronous writer returned; partial effects remain unknown.
	if !attempted {
		r.Status = ToolFailed
	} // This intent owner never entered the filesystem effect.
	receipt, err := json.Marshal(r)
	if err != nil {
		return ToolResult{}, err
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var prepared *preparedRunLogBatch
	if c.dispatch != "" {
		value, prepareErr := prepareRunLogUpdate(c.Run, c.dispatch, publicRunLogUpdate("call/"+c.ID+"/receipt", c.Invocation, "call", c.ID, "call_receipt", c.Tool, string(r.Status)))
		if prepareErr != nil {
			return ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolEffectUnknown}, prepareErr
		}
		prepared = &value
	}
	var publication runLogCommit
	err = s.transactionAfterCommit(persist, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(persist, `UPDATE studio_tool_calls SET receipt=?,source=? WHERE run_id=? AND call_id=?`, receipt, source, c.Run, c.ID)
		if e != nil {
			return e
		}
		// Successful reads change receipt/log evidence, not execution projections.
		if c.Tool == "workspace.read" && r.Status == ToolSucceeded {
			s.metadataPending = metadataLogOnly
		}
		if c.Tool == "source.read" && r.Status == ToolSucceeded && validProjectSourceHandle(c.Source) {
			if e = recordOpenedRetrievalTx(persist, tx, c, r); e != nil {
				return e
			}
		}
		if prepared == nil {
			return nil
		}
		return publication.appendPreparedTx(persist, tx, *prepared)
	}, func() { publication.publishLocked(s) })
	err = toolPersistenceError(err)
	if err != nil {
		return ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolEffectUnknown}, err
	}
	return r, nil
}

func (s *Store) beginFileToolCall(ctx context.Context, c ToolCall, digest [32]byte, r *ToolResult) (fresh bool, err error) {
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
			return json.Unmarshal(receipt, r)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return toolPersistenceError(e)
		}
		receipt, e = json.Marshal(r)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, c.ID, digest[:], receipt)
		if e == nil && c.Tool == "workspace.read" {
			s.metadataPending = metadataLogOnly
		}
		fresh = e == nil
		return toolPersistenceError(e)
	})
	err = toolTransactionPersistenceError(err)
	return
}

func workspaceMutatingTool(tool string) bool {
	return tool == "workspace.write" || tool == "workspace.patch"
}

func (s *Store) toolSource(ctx context.Context, c ToolCall) (out []byte, err error) {
	if !validKey(c.Source) || c.Limit < 1 {
		return nil, errors.New("exact source and bounded range required")
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return nil, err
	}
	if sharedContextSource(c.Source) {
		return s.reopenSharedContextSource(ctx, m, c)
	}
	if m.Admission.Review != nil {
		return s.reviewerEvidenceSource(ctx, m, c)
	}
	if strings.HasPrefix(c.Source, "input:") {
		material := m.Admission.Origin.WorkExecution.Material
		if material == nil {
			return nil, ErrConflict
		}
		input, ok := material.Inputs[strings.TrimPrefix(c.Source, "input:")]
		if !ok {
			return nil, invalidArgument("unknown input source; use an ExactOpen handle from the provided Inputs", []ToolFieldIssue{{Name: "source", Issue: "invalid"}})
		}
		if sha256.Sum256(input.Payload) != input.Digest || c.Offset > len(input.Payload) {
			return nil, ErrConflict
		}
		return slices.Clone(input.Payload[c.Offset : c.Offset+min(c.Limit, len(input.Payload)-c.Offset)]), nil
	}
	origin := c.OriginRun
	if origin == "" {
		origin = c.Run
	}
	return s.reopenToolSource(ctx, m, origin, c.Source, c.Offset, c.Limit)
}

func sharedContextSource(source string) bool {
	return validProjectSourceHandle(source) || strings.HasPrefix(source, contextArchivePrefix)
}

func (s *Store) reopenSharedContextSource(ctx context.Context, manifest RunManifest, call ToolCall) ([]byte, error) {
	if validProjectSourceHandle(call.Source) {
		read, readErr := s.readProjectSource(ctx, manifest.Admission.Lane.Room.Project, call.Source, call.Offset, call.Limit)
		if readErr != nil {
			return nil, readErr
		}
		binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
		read.Observation = newRetrievalObservation(call.Run, call.Invocation, binding, retrievalOpened).Reference
		return encodeProjectSourceRead(read)
	}
	if call.OriginRun != "" && call.OriginRun != call.Run {
		return nil, ErrConflict
	}
	return s.reopenContextArchive(ctx, manifest, call.Source, call.Offset, call.Limit)
}

func (s *Store) authorizeTool(ctx context.Context, c ToolCall) (RunManifest, error) {
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return RunManifest{}, err
	}
	if m.Admission.Review != nil && !slices.Contains([]string{"workspace.read", "workspace.diff", "source.read", "context.search"}, c.Tool) {
		return RunManifest{}, permissionDeniedError(errors.New("Reviewer Tool denied"))
	}
	if c.Tool == "workspace.diff" && m.Admission.Review == nil {
		return RunManifest{}, permissionDeniedError(errors.New("fixed Reviewer candidate required"))
	}
	if c.Tool == "tool.request" && (s.temporaryTools == nil || s.temporaryTools.Request == nil) {
		return m, capabilityUnavailableError(ErrUnavailable)
	}
	defs, err := s.composeAdmittedTools(ctx, m, false)
	if err != nil {
		return RunManifest{}, err
	}
	allowed := false
	for _, definition := range defs {
		if definition.Name == c.Tool {
			allowed = true
		}
	}
	if !allowed || !slices.Contains([]string{"workspace.read", "workspace.diff", "workspace.write", "workspace.patch", "process.run", "source.read", "context.search", "tool.request"}, c.Tool) {
		return RunManifest{}, permissionDeniedError(errors.New("Tool denied"))
	}
	if err := validateBrokerCall(c); err != nil {
		return RunManifest{}, invalidArgument(err.Error(), nil)
	}
	return m, nil
}

func validateBrokerCall(c ToolCall) error {
	if !validKey(c.ID) || !validKey(c.Invocation) || len(c.Content) > MaxToolSourceBytes || c.Offset < 0 || c.Limit < 0 || c.Limit > MaxToolOutputBytes {
		return errors.New("invalid Tool call bounds")
	}
	if c.Tool == "workspace.diff" && invalidToolRange(c) {
		return errors.New("bounded diff range required")
	}
	if c.Tool == "workspace.patch" {
		return validatePatch(c.Files)
	}
	if c.Tool == "tool.request" {
		return validateTemporaryRequest(c)
	}
	if c.Tool == "process.run" {
		return validateProcessRequest(processRequest{Call: c.ID, Invocation: c.Invocation, Executable: c.Executable, Args: c.Args})
	}
	if c.Tool == "context.search" && invalidContextSearchBounds(c) {
		return errors.New("invalid context search bounds")
	}
	return nil
}

func fileToolResult(c ToolCall, r *ToolResult, source []byte, err error) []byte {
	r.Status = ToolSucceeded
	if err != nil {
		r.Status = ToolFailed
		r.Error = err.Error()
		if c.Tool == "workspace.write" && errors.Is(err, errFileWriteUnknown) || errors.Is(err, errPatchUnknown) {
			r.Status = ToolEffectUnknown
		}
		if c.Tool != "workspace.patch" {
			source = nil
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

// Exact receipt retrieval is evidence only. It neither executes a Tool nor
// rechecks an expired grant as though that grant could authorize a new effect.
func (s *Store) exactFileToolReceipt(ctx context.Context, c ToolCall) (out ToolResult, err error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(raw)
	var stored, receipt []byte
	err = s.db.QueryRowContext(ctx, `SELECT request_digest,receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, c.ID).Scan(&stored, &receipt)
	if err != nil {
		return out, err
	}
	if string(stored) != string(digest[:]) {
		return out, ErrConflict
	}
	err = json.Unmarshal(receipt, &out)
	return
}
