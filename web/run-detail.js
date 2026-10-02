import { recoveryStore } from './recovery-store.js';
import { RunDetailController } from './run-detail-model.js';
import { text as el } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { logText } from './log-text.js';
import { currentTaskProblems, renderTaskProblems } from './task-problems.js';

export function mountRunDetail(container, goal, task, api, openSettings, visible = true, pollingActive = () => false) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <p data-run-status role="status"></p><button type="button" data-run-retry hidden>다시 불러오기</button>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
      <div data-panel><div data-log-content></div></div>
    </section>
    <section data-problems role="tabpanel" id="task-problems-panel" aria-labelledby="run-tab-2" tabindex="0" hidden></section>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const tabs = ['개요', '진척', '문제'];
  const panelIDs = ['task-specification-panel', 'run-evidence-panel', 'task-problems-panel'];
  find('[data-specification]').append(logText(task.Description?.trim() ? task.Description : '등록된 설계서가 없습니다.'));
  let tab = 0, problems = [], problemSignature = '', progressView;
  let timer, delay, disposed = false, pageSuspended = false, refreshing = false, refreshQueued = false;
  const canObserve = () => !disposed && !pageSuspended && visible && !document.hidden && root.isConnected;
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project, goal.Bundle.ID, task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab === 2 ? 1 : saved.tab; } catch {}
  const model = new RunDetailController(goal.Bundle.Project, goal.Bundle.ID, task.ID, goal.Bundle.Graph, api, render, task.Workflow);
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
  function schedulePoll() {
    if (!canObserve()) { clearTimeout(timer); timer = undefined; refreshQueued = false; return; }
    if (refreshing || refreshQueued) return;
    if (tab === 0) { clearTimeout(timer); timer = undefined; return; }
    const next = pollingActive() ? 3000 : 30000;
    if (timer !== undefined && delay === next) return;
    clearTimeout(timer); delay = next;
    timer = setTimeout(() => { timer = undefined; void refresh(); }, delay);
  }
  async function refresh() {
    if (!canObserve()) return;
    if (refreshing) { refreshQueued = true; return; }
    refreshing = true;
    try { await model.refresh(true); }
    finally {
      refreshing = false;
      if (refreshQueued) { refreshQueued = false; requestRefresh(); }
      else schedulePoll();
    }
  }
  function requestRefresh() {
    if (!canObserve()) return;
    if (refreshing) { refreshQueued = true; return; }
    if (refreshQueued) return;
    clearTimeout(timer); refreshQueued = true;
    timer = setTimeout(() => { timer = undefined; refreshQueued = false; void refresh(); }, 0);
  }
  function visibilityChanged() {
    if (canObserve()) { model.suspended = false; requestRefresh(); }
    else { clearTimeout(timer); timer = undefined; refreshQueued = false; model.suspend(); }
  }
  renderTab();
  visibilityChanged();
  document.addEventListener('visibilitychange', visibilityChanged);
  window.addEventListener('focus', requestRefresh);
  window.addEventListener('theora-owner-change', requestRefresh);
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
    disposed = true; clearTimeout(timer); model.dispose(); progressView?.dispose();
    document.removeEventListener('visibilitychange', visibilityChanged);
    window.removeEventListener('focus', requestRefresh);
    window.removeEventListener('theora-owner-change', requestRefresh);
    window.removeEventListener('pagehide', pageHidden);
    window.removeEventListener('pageshow', pageShown);
  };
  window.addEventListener('pagehide', pageHidden);
  window.addEventListener('pageshow', pageShown);
  dispose.invalidate = () => { model.invalidateEvidence(); requestRefresh(); };
  dispose.updatePolling = schedulePoll;
  dispose.setVisible = next => { if (visible !== next) { visible = next; visibilityChanged(); } };
  return dispose;
}
