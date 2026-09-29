import { lifecycleLabel, stageLabel } from './task-graph-model.js';

// Current owner briefings only. A failed historical Tool is not a current problem.
const normalWaits = new Set(['waiting_dependency', 'dependency_wait', 'retry_wait', 'resource_wait', 'integration_wait', 'scope_required', 'scope_excluded', 'scope_empty', 'execution_scope_required', 'execution_scope_excluded', 'execution_scope_empty', 'execution_paused', 'execution_held', 'execution_stopped', 'self_stopped', 'ancestor_stopped']);
const normalActions = new Set(['wait_for_dependency', 'wait_for_retry', 'wait_for_resource', 'wait_for_integration']);
export function currentTaskProblems(model) {
  if (!model.evidenceAvailable) return [];
  const visibleRuns = new Set(model.runs.map(run => run.Run));
  const result = new Map();
  const add = item => {
    const reason = item.Reported?.Reason || item.Detail;
    const next = item.Reported?.NextAction || item.NextAction;
    const key = JSON.stringify([item.Stage, item.Title, item.Owner, reason, next]);
    const prior = result.get(key);
    if (prior) {
      if (item.Run && !prior.Runs.includes(item.Run)) prior.Runs.push(item.Run);
      if (item.Cause && !prior.Causes.includes(item.Cause)) prior.Causes.push(item.Cause);
      return;
    }
    result.set(key, { ...item, Causes: item.Cause ? [item.Cause] : [], Runs: item.Run ? [item.Run] : [] });
  };
  for (const briefing of model.projection?.Briefings || []) {
    if (briefing.Task !== model.task || (briefing.Run && (!visibleRuns.has(briefing.Run) || briefing.AttemptState && briefing.AttemptState !== 'current'))) continue;
    for (const item of briefing.Interruptions || []) {
      if (normalWaits.has(item.Cause) || normalActions.has(item.NextAction)) continue;
      add({ ...item, TaskState: briefing.State, Run: item.Run || briefing.Run });
    }
    for (const account of briefing.AccountBlockers || []) {
      if ((briefing.Interruptions || []).some(item => item.Cause === 'account_unavailable')) continue;
      add({ Cause: account.Reason, Title: '계정 확인 필요', Detail: `${account.Name || account.Reference || '연결 계정'} · ${account.Reason}`, Owner: 'operator', NextAction: account.NextAction, Stage: account.Stage, Wake: account.Wake, TaskState: briefing.State, Surface: 'accounts', Run: briefing.Run });
    }
  }
  return [...result.values()];
}
const actions = { investigate_runtime_cause: 'Maestro가 누락된 source와 workspace owner 근거를 확인해 복구 또는 대체 조건을 결정합니다.', confirm_exact_effect_receipt: '해당 작업의 실제 실행 결과를 확인합니다.', request_task_execution: '문제를 해결한 뒤 작업을 다시 시작하세요.', configure_role_then_request_task_execution: '역할별 모델을 설정한 뒤 작업을 시작하세요.', review_execution_policy: '현재 실행 정책과 남은 예산을 확인하세요.', review_gate_findings: '구조 검사 결과에서 수정이 필요한 항목을 확인하세요.', inspect_owner_evidence: '담당 시스템의 상세 근거 확인', inspect_current_owner_evidence: '현재 담당 시스템의 근거 확인', review_accounts_then_request_task_execution: '계정 상태 확인 후 작업 시작', repair_configuration: '구성 확인 및 수정' };
export function renderTaskProblems(root, problems, openSettings) {
  const element = (tag, text) => { const node = document.createElement(tag); if (text) node.textContent = text; return node; };
  root.replaceChildren(...problems.map(item => {
    const card = element('article'); card.className = 'task-problem';
    card.append(element('h3', item.Title || item.Cause || '확인 필요'));
    if (item.TaskState) card.append(element('p', `상태 · ${lifecycleLabel(item.TaskState)}`));
    if (item.Stage) card.append(element('p', `단계 · ${stageLabel(item.Stage)}`));
    const reason = item.Reported?.Reason || item.Detail || item.Cause;
    if (reason) card.append(element('p', `원인 · ${reason}`));
    if (item.Causes.length) card.append(element('p', `원인 코드 · ${item.Causes.join(' / ')}`));
    const owner = item.Owner === 'operator' ? '사용자' : item.Owner || '미확인';
    card.append(element('p', `담당 · ${owner}`));
    if (item.Wake) card.append(element('p', `재시도 · ${item.Wake.Automatic ? '조건 충족 시 자동 재평가' : '자동 재시도 없음'}`));
    const resume = item.Reported?.ResumeCondition || item.Wake?.Condition;
    if (resume) card.append(element('p', `재개 조건 · ${resume}`));
		const reported = item.Reported?.NextAction;
		const next = actions[reported] || reported || actions[item.NextAction] || item.NextAction;
    if (next) card.append(element('p', `다음 조치 · ${next}`));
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
