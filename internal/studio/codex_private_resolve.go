package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Only Studio resolves private inputs from prior settled responses of
// this Session. A caller supplies ordered refs, never trusted private bodies.
func (s *Store) resolvePrivateReplay(ctx context.Context, c CodexDispatchCommand) (out []CodexPrivateMaterial, err error) {
	out, history, err := s.collectPrivateReplay(ctx, c)
	if err != nil {
		return nil, err
	}
	if err = validatePrivateRefs(out, c.Request.Private); err != nil {
		clearPrivateReplay(out)
		return nil, err
	}
	if err = history.requireMappings(c.Request, c.Mappings); err != nil {
		clearPrivateReplay(out)
		return nil, err
	}
	return out, nil
}

func (s *Store) projectPrivateReplay(ctx context.Context, c CodexDispatchCommand) (refs []InvocationPrivateRef, err error) {
	c.Request.Private = nil
	material, _, err := s.collectPrivateReplay(ctx, c)
	if err != nil {
		return nil, err
	}
	defer clearPrivateReplay(material)
	for _, item := range material {
		refs = append(refs, item.Ref)
	}
	return refs, nil
}

func (s *Store) collectPrivateReplay(ctx context.Context, c CodexDispatchCommand) (out []CodexPrivateMaterial, history privateHistoryProof, err error) {
	history.mappings = map[string]NativeCallMapping{}
	if len(c.Private) != 0 {
		return nil, history, ErrConflict
	}
	if err = validateInvocationRequest(c.Request); err != nil {
		return nil, history, err
	}
	if err = s.authorizeCodexRoute(ctx, c.Lane, c.Run, c.Request); err != nil {
		return nil, history, err
	}
	grant, err := s.BindPreparedGrant(ctx, c.Prepared)
	if err != nil {
		return nil, history, err
	}
	if grant.PrincipalRef != c.Request.Scope.Principal {
		return nil, history, ErrConflict
	}
	dispatches, err := s.privateSourceDispatches(ctx, c)
	if err != nil {
		return nil, history, err
	}
	defer func() {
		if err != nil {
			clearPrivateReplay(out)
			out = nil
		}
	}()
	privateBytes := 0
	for _, source := range dispatches {
		material, e := s.privateReplaySource(ctx, c, grant, source, &history)
		if e != nil {
			return out, history, e
		}
		out = append(out, material...)
		for _, p := range material {
			privateBytes += len(p.ExactBody)
		}
		if privateBytes > MaxCodexWireBytes {
			return out, history, ErrContextCapacity
		}
	}
	return out, history, nil
}

func clearPrivateReplay(material []CodexPrivateMaterial) {
	for _, p := range material {
		clear(p.ExactBody)
	}
}

type privateSource struct {
	Dispatch                                     string
	Run                                          AgentRunID
	Lane                                         LaneRef
	processing, processingDigest, responseDigest []byte
}

// Resolve only invocation identities retained in the bounded input. No old Run
// chain or full conversation scan is needed to recover compatible native data.
func (s *Store) privateSourceDispatches(ctx context.Context, c CodexDispatchCommand) (out []privateSource, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, c.Lane, c.Run); err != nil {
			return err
		}
		var cutoff int64
		if err := tx.QueryRowContext(ctx, `SELECT rowid FROM studio_selections WHERE id=? AND json_extract(owner,'$.Studio.AgentRun')=?`, c.Selection, c.Run).Scan(&cutoff); err != nil {
			return err
		}
		if err := oauthDispatchBudget(ctx, tx, c.Run, c.Request); err != nil {
			return err
		}
		if c.Request.OutputContract == "token_assessment" {
			return nil
		}
		admission, err := sessionAdmissionTx(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		for _, invocation := range retainedSourceInvocations(c.Request.Content) {
			var source privateSource
			var raw []byte
			err := tx.QueryRowContext(ctx, `SELECT json_extract(i.owner,'$.Studio.AgentRun'),i.dispatch,COALESCE(p.evidence,X''),COALESCE(p.digest,X''),r.digest,a.admission FROM studio_selections s JOIN studio_http_intents i ON i.selection=s.id JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' JOIN studio_runs a ON a.run_id=json_extract(i.owner,'$.Studio.AgentRun') JOIN studio_session_attempts sa ON sa.run_id=json_extract(i.owner,'$.Studio.AgentRun') LEFT JOIN studio_http_responses p ON p.dispatch=r.dispatch AND p.kind='submission_processing' WHERE s.invocation=? AND s.rowid<? AND sa.session_id=? AND json_extract(r.evidence,'$.OAuth.NoDispatch')=0 AND NOT EXISTS(SELECT 1 FROM studio_token_invocations t WHERE t.invocation=s.invocation) ORDER BY s.rowid DESC LIMIT 1`, invocation, cutoff, admission.Session).Scan(&source.Run, &source.Dispatch, &source.processing, &source.processingDigest, &source.responseDigest, &raw)
			if err != nil {
				return err
			}
			var origin AdmissionSnapshot
			if err = json.Unmarshal(raw, &origin); err != nil {
				return err
			}
			if origin.Session != admission.Session || origin.Lane.Room.Project != c.Lane.Room.Project {
				return ErrConflict
			}
			source.Lane = origin.Lane
			out = append(out, source)
		}
		return nil
	})
	return
}

func retainedSourceInvocations(content []InvocationContent) []string {
	var out []string
	seen := map[string]bool{}
	for _, item := range content {
		source, _, native := strings.Cut(item.ID, "/item/")
		if item.Call != nil {
			source, native = item.Call.Invocation, true
		}
		if item.Result != nil {
			source, native = item.Result.Invocation, true
		}
		if native && source != "" && !seen[source] {
			seen[source] = true
			out = append(out, source)
		}
	}
	return out
}

func (s *Store) privateReplaySource(ctx context.Context, c CodexDispatchCommand, grant GrantBinding, source privateSource, history *privateHistoryProof) ([]CodexPrivateMaterial, error) {
	dispatch := source.Dispatch
	origin := c
	origin.Run, origin.Lane = source.Run, source.Lane
	if skip, err := s.confirmedNonDialogue(ctx, origin, dispatch); skip || err != nil {
		return nil, err
	}
	_, common, result, err := s.invocationTurnEvidence(ctx, source.Lane, source.Run, dispatch)
	if err != nil {
		return nil, err
	}
	if err = s.authorizeSessionReplaySource(ctx, c.Run, source, common, result); err != nil {
		return nil, err
	}
	owned, err := s.privateReplayOwned(ctx, source.Run, dispatch, result)
	if err != nil {
		return nil, err
	}
	if !privateSourceRetained(c.Request, common.Request.ID) {
		return nil, nil
	}
	if err = history.requireSource(c.Request, common, owned, source.Run); err != nil {
		return nil, err
	}
	evidence, err := s.DispatchEvidence(ctx, source.Lane, source.Run, dispatch)
	if err != nil {
		return nil, err
	}
	if common.Request.Scope != c.Request.Scope || evidence.OAuth == nil || evidence.OAuth.Grant.Account != grant.Account || evidence.OAuth.Grant.AuthGeneration != grant.AuthGeneration {
		return nil, nil
	}
	return codexContinuationMaterial(evidence, c.Request.Scope)
}

func (s *Store) authorizePrivateReplaySource(ctx context.Context, run AgentRunID, source privateSource, common *InvocationDispatchEvidence, result InvocationResult) error {
	processing, rejected, err := submissionProcessing(source)
	if err != nil {
		return err
	}
	if !rejected {
		return s.authorizeDialogueContinuation(ctx, run, common.Request.ID, result.Terminal)
	}
	if processing.Invocation != common.Request.ID || processing.Contract != common.Request.OutputContract {
		return ErrConflict
	}
	return nil
}

func (s *Store) privateReplayOwned(ctx context.Context, run AgentRunID, dispatch string, result InvocationResult) ([]InvocationContent, error) {
	if code, recorded, err := s.responseProcessingRecorded(ctx, run, dispatch); err != nil {
		return nil, err
	} else if recorded && code == string(ToolCodeMalformedBinding) {
		return nil, nil
	}
	owned := append([]InvocationContent(nil), result.Content...)
	for _, item := range result.Content {
		if item.Call == nil {
			continue
		}
		expected, err := s.privateSourceToolResult(ctx, run, *item.Call)
		if err != nil {
			return nil, err
		}
		owned = append(owned, expected)
	}
	return owned, nil
}

func requirePrivateHistoryItem(history []InvocationContent, want InvocationContent, run AgentRunID, cursor *int) error {
	for *cursor < len(history) {
		item := history[*cursor]
		*cursor++
		if item.ID == want.ID {
			if !validProjectedItem(want, item, run) {
				return ErrConflict
			}
			return nil
		}
	}
	return ErrConflict
}

func (s *Store) privateSourceToolResult(ctx context.Context, run AgentRunID, call InvocationToolCall) (out InvocationContent, err error) {
	if call.Name == "context.update" {
		decoded, result, err := s.privateActiveWorkResult(ctx, run, call)
		if err != nil {
			return out, err
		}
		turn := InvocationTurn{}
		if err = appendRuntimeControlResult(&turn, decoded, result); err != nil {
			return out, err
		}
		if len(turn.Content) != 1 {
			return out, ErrConflict
		}
		return turn.Content[0], nil
	}
	consumed, err := s.consumedTool(ctx, run, call.Invocation, call.ID)
	if err == nil {
		return consumed.Content, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	result, err := s.toolReceiptByCall(ctx, run, ToolCall{ID: call.ID, Tool: call.Name, Invocation: call.Invocation})
	if err != nil {
		return out, err
	}
	if result.Run != run || result.Call != call.ID || result.Invocation != call.Invocation || result.Status == ToolEffectUnknown {
		return out, ErrConflict
	}
	canonical, err := json.Marshal(result)
	if err != nil {
		return out, err
	}
	output, encoding := toolResultText(result.Output)
	value := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: result.Status, Output: output, OutputEncoding: encoding, Source: call.ID, EffectReceipt: fmt.Sprintf("tool/%s/%x", call.ID, sha256.Sum256(canonical)), Size: uint64(result.Size), Truncated: result.Truncated}
	return InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &value}, nil
}

func validatePrivateRefs(material []CodexPrivateMaterial, refs []InvocationPrivateRef) error {
	if len(material) != len(refs) {
		return ErrConflict
	}
	for i, p := range material {
		if p.Ref != refs[i] {
			return ErrConflict
		}
	}
	return nil
}

func (s *Store) confirmedNonDialogue(ctx context.Context, c CodexDispatchCommand, dispatch string) (bool, error) {
	evidence, err := s.DispatchEvidence(ctx, c.Lane, c.Run, dispatch)
	if err != nil {
		return false, err
	}
	if retry, err := s.retriedModelCall(ctx, c.Run, dispatch); retry || err != nil {
		return retry, err
	}
	if evidence.OAuth != nil && evidence.Invocation.Result.Terminal.Effect != "ended" {
		if _, err := s.confirmedCall(ctx, c.Run, dispatch); err == nil {
			return true, nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	return false, nil
}
