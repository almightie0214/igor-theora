package studio

import "context"

// Unsettled effects fence new supervisor calls, not already charged responses or
// their settlement. Existing intents still use the executor's no-redispatch
// fence; this check never authorizes replacement HTTP or restores a limit.
func (e *AgentExecutor) admitTokenAssessment(ctx context.Context, c LoopCommand, event string) error {
	var replay bool
	err := e.store.db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM studio_token_assessments a WHERE a.event=? AND a.run_id=? AND (
 EXISTS(SELECT 1 FROM studio_token_results r WHERE r.event=a.event) OR
 EXISTS(SELECT 1 FROM studio_selections s JOIN studio_http_intents i ON i.selection=s.id
 JOIN studio_http_responses h ON h.dispatch=i.dispatch AND h.kind='response'
 WHERE s.invocation=a.invocation AND json_extract(i.owner,'$.Studio.AgentRun')=a.run_id AND json_extract(h.evidence,'$.OAuth.NoDispatch')=0
 AND json_extract(h.evidence,'$.OAuth.Result.terminal.effect')='ended'
 AND json_extract(h.evidence,'$.OAuth.Result.terminal.reason')='completed')))`, event, c.Run).Scan(&replay)
	if err != nil || replay {
		return err
	}
	return e.store.invocationExecutionReady(ctx, c)
}
