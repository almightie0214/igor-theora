import { ScopeController, endpointLabel, refLabel, scopeMark } from './scope-model.js';

const element = (tag, text) => {
  const node = document.createElement(tag);
  node.textContent = text;
  return node;
};
const refs = values => (values || []).map(refLabel).join(', ') || '없음';
function runs(container, values, label) {
  container.append(element('h3', label));
  if (!values?.length) container.append(element('p', '이 query에서 기존 Run 없음 · 범위/Goal 성공을 뜻하지 않습니다.'));
  for (const run of values || []) container.append(element('p', `${run.Included ? '범위 내 기존 실행' : '범위 밖 기존 실행'} · ${refLabel(run.Ref)} · Node ${run.Node} · Run ${run.Run} · ${run.State} · slot ${run.SlotState} · Graph ${run.Graph?.ID ?? '미보고'} / ${run.Graph?.Revision ?? '미보고'}`));
}
function previewEvidence(container, p) {
  if (!p) return;
  const d = p.Decision;
  container.append(element('h3', `${p.Change.Kind === 'add' ? '범위 추가' : '범위 교체'} 미리보기 · scope revision ${p.ScopeRevision}`),
    element('p', `선택 대상 ${(d.Targets || []).length} · 실제 미완료 ${(d.Required || []).length} · 완료 재사용 ${(d.Reused || []).length} · 현재 시작 후보 ${(p.ClaimCandidates || []).length}`),
    element('p', `추가: ${refs(p.Change.Added)} · 제외: ${refs(p.Change.Removed)} · 유지: ${refs(p.Change.Retained)}`));
  for (const endpoint of d.Endpoints || []) container.append(element('p', endpointLabel(endpoint)));
  for (const task of d.Required || []) container.append(element('p', `${task.Automatic ? '자동 선행' : '포함 대상'} · ${refLabel(task.Ref)} · ${task.State} · 기존 Run: ${(task.ActiveRuns || []).map(run => run.Run).join(', ') || '없음'}`));
  for (const task of d.Reused || []) container.append(element('p', `✓ 완료 재사용 · ${refLabel(task.Ref)} · Graph ${task.Graph?.ID} / ${task.Graph?.Revision}`));
  runs(container, p.ExistingRuns, 'Preview snapshot의 기존 실행 · 축소해도 자동 취소하지 않음');
  container.append(element('h3', 'Flow 대기 / 시작 후보'), element('p', '이 local preview는 resource-free query입니다. 실제 workspace·provider/account 가용성이나 예약을 확정하지 않습니다.'));
  for (const node of p.Nodes || []) container.append(element('p', `${refLabel(node.Ref)} / ${node.Node} · ${node.State} · ${(node.Reasons || []).map(reason => reason.Code).join(', ') || '보고된 이유 없음'}`));
  for (const node of p.ClaimCandidates || []) container.append(element('p', `현재 시작 후보 · ${refLabel(node.Ref)} / ${node.Node}`));
  const evidence = element('details', '');
  evidence.append(element('summary', 'Graph revision · digest · 완료 evidence 원본'), element('pre', JSON.stringify(p, null, 2)));
  container.append(evidence);
}

export function mountScope(shell, taskRoot) {
  const root = shell.slot('scope');
  root.innerHTML = `
    <div class="scope-controls">
      <label for="scope-mode">초안 선택 방식</label>
      <select id="scope-mode"><option value="project">현재 Project 전체</option><option value="goals">선택한 Goal</option><option value="through_tasks" selected>선택한 Task까지</option></select>
      <fieldset data-scope-goals hidden><legend>초안 Goal · 복수 선택</legend><div data-scope-goal-options></div></fieldset>
      <p class="muted">현재 등록된 snapshot만 포함합니다. 검색·접기와 무관하며 이후 등록할 작업은 자동 포함하지 않습니다.</p>
      <button type="button" data-scope-refresh disabled>승인 범위 / pause 조회</button>
      <button type="button" data-scope-preview disabled>범위 미리보기</button>
      <p data-scope-freshness role="status">Project 연결 후 owner를 조회하세요.</p>
      <div data-scope-active></div>
      <p data-scope-preview-status role="status">미리보기 전 · 종료점 또는 Goal을 선택하세요.</p>
      <div data-scope-preview-evidence></div>
      <button type="button" data-scope-approve disabled>이 미리보기 범위 승인 / 교체</button>
      <p class="muted">승인은 예약·Run 시작·성공이 아닙니다. 선행 조건을 무시하는 단독 실행은 제공하지 않습니다.</p>
      <label for="scope-pause-reason">Pause / resume 사유</label><input id="scope-pause-reason" autocomplete="off">
      <button type="button" data-scope-pause disabled>새 admission 일시정지</button>
      <button type="button" data-scope-resume disabled>새 admission 재개</button>
      <p class="muted">Pause는 기존 Run을 취소하지 않고 drain을 허용합니다. Resume는 예산 충전·Node park 해제·unknown effect 정산이 아닙니다. 승인·budget·dependency·park/effect·capacity 검사는 owner가 유지합니다.</p>
      <p data-scope-command role="status">실행 command 없음</p>
      <button type="button" data-scope-retry hidden>원본 command 재확인</button>
      <details data-scope-command-record hidden><summary>Command / receipt 원본 · 새 화면을 열기 전에 미확인 command를 보존하세요</summary><pre data-scope-command-json></pre></details>
    </div>`;
  const find = selector => root.querySelector(selector);
  let model, endpoints = [], goals = new Set(), shownPreview;
  function selection() {
    const Mode = find('#scope-mode').value;
    return Mode === 'project' ? { Mode } : Mode === 'goals' ? { Mode, Goals: [...goals].sort() } : { Mode, Endpoints: endpoints };
  }
  function select() {
    find('[data-scope-goals]').hidden = find('#scope-mode').value !== 'goals';
    model?.setSelection(selection());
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
  }
  function render() {
    const connected = !!model;
    find('[data-scope-refresh]').disabled = !connected || model.refreshing || model.busy;
    const s = selection();
    const valid = s.Mode === 'project' || (s.Goals || s.Endpoints).length > 0;
    find('[data-scope-preview]').disabled = !connected || !valid || model.locked || model.loading || model.refreshing;
    find('[data-scope-approve]').disabled = !model?.preview || model.locked || model.loading || model.refreshing;
    for (const name of ['pause', 'resume']) find(`[data-scope-${name}]`).disabled = !connected || model.locked || model.freshness !== 'current' || model.refreshing || !find('#scope-pause-reason').value.trim();
    if (!model) return;
    find('[data-scope-freshness]').textContent = { disconnected: '승인 범위 / pause 조회 전', loading: 'Owner 조회 중', error: 'Owner 조회 실패 · 인증을 확인하고 다시 조회하세요.', stale: '이전 owner 상태 · 갱신 필요 (조회 실패/미확인 command/revision 불일치 가능)', current: 'Owner 조회 snapshot · 각 query의 관측 시점은 다를 수 있습니다.' }[model.freshness];
    const active = find('[data-scope-active]');
    active.replaceChildren();
    if (model.active) {
      active.append(element('h3', `승인된 범위: ${model.active.Revision ? `revision ${model.active.Revision} · ${model.active.CommandID}` : '미승인'}`), element('p', `고정 membership: ${refs(model.active.Members)}`));
      active.append(element('p', `Pause owner: ${model.control.Control.Paused ? '일시정지 · 새 admission 차단' : 'Project pause fence 해제'} · revision ${model.control.Control.Revision} · ${model.control.Control.Reason || '기록된 사유 없음'}`));
      runs(active, model.control.ExistingRuns, 'Control query의 drain / 미정산 실행');
      active.append(element('p', `선택 범위: ${!model.active.Revision ? '미승인' : model.progress.Complete ? '✓ 선택 범위 완료' : '미완료'} · 남은 membership: ${refs(model.progress.Remaining)}`));
      for (const goal of model.progress.Goals || []) active.append(element('p', `Goal ${goal.Goal} · ${goal.State} · 전체 잔여 ${goal.RemainingTasks} · 범위 밖 잔여 ${goal.ExcludedRemainingTasks}`));
    }
    find('[data-scope-preview-status]').textContent = model.previewStatus;
    if (shownPreview !== model.preview) {
      shownPreview = model.preview;
      const container = find('[data-scope-preview-evidence]');
      container.replaceChildren();
      previewEvidence(container, model.preview);
    }
    const c = model.command;
    find('[data-scope-command]').textContent = `${{ idle: '실행 command 없음', pending: '… pending · 결과 미확인', accepted: '✓ accepted · owner receipt 수신 (Run 성공 아님)', rejected: '! rejected / conflict · owner 거부' }[c.state]} · ${c.payload?.CommandID || ''} ${c.reason || ''}${c.receipt ? ` · receipt revision ${c.receipt.Revision}` : ''}`;
    find('[data-scope-retry]').hidden = !c.retryable;
    find('[data-scope-retry]').disabled = model.busy;
    find('[data-scope-command-record]').hidden = !c.payload;
    find('[data-scope-command-json]').textContent = c.payload ? JSON.stringify({ Route: c.route, Command: c.payload, Receipt: c.receipt }, null, 2) : '';
    markGraph();
  }
  find('#scope-mode').addEventListener('change', select);
  find('#scope-pause-reason').addEventListener('input', render);
  find('[data-scope-refresh]').addEventListener('click', () => model.refresh());
  find('[data-scope-preview]').addEventListener('click', () => model.loadPreview());
  find('[data-scope-approve]').addEventListener('click', () => model.approve());
  find('[data-scope-pause]').addEventListener('click', () => model.setPaused(true, find('#scope-pause-reason').value));
  find('[data-scope-resume]').addEventListener('click', () => model.setPaused(false, find('#scope-pause-reason').value));
  find('[data-scope-retry]').addEventListener('click', () => model.retry());
  return {
    connect(project, api) {
      if (!model) { model = new ScopeController(project, api, render); model.setSelection(selection()); }
      else { model.api = api; void model.refresh(); }
      render();
    },
    endpoints(next) { endpoints = next; select(); },
    snapshot(snapshot) {
      const container = find('[data-scope-goal-options]');
      container.replaceChildren();
      const available = new Map((snapshot?.Goals || []).map(g => [g.Bundle.ID, g.Bundle.Objective]));
      for (const id of goals) if (!available.has(id)) available.set(id, '현재 목록에서 누락 · preview 검증 필요');
      for (const [id, title] of available) {
        const label = element('label', '');
        const input = document.createElement('input');
        input.type = 'checkbox'; input.value = id; input.checked = goals.has(id);
        input.addEventListener('change', () => { if (input.checked) goals.add(id); else goals.delete(id); select(); });
        label.append(input, document.createTextNode(` ${title} · ${id}`)); container.append(label);
      }
      if (model) { model.invalidate('목록 snapshot 변경 · 새 미리보기가 필요합니다.'); render(); }
    },
    markGraph,
  };
}
