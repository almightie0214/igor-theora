package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	activeWorkContentID    = "protected-context-active-work"
	OwnerBriefingContentID = "dynamic-context-owner-briefing"
	maxActiveWorkItems     = 16
	maxActiveWorkText      = 2048
)

const activeWorkSchema = `
CREATE TABLE IF NOT EXISTS studio_active_work_updates (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 call_id TEXT NOT NULL,
 request_digest BLOB NOT NULL,
 view_id TEXT NOT NULL,
 result BLOB NOT NULL,
 PRIMARY KEY(run_id,call_id),
 FOREIGN KEY(run_id,view_id) REFERENCES studio_context_views(run_id,view_id)
);
CREATE TRIGGER IF NOT EXISTS studio_active_work_no_update BEFORE UPDATE ON studio_active_work_updates BEGIN SELECT RAISE(ABORT,'immutable active work update'); END;
CREATE TRIGGER IF NOT EXISTS studio_active_work_no_delete BEFORE DELETE ON studio_active_work_updates BEGIN SELECT RAISE(ABORT,'retained active work update'); END;
`

type ActiveWorkSource struct {
	OriginRun    AgentRunID `json:"origin_run"`
	Invocation   string     `json:"invocation"`
	Call         string     `json:"call"`
	Receipt      string     `json:"receipt"`
	OutputDigest string     `json:"output_digest"`
	OriginalSize uint64     `json:"original_size"`
}

type ActiveWorkUpdate struct {
	Decisions       []string           `json:"decisions"`
	OpenQuestions   []string           `json:"open_questions"`
	NextJudgment    string             `json:"next_judgment"`
	RequiredSources []ActiveWorkSource `json:"required_sources"`
}

type ActiveWork struct {
	State  ActiveWorkUpdate `json:"state"`
	Digest [32]byte         `json:"digest"`
}

type activeWorkResult struct {
	ContextView string   `json:"context_view"`
	StateDigest [32]byte `json:"state_digest"`
}

func validateActiveWorkUpdate(update ActiveWorkUpdate) error {
	if len(update.Decisions) > maxActiveWorkItems || len(update.OpenQuestions) > maxActiveWorkItems || len(update.RequiredSources) > maxActiveWorkItems {
		return ErrConflict
	}
	if err := validateActiveWorkText(update.Decisions, update.OpenQuestions, []string{update.NextJudgment}); err != nil {
		return err
	}
	if err := validateActiveWorkSourceInputs(update.RequiredSources); err != nil {
		return err
	}
	raw, err := json.Marshal(update)
	if err != nil || len(raw) > MaxEntryBytes {
		return ErrContextCapacity
	}
	return nil
}

func validateActiveWorkText(groups ...[]string) error {
	for _, values := range groups {
		for _, value := range values {
			if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxActiveWorkText || strings.TrimSpace(value) != value {
				return ErrConflict
			}
		}
	}
	return nil
}

func validateActiveWorkSourceInputs(sources []ActiveWorkSource) error {
	seen := make(map[string]bool, len(sources))
	for _, source := range sources {
		if !validActiveWorkSourceInput(source) || seen[source.Call] {
			return ErrConflict
		}
		seen[source.Call] = true
	}
	return nil
}

func validActiveWorkSourceInput(source ActiveWorkSource) bool {
	digest, err := hex.DecodeString(source.OutputDigest)
	return source.OriginRun != "" && validKey(source.Invocation) && validKey(source.Call) && validKey(source.Receipt) && err == nil && len(digest) == sha256.Size && !allZero(digest)
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}

func activeWorkDigest(update ActiveWorkUpdate) ([32]byte, error) {
	raw, err := json.Marshal(update)
	return sha256.Sum256(raw), err
}

func (s *Store) applyActiveWorkUpdate(ctx context.Context, lane LaneRef, call ToolCall) (out ToolResult, err error) {
	if call.Tool != "context.update" || call.Run == "" || !validKey(call.ID) || !validKey(call.Invocation) {
		return out, ErrConflict
	}
	if err = validateActiveWorkUpdate(call.ActiveWork); err != nil {
		return out, err
	}
	rawCall, err := json.Marshal(call)
	if err != nil {
		return out, err
	}
	requestDigest := sha256.Sum256(rawCall)
	if out, found, replayErr := s.activeWorkReplay(ctx, lane, call, requestDigest); replayErr != nil || found {
		return out, replayErr
	}
	manifest, err := s.Manifest(ctx, lane, call.Run)
	if err != nil {
		return out, err
	}
	exactOpen := len(call.ActiveWork.RequiredSources) == 0
	if !exactOpen {
		exactOpen, err = s.toolSourceAvailable(ctx, manifest, true)
		if err != nil {
			return out, err
		}
	}
	origins, err := s.authorizedActiveWorkOrigins(ctx, manifest, call.ActiveWork.RequiredSources)
	if err != nil {
		return out, err
	}
	out, err = s.commitActiveWorkUpdate(ctx, lane, call, manifest, exactOpen, origins, requestDigest)
	return out, err
}

func (s *Store) authorizedActiveWorkOrigins(ctx context.Context, manifest RunManifest, sources []ActiveWorkSource) (map[AgentRunID]bool, error) {
	origins := map[AgentRunID]bool{manifest.ID: true}
	for _, source := range sources {
		if origins[source.OriginRun] {
			continue
		}
		bound, err := s.authorizedContinuationToolSource(ctx, manifest, source.OriginRun, source.Call)
		if err != nil || !activeWorkBoundSourceMatches(*bound, source) {
			return nil, ErrConflict
		}
		origins[source.OriginRun] = true
	}
	return origins, nil
}

func (s *Store) commitActiveWorkUpdate(ctx context.Context, lane LaneRef, call ToolCall, manifest RunManifest, exactOpen bool, origins map[AgentRunID]bool, requestDigest [32]byte) (out ToolResult, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if replay, found, replayErr := readActiveWorkResultTx(ctx, tx, call, requestDigest); replayErr != nil || found {
			out = replay
			return replayErr
		}
		head, err := activeWorkHeadTx(ctx, tx, lane, call, manifest, exactOpen)
		if err != nil {
			return err
		}
		next, result, rawResult, err := s.activeWorkSuccessorTx(ctx, tx, call, head, origins)
		if err != nil {
			return err
		}
		if err = insertActiveWorkUpdateTx(ctx, tx, call, requestDigest, next, rawResult); err != nil {
			return err
		}
		if err = publishActiveWorkHeadTx(ctx, tx, call.Run, head.ID, next.ID); err != nil {
			return err
		}
		out = result
		return nil
	})
	return out, err
}

func activeWorkHeadTx(ctx context.Context, tx *sql.Tx, lane LaneRef, call ToolCall, manifest RunManifest, exactOpen bool) (ContextView, error) {
	if err := checkRun(ctx, tx, lane, call.Run); err != nil {
		return ContextView{}, err
	}
	var headID string
	if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, call.Run).Scan(&headID); err != nil {
		return ContextView{}, err
	}
	head, err := loadContextView(ctx, tx, call.Run, headID)
	if err != nil {
		return ContextView{}, err
	}
	if head.State != "ready" || head.ManifestDigest != manifest.Digest || head.Invocation == nil || head.Invocation.ID != call.Invocation || !exactOpen {
		return ContextView{}, ErrConflict
	}
	return head, nil
}

func (s *Store) activeWorkSuccessorTx(ctx context.Context, tx *sql.Tx, call ToolCall, head ContextView, origins map[AgentRunID]bool) (ContextView, ToolResult, []byte, error) {
	if err := validateActiveWorkSources(ctx, tx, call.Run, origins, *head.Invocation, call.ActiveWork.RequiredSources); err != nil {
		return ContextView{}, ToolResult{}, nil, err
	}
	digest, err := activeWorkDigest(call.ActiveWork)
	if err != nil {
		return ContextView{}, ToolResult{}, nil, err
	}
	next := head
	next.ID, next.Previous, next.ActiveWork = "", head.ID, &ActiveWork{State: call.ActiveWork, Digest: digest}
	if err = saveContextView(ctx, tx, &next); err != nil {
		return ContextView{}, ToolResult{}, nil, err
	}
	resultBody, err := json.Marshal(activeWorkResult{ContextView: next.ID, StateDigest: digest})
	if err != nil {
		return ContextView{}, ToolResult{}, nil, err
	}
	result := ToolResult{Run: call.Run, Invocation: call.Invocation, Call: call.ID, Status: ToolSucceeded, Output: resultBody, Digest: sha256.Sum256(resultBody), Size: len(resultBody), WriterEnded: true}
	rawResult, err := json.Marshal(result)
	return next, result, rawResult, err
}

func insertActiveWorkUpdateTx(ctx context.Context, tx *sql.Tx, call ToolCall, requestDigest [32]byte, next ContextView, rawResult []byte) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO studio_active_work_updates(run_id,call_id,request_digest,view_id,result) VALUES(?,?,?,?,?)`, call.Run, call.ID, requestDigest[:], next.ID, rawResult)
	return err
}

func publishActiveWorkHeadTx(ctx context.Context, tx *sql.Tx, run AgentRunID, old, next string) error {
	result, err := tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, next, run, old)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) activeWorkReplay(ctx context.Context, lane LaneRef, call ToolCall, requestDigest [32]byte) (out ToolResult, found bool, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, call.Run); err != nil {
			return err
		}
		out, found, err = readActiveWorkResultTx(ctx, tx, call, requestDigest)
		return err
	})
	return out, found, err
}

func readActiveWorkResultTx(ctx context.Context, tx *sql.Tx, call ToolCall, requestDigest [32]byte) (out ToolResult, found bool, err error) {
	var storedDigest, rawResult []byte
	err = tx.QueryRowContext(ctx, `SELECT request_digest,result FROM studio_active_work_updates WHERE run_id=? AND call_id=?`, call.Run, call.ID).Scan(&storedDigest, &rawResult)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if len(storedDigest) != sha256.Size || string(storedDigest) != string(requestDigest[:]) || json.Unmarshal(rawResult, &out) != nil {
		return ToolResult{}, false, ErrConflict
	}
	return out, true, validateActiveWorkResult(call, out)
}

func (s *Store) privateActiveWorkResult(ctx context.Context, run AgentRunID, wire InvocationToolCall) (call ToolCall, out ToolResult, err error) {
	call, err = decodeNativeTool(wire)
	if err != nil || call.Tool != "context.update" {
		return ToolCall{}, ToolResult{}, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var rawAdmission []byte
		if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&rawAdmission); err != nil {
			return err
		}
		var manifest RunManifest
		if err := decodeManifest(run, rawAdmission, &manifest); err != nil {
			return err
		}
		call.Lane, call.Run = manifest.Admission.Lane, run
		rawCall, err := json.Marshal(call)
		if err != nil {
			return err
		}
		var found bool
		out, found, err = readActiveWorkResultTx(ctx, tx, call, sha256.Sum256(rawCall))
		if err == nil && !found {
			return sql.ErrNoRows
		}
		return err
	})
	return call, out, err
}

func validateActiveWorkResult(call ToolCall, result ToolResult) error {
	var body activeWorkResult
	if result.Run != call.Run || result.Invocation != call.Invocation || result.Call != call.ID || result.Status != ToolSucceeded || result.Size != len(result.Output) || result.Digest != sha256.Sum256(result.Output) || json.Unmarshal(result.Output, &body) != nil || !validKey(body.ContextView) || allZero(body.StateDigest[:]) {
		return ErrConflict
	}
	return nil
}

func validateActiveWorkSources(ctx context.Context, tx *sql.Tx, run AgentRunID, origins map[AgentRunID]bool, invocation InvocationRequest, sources []ActiveWorkSource) error {
	for _, source := range sources {
		if err := validateActiveWorkSource(ctx, tx, run, origins, invocation.Content, source); err != nil {
			return err
		}
	}
	return nil
}

func validateActiveWorkSource(ctx context.Context, tx *sql.Tx, run AgentRunID, origins map[AgentRunID]bool, content []InvocationContent, source ActiveWorkSource) error {
	if !origins[source.OriginRun] {
		return ErrConflict
	}
	visible := visibleToolResult(content, source.Call)
	if visible == nil || visible.Invocation != source.Invocation || visible.EffectReceipt != source.Receipt || visible.Size != source.OriginalSize {
		return ErrConflict
	}
	evidence, err := loadStoredToolEvidence(ctx, tx, source.OriginRun, source.Call)
	if err != nil {
		return err
	}
	if !activeWorkEvidenceMatches(evidence.result, source) || !activeWorkProjectionMatches(visible.Projection, source.OriginRun, source.OutputDigest) {
		return ErrConflict
	}
	return nil
}

func activeWorkBoundSourceMatches(result InvocationToolResult, source ActiveWorkSource) bool {
	p := result.Projection
	return p != nil && p.OriginRun == source.OriginRun && p.Invocation == source.Invocation && p.Call == source.Call && p.Receipt == source.Receipt && p.OriginalSize == source.OriginalSize && fmt.Sprintf("%x", p.OutputDigest) == source.OutputDigest
}

func visibleToolResult(content []InvocationContent, call string) *InvocationToolResult {
	for _, item := range content {
		if item.Result != nil && item.Result.Call == call {
			return item.Result
		}
	}
	return nil
}

func activeWorkEvidenceMatches(result ToolResult, source ActiveWorkSource) bool {
	return settledToolStatus(result.Status) && result.Invocation == source.Invocation && uint64(result.Size) == source.OriginalSize && fmt.Sprintf("%x", result.Digest) == source.OutputDigest
}

func activeWorkProjectionMatches(projection *InvocationToolProjection, run AgentRunID, digest string) bool {
	return projection == nil || projection.OriginRun == run && fmt.Sprintf("%x", projection.OutputDigest) == digest
}

func activeWorkContext(work *ActiveWork) (InvocationContent, error) {
	if work == nil {
		return InvocationContent{}, ErrConflict
	}
	digest, err := activeWorkDigest(work.State)
	if err != nil || digest != work.Digest || validateActiveWorkUpdate(work.State) != nil {
		return InvocationContent{}, ErrConflict
	}
	raw, err := json.Marshal(struct {
		ActiveWork ActiveWork `json:"active_work"`
	}{ActiveWork: *work})
	return InvocationContent{ID: activeWorkContentID, Kind: "text", Role: "user", Text: string(raw)}, err
}

func appendRuntimeControlResult(turn *InvocationTurn, call ToolCall, result ToolResult) error {
	if result.Status != ToolSucceeded || result.Call != call.ID || result.Invocation != call.Invocation {
		return ErrConflict
	}
	output, encoding := toolResultText(result.Output)
	value := InvocationToolResult{
		Call: call.ID, Invocation: call.Invocation, Status: result.Status,
		Output: output, OutputEncoding: encoding, Source: "context:" + call.ID,
		EffectReceipt: fmt.Sprintf("context/%s/%x", call.ID, result.Digest), Size: uint64(result.Size),
	}
	turn.Content = append(turn.Content, InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &value})
	return validateInvocationToolResult(value)
}

func protectActiveWork(input *InvocationRequest, work *ActiveWork) error {
	content := make([]InvocationContent, 0, len(input.Content)+1)
	for _, item := range input.Content {
		if item.ID != activeWorkContentID {
			content = append(content, item)
		}
	}
	if work != nil {
		item, err := activeWorkContext(work)
		if err != nil {
			return err
		}
		content = append([]InvocationContent{item}, content...)
	}
	input.Content = content
	return nil
}

func replaceOwnerBriefing(input *InvocationRequest, message *ContextMessage) {
	content := make([]InvocationContent, 0, len(input.Content)+1)
	for _, item := range input.Content {
		if item.ID != OwnerBriefingContentID {
			content = append(content, item)
		}
	}
	if message != nil {
		content = append(content, InvocationContent{ID: OwnerBriefingContentID, Kind: "text", Role: message.Role, Text: message.Content})
	}
	input.Content = content
}

func currentOwnerBriefing(raw json.RawMessage, manifest RunManifest) (*ContextMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	message, err := ownerBriefingContext(raw, manifest)
	return &message, err
}
