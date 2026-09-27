import { recoveryStore } from './recovery-store.js';
import { RunDetailController } from './run-detail-model.js';
import { text as el } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { logText } from './log-text.js';
import { ownerProjectionStatus } from './projection-status.js';
import { accountBlockerMessages, lifecycleLabel } from './task-graph-model.js';

export function mountRunDetail(container, goal, task, api) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<p class="task-detail-current"><strong>현재 상태</strong> <span data-task-status></span></p>
    <div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
	  <p data-run-status role="status"></p>
	  <button type="button" data-run-retry hidden>작업 로그 다시 불러오기</button>
	  <p data-studio-status></p>
      <p data-current-briefing role="status"></p>
      <div data-panel><div data-log-content></div></div>
    </section>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const taskState = find('[data-task-status]');
  taskState.dataset.taskStatus = task.ID;
  taskState.dataset.goal = goal.Bundle.ID;
  taskState.textContent = lifecycleLabel(goal.Tasks?.[task.ID]);
  const tabs = ['개요', '진척'];
  find('[data-specification]').append(logText(task.Description?.trim() ? task.Description : '등록된 설계서가 없습니다.'));
  let tab = 0;
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project, goal.Bundle.ID, task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab; } catch {}
  let progressView;
  const model = new RunDetailController(goal.Bundle.Project, goal.Bundle.ID, task.ID, goal.Bundle.Graph, api, render, task.Graph);
  find('[data-run-retry]').addEventListener('click', () => model.overview.load(model.scopeFingerprint, true));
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
  function render() {
    find('[data-run-status]').textContent = model.error ? `조회 실패 · ${model.error}`
      : model.loading || model.overview.loading ? '실행 기록을 불러오는 중입니다.'
        : model.overview.error ? `조회 실패 · ${model.overview.error}`
          : model.overview.verifiedEmpty ? '아직 실행 기록이 없습니다.' : '';
    find('[data-run-retry]').hidden = !model.overview.retryable;
	find('[data-panel]').hidden = model.invalidEvidence === true;
	find('[data-studio-status]').textContent = !model.loading ? ownerProjectionStatus('Studio', model.projection?.Studio) : '';
	const visibleRuns = new Set(model.runs.map(run => run.Run));
	const briefings = model.evidenceAvailable ? (model.projection?.Briefings || []).filter(item => item.Task === model.task && (!item.Run || visibleRuns.has(item.Run))) : [];
	find('[data-current-briefing]').textContent = currentBriefingSummary(briefings);
    renderPanel();
  }
  function renderPanel() {
    const panel = find('[data-log-content]'), key = JSON.stringify([model.project, model.goal, model.task]);
    // Keep the continuous reader DOM when switching tabs or refreshing this run.
    if (progressView && panel.contains(progressView.element)) { if (tab === 1) progressView.update(); return; }
    if (tab !== 1) return;
    panel.replaceChildren();
    progressView ||= createProgressView(model.overview, key);
    progressView.mount(panel);
  }
  renderTab();
  void model.refresh();
  // Execution metadata may change the current Graph scope; log bodies never poll.
  const polling = setInterval(() => { if (tab === 1 && !model.loading) void model.refresh(true); }, 3000);
  const dispose = () => { clearInterval(polling); model.dispose(); progressView?.dispose(); };
  dispose.invalidate = () => model.invalidateEvidence();
  return dispose;
}

function currentBriefingSummary(briefings) {
  const messages = briefings
    .filter(briefing => briefing.AttemptState === 'current' || !briefing.Run)
    .flatMap(briefing => [
      ...(briefing.Interruptions || []).map(interruption => `${interruption.Title || interruption.Cause || '현재 중단 근거'} · 현재 담당: ${interruption.Owner || '미연결'} · 다음 행동: ${interruption.NextAction || '미연결'}`),
      ...accountBlockerMessages(briefing),
    ]);
  return [...new Set(messages)].join('\n');
}
