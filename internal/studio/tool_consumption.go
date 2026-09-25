package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

const toolConsumptionSchema = `
CREATE TABLE IF NOT EXISTS studio_tool_consumptions (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 response TEXT NOT NULL,
 call_id TEXT NOT NULL,
 request_digest BLOB NOT NULL,
 receipt_kind TEXT NOT NULL CHECK(receipt_kind IN ('file','process')),
 receipt BLOB NOT NULL,
 receipt_digest BLOB NOT NULL,
 content BLOB NOT NULL,
 PRIMARY KEY(run_id,response,call_id),
 UNIQUE(run_id,call_id)
);
CREATE TRIGGER IF NOT EXISTS studio_tool_consumptions_no_update BEFORE UPDATE ON studio_tool_consumptions BEGIN SELECT RAISE(ABORT,'immutable Tool consumption'); END;
CREATE TRIGGER IF NOT EXISTS studio_tool_consumptions_no_delete BEFORE DELETE ON studio_tool_consumptions BEGIN SELECT RAISE(ABORT,'immutable Tool consumption'); END;
`

// Consumption is context processing, never a replacement physical Tool receipt.
// Keep the exact source because a late process/file receipt can change in place.
type toolConsumption struct {
	Response      string
	RequestDigest [32]byte
	Original      ToolResult
	Content       InvocationContent
}

func (s *Store) consumedTool(ctx context.Context, run AgentRunID, invocation, call string) (out toolConsumption, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		out, err = toolConsumptionTx(ctx, tx, run, invocation, call)
		return err
	})
	return
}

func toolConsumptionTx(ctx context.Context, tx *sql.Tx, run AgentRunID, invocation, call string) (out toolConsumption, err error) {
	var kind string
	var request, receipt, digest, content, evidenceDigest []byte
	err = tx.QueryRowContext(ctx, `SELECT response,request_digest,receipt_kind,receipt,receipt_digest,content FROM studio_tool_consumptions WHERE run_id=? AND call_id=?`, run, call).Scan(&out.Response, &request, &kind, &receipt, &digest, &content)
	if err != nil {
		return
	}
	hash := sha256.Sum256(receipt)
	if len(request) != 32 || string(hash[:]) != string(digest) {
		return out, ErrConflict
	}
	copy(out.RequestDigest[:], request)
	out.Original, err = consumptionOriginal(kind, receipt)
	if err != nil {
		return
	}
	if out.Original.Run != run || out.Original.Invocation != invocation || out.Original.Call != call || out.Original.Status != ToolEffectUnknown {
		return out, ErrConflict
	}
	want, err := interruptionContent(out.Response, out.Original, hash)
	if err != nil {
		return out, err
	}
	canonical, err := json.Marshal(want)
	if err != nil {
		return out, err
	}
	if string(canonical) != string(content) {
		return out, ErrConflict
	}
	err = tx.QueryRowContext(ctx, `SELECT digest FROM studio_run_evidence WHERE run_id=? AND command=? AND kind=? AND invocation=? AND reference='tool_interrupted'`, run, consumptionCommand(out.Response, call), EvidenceToolProcessing, invocation).Scan(&evidenceDigest)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, fmt.Errorf("%w: Tool consumption processing evidence unavailable", ErrConflict)
		}
		return out, err
	}
	contentDigest := sha256.Sum256(content)
	if string(contentDigest[:]) != string(evidenceDigest) {
		return out, ErrConflict
	}
	out.Content = want
	return
}

func consumptionOriginal(kind string, raw []byte) (result ToolResult, err error) {
	if kind == "process" {
		var p processReceipt
		if err = json.Unmarshal(raw, &p); err == nil {
			result = processToolResult(p)
		}
		return
	}
	if kind != "file" {
		return result, ErrConflict
	}
	err = json.Unmarshal(raw, &result)
	return
}

func interruptionContent(response string, result ToolResult, digest [32]byte) (InvocationContent, error) {
	var turn InvocationTurn
	if err := appendInvocationToolResult(&turn, ToolCall{ID: result.Call, Invocation: result.Invocation}, result); err != nil {
		return InvocationContent{}, err
	}
	item := turn.Content[0]
	output, encoding := item.Result.Output, item.Result.OutputEncoding
	notice, err := json.Marshal(struct {
		ToolProcessingResult
		OriginalOutput         string `json:"original_output"`
		OriginalOutputEncoding string `json:"original_output_encoding,omitempty"`
	}{ToolProcessingResult{Stage: "interruption", Code: "tool_interrupted", Message: "Tool execution was interrupted; partial effects may exist and completion is not confirmed.", Call: result.Call, Invocation: result.Invocation, Response: response, Effect: "unknown", NextAction: "Observe the preserved workspace and original results before continuing. Do not repeat this mutation blindly; conflicting effects remain fenced."}, output, encoding})
	if err != nil {
		return InvocationContent{}, err
	}
	item.Result.Output, item.Result.OutputEncoding = string(notice), ""
	item.Result.Size, item.Result.Truncated = uint64(len(notice)), false
	item.Result.EffectReceipt = fmt.Sprintf("tool/%s/%x", result.Call, digest)
	item.Result.Consumption = fmt.Sprintf("tool-consumption/%s/%s/%s", result.Run, response, result.Call)
	return item, nil
}

func consumptionCommand(response, call string) string {
	return "tool-consumption-" + response + "-" + call
}

func (s *Store) observedToolReceipt(ctx context.Context, run AgentRunID, call ToolCall) (ToolResult, error) {
	consumed, err := s.consumedTool(ctx, run, call.Invocation, call.ID)
	if err == nil {
		return consumed.Original, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ToolResult{}, err
	}
	return s.toolReceiptByCall(ctx, run, call)
}

func (s *Store) consumeInterruptedTool(ctx context.Context, call ToolCall, response string) (out toolConsumption, err error) {
	prepared, err := prepareRunLogUpdate(call.Run, response, publicRunLogUpdate("call/"+call.ID+"/interrupted", call.Invocation, "call", call.ID, "call_receipt", call.Tool, string(ToolEffectUnknown)))
	if err != nil {
		return toolConsumption{}, err
	}
	var publication runLogCommit
	err = s.loopTransactionAfterCommit(ctx, func(tx *sql.Tx) error {
		var applyErr error
		out, applyErr = consumeInterruptedToolTx(ctx, tx, call, response, prepared, &publication)
		return applyErr
	}, func() { publication.publishLocked(s) })
	return out, toolTransactionPersistenceError(err)
}

func consumeInterruptedToolTx(ctx context.Context, tx *sql.Tx, call ToolCall, response string, prepared preparedRunLogBatch, publication *runLogCommit) (toolConsumption, error) {
	if err := checkContextLoopFence(ctx, tx, call.Run); err != nil {
		return toolConsumption{}, err
	}
	if err := checkRun(ctx, tx, call.Lane, call.Run); err != nil {
		return toolConsumption{}, err
	}
	consumed, err := toolConsumptionTx(ctx, tx, call.Run, call.Invocation, call.ID)
	if err == nil {
		return consumed, validateConsumptionCall(consumed, call, response)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return toolConsumption{}, err
	}
	return insertInterruptedToolConsumptionTx(ctx, tx, call, response, prepared, publication)
}

func insertInterruptedToolConsumptionTx(ctx context.Context, tx *sql.Tx, call ToolCall, response string, prepared preparedRunLogBatch, publication *runLogCommit) (toolConsumption, error) {
	kind, receipt, err := consumptionSourceTx(ctx, tx, call)
	if err != nil {
		return toolConsumption{}, err
	}
	original, err := consumptionOriginal(kind, receipt)
	if err != nil {
		return toolConsumption{}, err
	}
	if original.Run != call.Run || original.Invocation != call.Invocation || original.Call != call.ID || original.Status != ToolEffectUnknown {
		return toolConsumption{}, ErrConflict
	}
	digest := sha256.Sum256(receipt)
	item, err := interruptionContent(response, original, digest)
	if err != nil {
		return toolConsumption{}, err
	}
	content, requestDigest, err := interruptedToolConsumptionPayload(call, item)
	if err != nil {
		return toolConsumption{}, err
	}
	if _, err = appendEvidenceTx(ctx, tx, EvidenceCommand{Lane: call.Lane, Run: call.Run, Command: consumptionCommand(response, call.ID), Kind: EvidenceToolProcessing, Invocation: call.Invocation, Reference: "tool_interrupted", Digest: sha256.Sum256(content)}); err != nil {
		return toolConsumption{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_tool_consumptions(run_id,response,call_id,request_digest,receipt_kind,receipt,receipt_digest,content) VALUES(?,?,?,?,?,?,?,?)`, call.Run, response, call.ID, requestDigest[:], kind, receipt, digest[:], content); err != nil {
		return toolConsumption{}, err
	}
	if err = publication.appendPreparedTx(ctx, tx, prepared); err != nil {
		return toolConsumption{}, err
	}
	return toolConsumption{Response: response, RequestDigest: requestDigest, Original: original, Content: item}, nil
}

func interruptedToolConsumptionPayload(call ToolCall, item InvocationContent) ([]byte, [32]byte, error) {
	content, err := json.Marshal(item)
	if err != nil {
		return nil, [32]byte{}, err
	}
	request, err := json.Marshal(call)
	if err != nil {
		return nil, [32]byte{}, err
	}
	return content, sha256.Sum256(request), nil
}

func validateConsumptionCall(consumed toolConsumption, call ToolCall, response string) error {
	raw, err := json.Marshal(call)
	if err != nil {
		return err
	}
	if consumed.Response != response || consumed.RequestDigest != sha256.Sum256(raw) {
		return ErrConflict
	}
	return nil
}

func consumptionSourceTx(ctx context.Context, tx *sql.Tx, call ToolCall) (kind string, receipt []byte, err error) {
	var stored []byte
	err = tx.QueryRowContext(ctx, `SELECT request_digest,receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, call.Run, call.ID).Scan(&stored, &receipt)
	if err == nil {
		raw, e := json.Marshal(call)
		if e != nil {
			return "", nil, e
		}
		digest := sha256.Sum256(raw)
		if string(stored) != string(digest[:]) {
			return "", nil, ErrConflict
		}
		return "file", receipt, nil
	}
	if !errors.Is(err, sql.ErrNoRows) || call.Tool != "process.run" {
		return "", nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, call.Run, call.ID).Scan(&receipt)
	if err != nil {
		return "", nil, err
	}
	var p processReceipt
	if err = json.Unmarshal(receipt, &p); err != nil {
		return "", nil, err
	}
	raw, err := json.Marshal(processRequest{Lane: call.Lane, Run: call.Run, Invocation: call.Invocation, Call: call.ID, Executable: call.Executable, Args: call.Args})
	if err != nil {
		return "", nil, err
	}
	if p.RequestDigest != sha256.Sum256(raw) {
		return "", nil, ErrConflict
	}
	return "process", receipt, nil
}
