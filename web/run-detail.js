import { TaskInputController } from './task-input-model.js';
import { createTaskInputView } from './task-input.js';
import { TaskRequirementsController, createRequirementsView } from './task-requirements.js';
import { recoveryStore } from './recovery-store.js';
import { RunDetailController } from './run-detail-model.js';
import { text as el } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { currentTaskProblems, renderTaskProblems } from './task-problems.js';

export function mountRunDetail(container, goal, task, api, openSettings, visible = true) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <p data-run-status role="status"></p><button type="button" data-run-retry hidden>다시 불러오기</button>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
      <div data-panel><div data-log-content></div></div><div data-task-input></div>
    </section>
    <section data-problems role="tabpanel" id="task-problems-panel" aria-labelledby="run-tab-2" tabindex="0" hidden></section>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const tabs = ['요구사항', '진척', '문제'];
  const panelIDs = ['task-specification-panel', 'run-evidence-panel', 'task-problems-panel'];

  let tab = 0, problems = [], problemSignature = '', progressView;
  let timer, disposed = false, pageSuspended = false, refreshing = false, refreshQueued = false;
  const canObserve = () => !disposed && !pageSuspended && visible && !document.hidden && root.isConnected && (api.metadataReady?.() ?? true);
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project, goal.Bundle.ID, task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab === 2 ? 1 : saved.tab; } catch {}
  const model = new RunDetailController(goal.Bundle.Project, goal.Bundle.ID, task.ID, goal.Bundle.Graph, api, render, task.Workflow);
  const target = { Project: model.project, Goal: model.goal, Task: model.task };
  const requirements = new TaskRequirementsController(target, api, updateInputs);
  const inputs = new TaskInputController(target, api, updateInputs, api.scopeController?.({ kind: 'task', goal: model.goal, task: model.task }));
  const requirementsView = createRequirementsView(requirements, task.Description);
  const inputView = createTaskInputView(inputs, requirements);
  find('[data-specification]').append(requirementsView.element);
  find('[data-task-input]').append(inputView.element);
  function updateInputs() {
    if (disposed) return;
    let receiptsChanged = false;
    for (const receipt of inputs.entries) {
      const row = model.overview.targets.get(`input:${receipt.Command}`);
      if (row && row.input.State !== 'invocation_received' && receipt.State === 'invocation_received') { row.input = { ...row.input, State: receipt.State, Invocation: receipt.Invocation, Run: receipt.Run }; receiptsChanged = true; }
    }
    requirementsView.render(); inputView.render(); if (receiptsChanged && tab === 1) progressView?.update();
  }
  updateInputs();
  find('[data-run-retry]').addEventListener('click', () => model.error ? requestRefresh() : model.overview.load(model.scopeFingerprint, true));
  const tabButtons = tabs.map((name, index) => {
    const button = el('button', name); button.type = 'button'; button.setAttribute('role', 'tab');
    button.id = `run-tab-${index}`; button.setAttribute('aria-controls', panelIDs[index]); button.hidden = index === 2;
    button.addEventListener('click', () => { tab = index; renderTab(); requestRefresh(); });
    button.addEventListener('keydown', event => {
      const visible = problems.length ? [0, 1, 2] : [0, 1], offset = visible.indexOf(index);
      const next = event.key === 'ArrowRight' ? visible[(offset + 1) % visible.length] : event.key === 'ArrowLeft' ? visible[(offset + visible.length - 1) % visible.length] : event.key === 'Home' ? 0 : event.key === 'End' ? visible.at(-1) : null;
      if (next === null) return;
      event.preventDefault(); tab = next; renderTab(); requestRefresh(); tabButtons[next].focus();
    });
    find('[data-tabs]').append(button); return button;
  });
  function renderTab() {
    try { recovery.write({ tab }); } catch {}
    tabButtons.forEach((button, index) => { button.setAttribute('aria-selected', String(tab === index)); button.tabIndex = tab === index ? 0 : -1; find(`#${panelIDs[index]}`).hidden = tab !== index; });
    if (tab === 1) renderPanel();
  }
  function render() {
    const status = find('[data-run-status]');
    status.textContent = model.error ? `실행 상태 조회 실패 · ${model.error}`
      : model.loading || model.overview.loading ? '실행 기록을 불러오는 중입니다.'
        : model.overview.error ? `로그 조회 실패 · ${model.overview.error}`
          : model.overview.warning || '';
    status.hidden = !status.textContent;
    find('[data-run-retry]').hidden = !model.error && !model.overview.retryable;
    find('[data-panel]').hidden = model.invalidEvidence === true;
    if (model.invalidEvidence) problems = [];
    else if (model.evidenceAvailable) problems = currentTaskProblems(model);
    tabButtons[2].hidden = !problems.length;
    tabButtons[2].textContent = `문제 ${problems.length}${!model.evidenceAvailable && problems.length ? ' · 갱신 필요' : ''}`;
    const signature = JSON.stringify(problems);
    if (signature !== problemSignature) { renderTaskProblems(find('[data-problems]'), problems, openSettings); problemSignature = signature; }
    if (tab === 2 && !problems.length) {
      const focused = root.contains(document.activeElement); tab = 1; renderTab(); if (focused) tabButtons[1].focus();
    }
    renderPanel();
  }
  function renderPanel() {
    const panel = find('[data-log-content]'), key = JSON.stringify([model.project, model.goal, model.task]);
    // Preserve the continuous reader and its open Tool details across refreshes.
    if (progressView && panel.contains(progressView.element)) { if (tab === 1) progressView.update(); return; }
    if (tab !== 1) return;
    progressView ||= createProgressView(model.overview, key); progressView.mount(panel);
  }
  async function refresh() {
    if (!canObserve()) return;
    if (refreshing) { refreshQueued = true; return; }
    refreshing = true;
    try { await Promise.all([model.refresh(true), requirements.refresh(), inputs.refresh()]); }
    finally {
      refreshing = false;
      if (refreshQueued) { refreshQueued = false; requestRefresh(); }
    }
  }
  function requestRefresh() {
    if (!canObserve()) return;
    if (refreshing) { refreshQueued = true; return; }
    if (refreshQueued) return;
    clearTimeout(timer); refreshQueued = true;
    timer = setTimeout(() => { timer = undefined; refreshQueued = false; void refresh(); }, 0);
  }
  function visibilityChanged(refresh = true) {
    if (canObserve()) { model.suspended = false; if (refresh) requestRefresh(); }
    else { clearTimeout(timer); timer = undefined; refreshQueued = false; model.suspend(); }
  }
  renderTab();
  visibilityChanged();
  document.addEventListener('visibilitychange', visibilityChanged);
  function pageHidden(event) {
    if (!event.persisted) { dispose(); return; }
    pageSuspended = true;
    visibilityChanged();
  }
  function pageShown(event) {
    if (!event.persisted) return;
    pageSuspended = false;
    visibilityChanged();
  }
  const dispose = () => {
    disposed = true; clearTimeout(timer); inputs.dispose(); requirements.dispose(); model.dispose(); progressView?.dispose();
    document.removeEventListener('visibilitychange', visibilityChanged);
    window.removeEventListener('pagehide', pageHidden);
    window.removeEventListener('pageshow', pageShown);
  };
  window.addEventListener('pagehide', pageHidden);
  window.addEventListener('pageshow', pageShown);
  dispose.invalidate = () => { model.invalidateEvidence(); requestRefresh(); };
  dispose.refresh = requestRefresh;
  dispose.subscriptionChanged = () => visibilityChanged(false);
  dispose.setVisible = next => { if (visible !== next) { visible = next; visibilityChanged(); } };
  return dispose;
}
