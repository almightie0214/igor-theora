import { recoveryStore } from './recovery-store.js';
import { RunDetailController, workflowAttemptLabel } from './run-detail-model.js';
import { renderBriefing, renderOperations, text as el } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { logText } from './log-text.js';
import { ALL_RUNS } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';
import { lifecycleLabel } from './task-graph-model.js';

export function mountRunDetail(container, goal, task, api, previous) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<p class="task-detail-current"><strong>현재 상태</strong> <span data-task-status></span></p>
    <div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <div class="run-toolbar" aria-label="작업 실행 제어">
      <button type="button" data-execution-wake>진행 상태 다시 확인</button>
      <button type="button" data-execution-resume>중단한 작업 실행 요청</button>
      <button type="button" data-execution-wake-retry hidden>이전 요청 확인</button>
    </div>
    <p data-execution-wake-status role="status" aria-live="polite"></p>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
      <div class="run-toolbar"><select data-run aria-label="실행 기록"></select></div>
	  <p data-run-status role="status"></p>
	  <p data-studio-status></p>
      <p data-current-briefing role="status"></p>
      <div data-panel><div data-log-content></div></div>
      <details data-briefing-details><summary>실행 근거 상세</summary><div data-briefing></div></details>
      <details data-operation-details><summary>보호 중인 작업과 자원</summary><p data-operation-status role="status" aria-live="polite"></p><div data-operations></div></details>
    </section>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const taskState = find('[data-task-status]');
  taskState.dataset.taskStatus = task.ID;
  taskState.dataset.goal = goal.Bundle.ID;
  taskState.textContent = lifecycleLabel(goal.Tasks?.[task.ID]);
  const tabs = ['상세정보', '작업 로그'];
  find('[data-specification]').append(logText(task.Description?.trim() ? task.Description : '등록된 설계서가 없습니다.'));
  let tab = 0;
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project, goal.Bundle.ID, task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab; } catch {}
  const progressViews = new Map();
  const model = new RunDetailController(goal.Bundle.Project, goal.Bundle.ID, task.ID, goal.Bundle.Graph, api, render);
  model.selected = previous?.selected || model.selected;
  const tabButtons = tabs.map((name, index) => {
    const button = el('button', name); button.type = 'button'; button.setAttribute('role', 'tab');
    button.id = `run-tab-${index}`; button.setAttribute('aria-controls', index ? 'run-evidence-panel' : 'task-specification-panel');
    button.addEventListener('click', () => { tab = index; renderTab(); });
    button.addEventListener('keydown', event => {
      const next = event.key === 'ArrowRight' ? (index + 1) % tabs.length : event.key === 'ArrowLeft' ? (index + tabs.length - 1) % tabs.length : event.key === 'Home' ? 0 : event.key === 'End' ? tabs.length - 1 : null;
      if (next === null) return;
      event.preventDefault(); tab = next; renderTab(); tabButtons[next].focus();
    });
    find('[data-tabs]').append(button); return button;
  });
  function renderTab() {
    try { recovery.write({ tab }); } catch {}
    tabButtons.forEach((button, index) => { button.setAttribute('aria-selected', String(tab === index)); button.tabIndex = tab === index ? 0 : -1; });
    find('[data-specification]').hidden = tab !== 0;
    find('[data-work-log]').hidden = tab !== 1;
    if (tab === 1) renderPanel();
  }
	const optionKeys = new Map();
	let briefingKey = '';
	let operationKey = '';
  let operationSelection = model.selected;
  let previousOperations = [];
  function options(selector, values, selected) {
    const select = find(selector);
    const missing = selected && !values.some(([value]) => value === selected) ? selected : '';
    const key = JSON.stringify([values, missing]);
    if (optionKeys.get(selector) !== key) {
      select.replaceChildren();
      for (const [value, label] of values) select.append(new Option(label, value));
      if (missing) select.append(new Option('선택한 기록 · 이번 조회에서 확인 불가', missing));
      optionKeys.set(selector, key);
    }
    if (select.value !== selected) select.value = selected;
    select.disabled = (model.loading && !model.backgroundLoading) || !values.length;
  }
  function render() {
    find('[data-execution-wake]').disabled = model.wakeBusy || Boolean(model.wakePending);
    find('[data-execution-resume]').disabled = model.wakeBusy || Boolean(model.wakePending) || !model.runs.length;
    find('[data-execution-wake-retry]').hidden = !model.wakePending;
    find('[data-execution-wake-retry]').disabled = model.wakeBusy;
    find('[data-execution-wake-status]').textContent = model.wakeMessage || (model.wakePending ? '이전 실행 요청의 응답을 확인해야 합니다.' : '실행 요청은 현재 승인 범위와 일시정지 상태를 따릅니다.');
    find('[data-run-status]').textContent = model.error ? `조회 실패 · ${model.error}` : model.loading && !model.backgroundLoading ? '실행 기록을 불러오는 중입니다.' : model.runs.length ? '' : '아직 실행 기록이 없습니다.';
	options('[data-run]', [[ALL_RUNS, '전체 보기'], ...model.attempts.map(attempt => [attempt.Key, workflowAttemptLabel(attempt)])], model.selected);
	find('[data-studio-status]').textContent = !model.loading ? ownerProjectionStatus('Studio', model.projection?.Studio) : '';
	const operations = model.evidenceAvailable ? model.runs.filter(run => model.matches(run)).flatMap(run => (run.Operations || []).map(operation => ({ ...operation, Run: run.Run, Ordinal: run.Ordinal, Round: run.Round, AttemptReference: run.AttemptReference, AttemptState: run.AttemptState }))) : [];
	const visibleRuns = new Set(model.runs.filter(run => model.matches(run)).map(run => run.Run));
	const briefings = model.evidenceAvailable ? (model.projection?.Briefings || []).filter(item => item.Task === model.task && (!item.Run || visibleRuns.has(item.Run))) : [];
	const selectionChanged = operationSelection !== model.selected;
	if (selectionChanged) {
	  find('[data-briefing-details]').open = false;
	  find('[data-operation-details]').open = false;
	  operationSelection = model.selected;
	}
	find('[data-current-briefing]').textContent = currentBriefingSummary(briefings);
	const nextBriefingKey = JSON.stringify(briefings);
	if (nextBriefingKey !== briefingKey) {
		briefingKey = nextBriefingKey;
		const briefingPanel = find('[data-briefing]'); briefingPanel.replaceChildren();
		for (const briefing of briefings) renderBriefing(briefingPanel, briefing);
	}
    const nextOperationKey = JSON.stringify(operations);
    if (nextOperationKey !== operationKey) {
      operationKey = nextOperationKey;
      find('[data-operation-status]').textContent = selectionChanged ? operationViewSummary(operations) : operationTransition(previousOperations, operations);
      previousOperations = operations.map(operation => ({ ...operation }));
      const operationPanel = find('[data-operations]'); operationPanel.replaceChildren(); renderOperations(operationPanel, operations);
    }
    renderPanel();
  }
  let panelKey = '';
  function renderPanel() {
    const panel = find('[data-log-content]'), key = JSON.stringify([model.project, model.goal, model.task, model.selected]);
    // Keep the continuous reader DOM when switching tabs or refreshing this run.
    const existing = progressViews.get(key);
    if (key === panelKey && existing && panel.contains(existing.element)) { if (tab === 1) existing.update(); return; }
    if (tab !== 1) return;
    panel.replaceChildren(); panelKey = key;
    if (!progressViews.has(key)) progressViews.set(key, createProgressView(model.overview, key));
    progressViews.get(key).mount(panel);
  }
  find('[data-run]').addEventListener('change', event => model.select(event.target.value));
  find('[data-execution-wake]').addEventListener('click', () => model.wake());
  find('[data-execution-resume]').addEventListener('click', () => model.wake(true));
  find('[data-execution-wake-retry]').addEventListener('click', () => model.retryWake());
  renderTab();
  void model.refresh();
  const polling = setInterval(() => { if (tab === 1 && !model.loading && !model.overview.loading) void model.refresh(true); }, 3000);
  const dispose = () => { clearInterval(polling); model.dispose(); for (const view of progressViews.values()) view.dispose(); return { selected: model.selected }; };
  dispose.invalidate = () => model.invalidateEvidence();
  return dispose;
}

function currentBriefingSummary(briefings) {
  const interruption = briefings.filter(briefing => briefing.AttemptState === 'current').flatMap(briefing => briefing.Interruptions || [])[0];
  return interruption ? `${interruption.Title || interruption.Cause || '현재 중단 근거'} · 현재 담당: ${interruption.Owner || '미연결'} · 다음 행동: ${interruption.NextAction || '미연결'}` : '';
}

function operationViewSummary(operations) {
  return operations.length ? `선택한 보기에서 보호 기록 ${operations.length}건을 표시합니다.` : '선택한 보기에 보호 기록이 없습니다.';
}

function operationTransition(previous, current) {
  if (!previous.length) return current.length ? `보호 기록 ${current.length}건을 현재 owner 근거로 표시합니다.` : '';
  const key = operation => `${operation.Run}\u0000${operation.ID}`;
  const before = new Map(previous.map(operation => [key(operation), operation]));
  const after = new Map(current.map(operation => [key(operation), operation]));
  for (const operation of current) {
    const old = before.get(key(operation));
    const label = `${operation.AttemptReference || operation.Run} · 노드 재시도 ${operation.Ordinal} · ${operation.ID}`;
    if (!old) return `${label} 보호가 추가되었습니다.`;
    if (old.OwnerState !== operation.OwnerState) return `${label} owner가 ${old.OwnerState}에서 ${operation.OwnerState}(으)로 바뀌었습니다.`;
    if (old.State !== operation.State) return `${label} 상태가 ${old.State}에서 ${operation.State}(으)로 바뀌었습니다.`;
  }
  for (const operation of previous) if (!after.has(key(operation))) return `${operation.AttemptReference || operation.Run} · 노드 재시도 ${operation.Ordinal} · ${operation.ID} 보호가 해제되었습니다.`;
  return '';
}
