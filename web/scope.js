import { recoveryStore, commandStatus } from './recovery-store.js';
import { ScopeController, scopeMark } from './scope-model.js';
import { lifecycleLabel, reasonText } from './task-graph-model.js';
import { limitsSummary } from './execution-settings.js';
import { icon } from './lucide.js';
import { mountPermissions } from './permissions.js';

const element = (tag, text) => {
  const node = document.createElement(tag);
  node.textContent = text;
  return node;
};
const refs = (values, label) => (values || []).map(label).join(', ') || '없음';
function runs(container, values, title, label) {
  if (!values?.length) return;
  container.append(element('h3', title));
  for (const run of values) container.append(element('p', `${label(run.Ref)} · ${run.SlotState === 'quarantined' || run.State === 'unknown_effect' ? '실행 결과 확인 필요 · 개발 세션에서 확인하세요.' : lifecycleLabel(run.State)}${run.Included ? '' : ' · 범위 밖'}`));
}
function previewEvidence(container, p, label) {
  if (!p) return;
  const d = p.Decision;
  container.append(element('p', p.Policy?.Revision ? `실행 설정: ${limitsSummary(p.Policy.Limits)}` : '실행·예산 설정에서 기본값을 저장한 뒤 시작할 수 있습니다.'));
  container.append(element('h3', p.Change.Kind === 'add' ? '실행 범위 추가' : '실행 범위 변경'),
    element('p', `선택 대상 ${(d.Targets || []).length}개 · 남은 작업 ${(d.Required || []).length}개 · 이미 완료 ${(d.Reused || []).length}개`),
    element('p', `추가: ${refs(p.Change.Added, label)} · 제외: ${refs(p.Change.Removed, label)}`));
  for (const endpoint of d.Endpoints || []) container.append(element('p', `${label(endpoint.Ref)}${({ until: '까지 실행', only: '만 실행', already_complete: ' · 이미 완료' })[endpoint.Mode] || ' · 범위 확인 필요'}`));
  for (const task of d.Required || []) container.append(element('p', `${task.Automatic ? '필요한 선행 작업' : '포함 작업'} · ${label(task.Ref)}`));
  for (const task of d.Reused || []) container.append(element('p', `✓ 이미 완료 · ${label(task.Ref)}`));
  runs(container, p.ExistingRuns, '진행 중인 실행 · 범위를 줄여도 계속됩니다', label);
  const reasons = new Map();
  for (const node of p.Nodes || []) {
    if (!node.Reasons?.length) continue;
    const key = JSON.stringify([node.Ref.Goal, node.Ref.Task]);
    if (!reasons.has(key)) reasons.set(key, { ref: node.Ref, messages: new Set() });
    for (const reason of node.Reasons) reasons.get(key).messages.add(reasonText(reason.Code));
  }
  if (reasons.size) {
    const explanation = element('details', '');
    explanation.dataset.previewReasons = '';
    explanation.append(element('summary', `작업별 대기·확인 이유 (${reasons.size}개)`));
    for (const { ref, messages } of reasons.values()) explanation.append(element('p', `${label(ref)} · ${[...messages].join(' ')}`));
    container.append(explanation);
  }
  const evidence = element('details', '');
  evidence.append(element('summary', '기술 진단'), element('pre', JSON.stringify(p, null, 2)));
  container.append(evidence);
}

export function mountScope(shell, taskRoot) {
  const root = shell.slot('scope');
  root.innerHTML = `
    <div class="scope-controls">
      <div class="scope-main-controls"><span class="scope-title">${icon('target')}실행 범위</span>
      <div class="segmented" role="group" aria-label="실행 범위 선택">${[['project','전체 프로젝트'],['goals','목표 선택'],['through_tasks','작업까지']].map(([mode,label]) => `<button type="button" data-scope-mode="${mode}" aria-pressed="${mode === 'through_tasks'}">${label}</button>`).join('')}</div>
      <label class="sr-only" for="scope-mode">초안 선택 방식</label><select id="scope-mode" class="sr-only" tabindex="-1" aria-hidden="true"><option value="project">현재 프로젝트 전체</option><option value="goals">선택한 목표</option><option value="through_tasks" selected>선택한 작업까지</option></select>
      <button type="button" class="iconbutton" data-scope-refresh disabled aria-label="승인 범위 / pause 조회" title="승인 범위 새로고침">${icon('refresh-cw')}</button>
      <button type="button" class="primary" data-scope-preview disabled>${icon('play')}범위 미리보기</button></div>
      <div class="scope-summary">${icon('git-branch')}<div data-endpoint-slot></div><details><summary>승인 범위·일시정지</summary><div data-scope-management></div></details></div>
      <div data-slot="execution-actions"></div>
      <fieldset data-scope-goals hidden><legend>목표 선택 · 복수 선택</legend><div data-scope-goal-options></div></fieldset>
      <p data-scope-freshness role="status" hidden>Project 연결 후 owner를 조회하세요.</p>
      <details class="scope-observation"><summary data-active-summary>승인된 범위와 실행 상태</summary>
      <div data-scope-active></div></details>
      <p data-scope-preview-status role="status">미리보기 전 · 종료점 또는 Goal을 선택하세요.</p>
      <section class="scope-preview" data-preview-panel hidden aria-label="실행 범위 승인"><div data-scope-preview-evidence></div><div data-task-delegations></div>
      <button type="button" data-scope-approve disabled>이 미리보기 범위 승인 / 교체</button>
      <p class="muted">승인한 작업은 실행 조건이 갖춰지면 시작됩니다. 나중에 등록한 작업은 포함되지 않습니다.</p></section>
      <details class="scope-pause-controls"><summary>실행 일시정지 / 재개</summary>
      <label for="scope-pause-reason">일시정지·재개 사유</label><input id="scope-pause-reason" autocomplete="off">
      <button type="button" data-scope-pause disabled>새 작업 시작 일시정지</button>
      <button type="button" data-scope-resume disabled>새 작업 시작 재개</button>
      <p class="muted">진행 중인 작업은 계속됩니다. 재개해도 소진된 예산이나 별도로 중단된 작업은 복구되지 않습니다.</p></details>
      <p data-scope-command role="status" hidden>실행 command 없음</p>
      <button type="button" data-scope-retry hidden>저장 결과 다시 확인</button>
      <details data-scope-command-record hidden><summary>기술 진단</summary><pre data-scope-command-json></pre></details>
    </div>`;
  const find = selector => root.querySelector(selector);
  find('.scope-summary').insertBefore(find('[data-scope-preview-status]'), find('.scope-summary details'));
  for (const selector of ['.scope-observation', '.scope-pause-controls']) find('[data-scope-management]').append(find(selector));
  let model, endpoints = [], goals = new Set(), shownPreview, recovery;
  const names = new Map();
  const label = ref => names.get(JSON.stringify([ref.Goal, ref.Task])) || '현재 목록에 없는 작업';
  const permissions = mountPermissions(find('[data-task-delegations]'), (Goal,Task) => label({Goal,Task}), {compact:true,recoveryKey:'permission-initial'});
  function selection() {
    const Mode = find('#scope-mode').value;
    return Mode === 'project' ? { Mode } : Mode === 'goals' ? { Mode, Goals: [...goals].sort() } : { Mode, Endpoints: endpoints };
  }
  function select() {
    for (const button of root.querySelectorAll('[data-scope-mode]')) button.setAttribute('aria-pressed', String(button.dataset.scopeMode === find('#scope-mode').value));
    find('[data-scope-goals]').hidden = find('#scope-mode').value !== 'goals';
    model?.setSelection(selection());
    try { recovery?.write({ mode:find('#scope-mode').value, goals:[...goals], reason:find('#scope-pause-reason').value }); } catch { model.recoveryError = '초안 복구 저장 실패'; }
    render();
  }
  function markGraph() {
    for (const button of taskRoot.querySelectorAll('[data-task]')) {
      let label = button.querySelector('[data-scope-mark]');
      if (!label) { label = element('span', ''); label.dataset.scopeMark = ''; button.append(label); }
      const mark = scopeMark(model?.preview, { Goal: button.dataset.goal, Task: button.dataset.task });
      label.textContent = mark ? `미리보기: ${mark}` : '';
      button.dataset.scopeMembership = mark;
    }
    for (const canvas of taskRoot.querySelectorAll('[data-task-canvas]')) {
      for (const edge of canvas.querySelectorAll('.task-edge')) {
        const marks = [edge.dataset.from, edge.dataset.to].map(Task => scopeMark(model?.preview, { Goal: canvas.dataset.goal, Task }));
        edge.dataset.scope = marks.includes('범위 밖') ? 'excluded' : marks.every(Boolean) ? 'included' : '';
      }
    }
  }
  function render() {
    const connected = !!model;
    find('[data-scope-refresh]').disabled = !connected || model.refreshing || model.busy;
    const s = selection();
    const valid = s.Mode === 'project' || (s.Goals || s.Endpoints).length > 0;
    const summary = s.Mode === 'project' ? '전체 프로젝트' : s.Mode === 'goals' ? `Goal ${s.Goals.length}개` : `종료점 ${s.Endpoints.length}개까지`;
    find('[data-scope-preview]').textContent = `${summary} · 범위 미리보기`;
    const d = model?.preview?.Decision;
    find('[data-scope-approve]').textContent = d ? `미완료 ${d.Required?.length || 0}개 · 자동 선행 ${d.Required?.filter(task => task.Automatic).length || 0}개 포함 · 범위 승인 / 교체` : '미리보기 범위 승인 / 교체';
    find('[data-scope-preview]').disabled = !connected || !valid || model.locked || model.loading || model.refreshing;
    find('[data-scope-approve]').disabled = !model?.preview || model.locked || model.loading || model.refreshing;
    for (const name of ['pause', 'resume']) find(`[data-scope-${name}]`).disabled = !connected || model.locked || model.freshness !== 'current' || model.refreshing || !find('#scope-pause-reason').value.trim();
    if (!model) return;
    find('[data-scope-freshness]').textContent = model.freshness === 'loading' ? '실행 상태를 불러오는 중입니다.' : '실행 상태가 변경되었거나 조회에 실패했습니다. 저장 결과를 확인하고 새로고침하세요.';
    find('[data-scope-freshness]').hidden = ['current', 'disconnected'].includes(model.freshness);
    find('[data-active-summary]').textContent = !model.active ? '승인된 범위와 실행 상태' : `승인 범위 ${model.active.Members?.length || 0}개 · ${!model.active.Revision ? '미승인' : model.progress.Complete ? '✓ 선택 범위 완료' : '미완료'} · ${model.control.Control.Paused ? '새 실행 일시정지' : '실행 준비 중'}`;
    const active = find('[data-scope-active]');
    active.replaceChildren();
    if (model.active) {
      active.append(element('h3', model.active.Revision ? '승인된 실행 범위' : '실행 범위 승인 필요'), element('p', refs(model.active.Members, label)));
      if (model.control.Control.Paused) active.append(element('p', `새 작업 시작이 일시정지되었습니다. ${model.control.Control.Reason || ''}`));
      runs(active, model.control.ExistingRuns, '진행 중이거나 결과 확인이 필요한 실행', label);
      active.append(element('p', `선택 범위: ${!model.active.Revision ? '미승인' : model.progress.Complete ? '✓ 선택 범위 완료' : '미완료'} · 남은 작업: ${refs(model.progress.Remaining, label)}`));
      for (const goal of model.progress.Goals || []) active.append(element('p', `${names.get(JSON.stringify([goal.Goal, null])) || '목표'} · ${lifecycleLabel(goal.State)} · 남은 작업 ${goal.RemainingTasks}개 · 범위 밖 ${goal.ExcludedRemainingTasks}개`));
    }
    find('[data-scope-preview-status]').textContent = model.previewStatus;
    if (shownPreview !== model.preview) {
      shownPreview = model.preview;
      const container = find('[data-scope-preview-evidence]');
      container.replaceChildren();
      previewEvidence(container, model.preview, label);
      permissions.tasks((model.preview?.Decision.Required || []).map(task => task.Ref));
    }
    const c = model.command;
    find('[data-preview-panel]').hidden = !model.preview;
    find('[data-scope-command]').hidden = c.state === 'idle';
    find('[data-scope-command]').textContent = commandStatus(model);
    if (c.state === 'rejected') {
      if (/HTTP 403|authority_required|authority_denied/.test(c.reason || '')) find('[data-scope-command]').textContent = '읽기 전용 · 실행 범위를 변경하거나 일시정지·재개할 권한이 없습니다. 프로젝트 관리자에게 권한을 요청하세요.';
      else if (c.reason?.includes('HTTP 401')) find('[data-scope-command]').textContent = '인증이 만료되었거나 연결 정보가 올바르지 않습니다. 프로젝트 연결에서 인증을 갱신하세요.';
      else if (c.reason?.includes('execution_resume_blocked')) find('[data-scope-command]').textContent = '재개할 수 없습니다. 중단된 작업의 예산과 실행 결과 확인을 먼저 마치세요.';
      else if (c.reason?.includes('stale')) find('[data-scope-command]').textContent = '실행 범위가 변경되어 저장하지 못했습니다. 미리보기를 다시 확인하세요.';
    }
    find('[data-scope-retry]').hidden = !c.retryable;
    find('[data-scope-retry]').disabled = model.busy;
    find('[data-scope-command-record]').hidden = !c.payload;
    find('[data-scope-command-json]').textContent = c.payload ? JSON.stringify({ Route: c.route, Command: c.payload, Receipt: c.receipt, State: c.state, Reason: c.reason }, null, 2) : '';
    markGraph();
  }
  find('#scope-mode').addEventListener('change', select);
  for (const button of root.querySelectorAll('[data-scope-mode]')) button.addEventListener('click', () => { find('#scope-mode').value = button.dataset.scopeMode; select(); });
  find('#scope-pause-reason').addEventListener('input', select);
  find('[data-scope-refresh]').addEventListener('click', () => model.refresh());
  find('[data-scope-preview]').addEventListener('click', () => model.loadPreview());
  find('[data-scope-approve]').addEventListener('click', () => model.approve());
  find('[data-scope-pause]').addEventListener('click', () => model.setPaused(true, find('#scope-pause-reason').value));
  find('[data-scope-resume]').addEventListener('click', () => model.setPaused(false, find('#scope-pause-reason').value));
  find('[data-scope-retry]').addEventListener('click', () => model.retry());
  return {
    connect(project, api) {
      permissions.connect(project, api);
      if (!model) {
        model = new ScopeController(project, api, render); recovery = recoveryStore('scope-draft',project);
        try { const saved = recovery.read(); if (saved) { find('#scope-mode').value = saved.mode; goals = new Set(saved.goals); find('#scope-pause-reason').value = saved.reason || ''; } } catch { model.recoveryError = '저장한 초안을 읽지 못했습니다.'; }
        model.setSelection(selection());
      }
      else { model.api = api; void model.refresh(); }
      render();
    },
    endpoints(next) { endpoints = next; select(); },
    snapshot(snapshot) {
      names.clear();
      for (const goal of snapshot?.Goals || []) {
        names.set(JSON.stringify([goal.Bundle.ID, null]), goal.Bundle.Objective);
        for (const task of goal.Bundle.Tasks) names.set(JSON.stringify([goal.Bundle.ID, task.ID]), `${goal.Bundle.Objective} / ${task.Objective}`);
      }
      const container = find('[data-scope-goal-options]');
      container.replaceChildren();
      const available = new Map((snapshot?.Goals || []).map(g => [g.Bundle.ID, g.Bundle.Objective]));
      for (const id of goals) if (!available.has(id)) available.set(id, '현재 목록에서 누락 · preview 검증 필요');
      for (const [id, title] of available) {
        const label = element('label', '');
        const input = document.createElement('input');
        input.type = 'checkbox'; input.value = id; input.checked = goals.has(id);
        input.addEventListener('change', () => { if (input.checked) goals.add(id); else goals.delete(id); select(); });
        label.append(input, document.createTextNode(` ${title}`)); container.append(label);
      }
      if (model) { model.invalidate('작업 목록이 변경되었습니다. 실행 범위를 다시 확인하세요.'); render(); }
    },
    markGraph,
  };
}
