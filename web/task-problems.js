// Current owner briefings only. A failed historical Tool is not a current problem.
const normalWaits = new Set(['waiting_dependency', 'dependency_wait', 'retry_wait', 'resource_wait', 'integration_wait', 'scope_required', 'scope_excluded', 'scope_empty', 'execution_scope_required', 'execution_scope_excluded', 'execution_scope_empty', 'execution_paused', 'execution_held', 'execution_stopped', 'self_stopped', 'ancestor_stopped']);
const normalActions = new Set(['wait_for_dependency', 'wait_for_retry', 'wait_for_resource', 'wait_for_integration']);
export function currentTaskProblems(model) {
  if (!model.evidenceAvailable) return [];
  const visibleRuns = new Set(model.runs.map(run => run.Run));
  const result = new Map();
  const add = item => {
    const key = JSON.stringify([item.Cause, item.Owner, item.Detail, item.NextAction]);
    const prior = result.get(key);
    if (prior) { if (item.Run && !prior.Runs.includes(item.Run)) prior.Runs.push(item.Run); return; }
    result.set(key, { ...item, Runs: item.Run ? [item.Run] : [] });
  };
  for (const briefing of model.projection?.Briefings || []) {
    if (briefing.Task !== model.task || (briefing.Run && (!visibleRuns.has(briefing.Run) || briefing.AttemptState && briefing.AttemptState !== 'current'))) continue;
    for (const item of briefing.Interruptions || []) {
      if (normalWaits.has(item.Cause) || normalActions.has(item.NextAction)) continue;
      add({ ...item, Run: item.Run || briefing.Run });
    }
    for (const account of briefing.AccountBlockers || []) {
      if ((briefing.Interruptions || []).some(item => item.Cause === 'account_unavailable')) continue;
      add({ Cause: account.Reason, Title: '계정 확인 필요', Detail: `${account.Name || account.Reference || '연결 계정'} · ${account.Reason}`, Owner: 'operator', NextAction: account.NextAction, Surface: 'accounts', Run: briefing.Run });
    }
  }
  return [...result.values()];
}
const actions = { investigate_runtime_cause: 'Maestro가 원본 근거를 확인하고 원인을 조사합니다.', confirm_exact_effect_receipt: '해당 작업의 실제 실행 결과를 확인합니다.', request_task_execution: '문제를 해결한 뒤 작업을 다시 시작하세요.', configure_role_then_request_task_execution: '역할별 모델을 설정한 뒤 작업을 시작하세요.', review_execution_policy: '현재 실행 정책과 남은 예산을 확인하세요.', review_gate_findings: '구조 검사 결과에서 수정이 필요한 항목을 확인하세요.', inspect_owner_evidence: '담당 시스템의 상세 근거 확인', inspect_current_owner_evidence: '현재 담당 시스템의 근거 확인', review_accounts_then_request_task_execution: '계정 상태 확인 후 작업 시작', repair_configuration: '구성 확인 및 수정' };
export function renderTaskProblems(root, problems, openSettings) {
  const element = (tag, text) => { const node = document.createElement(tag); if (text) node.textContent = text; return node; };
  root.replaceChildren(...problems.map(item => {
    const card = element('article'); card.className = 'task-problem';
    card.append(element('h3', item.Title || item.Cause || '확인 필요'));
    if (item.Detail) card.append(element('p', item.Detail));
    const owner = item.Owner === 'operator' ? '사용자' : item.Owner || '미확인';
    card.append(element('p', `담당 · ${owner}`));
    if (item.NextAction) card.append(element('p', `다음 조치 · ${actions[item.NextAction] || item.NextAction}`));
    const section = { accounts: 'accounts', roles: 'roles' }[item.Surface];
    if (section && openSettings) {
      const button = element('button', section === 'roles' ? '역할별 모델 확인' : 'AI 계정 확인'); button.type = 'button'; button.onclick = () => openSettings(section); card.append(button);
    }
    if (item.Runs.length || item.Evidence?.length) {
      const evidence = element('details'); evidence.append(element('summary', '근거 위치'));
      for (const run of item.Runs) evidence.append(element('p', `실행 · ${run}`));
      for (const reference of item.Evidence || []) evidence.append(element('pre', JSON.stringify(reference, null, 2)));
      card.append(evidence);
    }
    return card;
  }));
}
