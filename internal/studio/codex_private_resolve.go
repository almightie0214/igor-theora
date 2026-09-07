package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
)

// Only Studio resolves opt-in private inputs from prior settled responses of
// this Run. A caller supplies ordered refs, never trusted private bodies.
func (s *Store) resolvePrivateReplay(ctx context.Context, c CodexDispatchCommand) (out []CodexPrivateMaterial, err error) {
	if len(c.Private) != 0 {
		return nil, ErrConflict
	}
	if err = validateInvocationRequest(c.Request); err != nil {
		return nil, err
	}
	if err = s.authorizeCodexRoute(ctx, c.Lane, c.Run, c.Request); err != nil {
		return nil, err
	}
	grant, err := s.BindPreparedGrant(ctx, c.Prepared)
	if err != nil {
		return nil, err
	}
	if grant.PrincipalRef != c.Request.Scope.Principal {
		return nil, ErrConflict
	}
	dispatches, err := s.privateSourceDispatches(ctx, c)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			clearPrivateReplay(out)
			out = nil
		}
	}()
	history := privateHistoryProof{mappings: map[string]NativeCallMapping{}}
	privateBytes := 0
	for _, dispatch := range dispatches {
		material, e := s.privateReplaySource(ctx, c, grant, dispatch, &history)
		if e != nil {
			return out, e
		}
		out = append(out, material...)
		for _, p := range material {
			privateBytes += len(p.ExactBody)
		}
		if privateBytes > MaxCodexWireBytes {
			return out, ErrContextCapacity
		}
	}
	if len(out) != len(c.Request.Private) {
		return out, ErrConflict
	}
	for i, p := range out {
		if p.Ref != c.Request.Private[i] {
			return out, ErrConflict
		}
	}
	if err = history.requireMappings(c.Request, c.Mappings); err != nil {
		return out, err
	}
	return out, nil
}

func clearPrivateReplay(material []CodexPrivateMaterial) {
	for _, p := range material {
		clear(p.ExactBody)
	}
}

func (s *Store) privateSourceDispatches(ctx context.Context, c CodexDispatchCommand) (out []string, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, c.Lane, c.Run); err != nil {
			return err
		}
		var cutoff int64
		if err := tx.QueryRowContext(ctx, `SELECT rowid FROM studio_selections WHERE id=? AND run_id=?`, c.Selection, c.Run).Scan(&cutoff); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
			return err
		}
		var budget BudgetSummary
		if err := json.Unmarshal(raw, &budget); err != nil {
			return err
		}
		if budget.InvocationBudgetStop(c.Request) != "" {
			return ErrUnavailable
		}
		rows, err := tx.QueryContext(ctx, `SELECT r.dispatch FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch JOIN studio_selections s ON s.id=i.selection WHERE i.run_id=? AND s.rowid<? ORDER BY s.rowid`, c.Run, cutoff)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var dispatch string
			if err := rows.Scan(&dispatch); err != nil {
				return err
			}
			out = append(out, dispatch)
		}
		return rows.Err()
	})
	return
}

func (s *Store) privateReplaySource(ctx context.Context, c CodexDispatchCommand, grant GrantBinding, dispatch string, history *privateHistoryProof) ([]CodexPrivateMaterial, error) {
	common, result, err := s.nativeTurnEvidence(ctx, c.Lane, c.Run, dispatch)
	if err != nil {
		return nil, err
	}
	if common.Request.Scope != c.Request.Scope || common.Request.PrivateContinuationPolicy != c.Request.PrivateContinuationPolicy {
		return nil, ErrConflict
	}
	if common.Grant.Account != grant.Account || common.Grant.AuthGeneration != grant.AuthGeneration || common.Grant.PrincipalRef != grant.PrincipalRef {
		return nil, ErrConflict
	}
	if result.Terminal.Effect != "ended" || result.Terminal.Reason != "tool_calls" {
		return nil, ErrConflict
	}
	owned := append([]InvocationContent(nil), result.Content...)
	for _, item := range result.Content {
		if item.Call == nil {
			continue
		}
		expected, err := s.privateSourceToolResult(ctx, c.Run, *item.Call)
		if err != nil {
			return nil, err
		}
		owned = append(owned, expected)
	}
	if err = history.requireSource(c.Request, common, owned); err != nil {
		return nil, err
	}
	return codexContinuationMaterial(common, c.Request.Scope)
}

func requirePrivateHistoryItem(history []InvocationContent, want InvocationContent, cursor *int) error {
	for *cursor < len(history) {
		item := history[*cursor]
		*cursor++
		if item.ID == want.ID {
			if !reflect.DeepEqual(item, want) {
				return ErrConflict
			}
			return nil
		}
	}
	return ErrConflict
}

func (s *Store) privateSourceToolResult(ctx context.Context, run AgentRunID, call InvocationToolCall) (out InvocationContent, err error) {
	var raw []byte
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call.ID).Scan(&raw)
	})
	if err != nil {
		return out, err
	}
	var result ToolResult
	if err = json.Unmarshal(raw, &result); err != nil {
		return out, err
	}
	if result.Run != run || result.Call != call.ID || result.Invocation != call.Invocation || result.Status == ToolEffectUnknown {
		return out, ErrConflict
	}
	canonical, err := json.Marshal(result)
	if err != nil {
		return out, err
	}
	value := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: result.Status, Output: string(result.Output), Source: call.ID, EffectReceipt: fmt.Sprintf("tool/%s/%x", call.ID, sha256.Sum256(canonical))}
	return InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &value}, nil
}
