import { recoveryStore } from './recovery-store.js';
import { RunDetailController } from './run-detail-model.js';
import { renderBriefing, renderOperations, text as el } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { logText } from './log-text.js';
import { ALL_RUNS } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';

export function mountRunDetail(container, goal, task, api, previous) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
      <div class="run-toolbar"><select data-run aria-label="실행 기록"></select></div>
	  <p data-run-status role="status"></p>
	  <p data-studio-status></p>
	  <div data-briefing></div>
	  <p data-operation-status role="status" aria-live="polite"></p>
      <div data-operations></div>
      <div data-panel><div data-log-content></div></div>
    </section>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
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
    find('[data-run-status]').textContent = model.error ? `조회 실패 · ${model.error}` : model.loading && !model.backgroundLoading ? '실행 기록을 불러오는 중입니다.' : model.runs.length ? '' : '아직 실행 기록이 없습니다.';
    options('[data-run]', [[ALL_RUNS, '전체 보기'], ...model.attempts.map(attempt => [`attempt:${attempt}`, `${attempt}번째 시도`])], model.selected);
	find('[data-studio-status]').textContent = !model.loading ? ownerProjectionStatus('Studio', model.projection?.Studio) : '';
	  const operations = model.runs.filter(run => model.selected === ALL_RUNS || model.selected === `attempt:${run.Ordinal}`).flatMap(run => (run.Operations || []).map(operation => ({ ...operation, Run: run.Run, Ordinal: run.Ordinal })));
	const visibleRuns = new Set(model.runs.filter(run => model.selected === ALL_RUNS || model.selected === `attempt:${run.Ordinal}`).map(run => run.Run));
	const briefings = (model.projection?.Briefings || []).filter(item => item.Task === model.task && (!item.Run || visibleRuns.has(item.Run)));
	const nextBriefingKey = JSON.stringify(briefings);
	if (nextBriefingKey !== briefingKey) {
		briefingKey = nextBriefingKey;
		const briefingPanel = find('[data-briefing]'); briefingPanel.replaceChildren();
		for (const briefing of briefings) renderBriefing(briefingPanel, briefing);
	}
    const nextOperationKey = JSON.stringify(operations);
    if (nextOperationKey !== operationKey) {
      operationKey = nextOperationKey;
      const selectionChanged = operationSelection !== model.selected;
      operationSelection = model.selected;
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
  renderTab();
  void model.refresh();
  const polling = setInterval(() => { if (tab === 1 && !model.loading && !model.overview.loading) void model.refresh(true); }, 3000);
  return () => { clearInterval(polling); model.dispose(); for (const view of progressViews.values()) view.dispose(); return { selected: model.selected }; };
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
    const label = `${operation.Ordinal}번째 시도 ${operation.ID}`;
    if (!old) return `${label} 보호가 추가되었습니다.`;
    if (old.OwnerState !== operation.OwnerState) return `${label} owner가 ${old.OwnerState}에서 ${operation.OwnerState}(으)로 바뀌었습니다.`;
    if (old.State !== operation.State) return `${label} 상태가 ${old.State}에서 ${operation.State}(으)로 바뀌었습니다.`;
  }
  for (const operation of previous) if (!after.has(key(operation))) return `${operation.Ordinal}번째 시도 ${operation.ID} 보호가 해제되었습니다.`;
  return '';
}
