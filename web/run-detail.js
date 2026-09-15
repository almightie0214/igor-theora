import { recoveryStore } from './recovery-store.js';
import { stageLabel } from './task-graph-model.js';
import { RunDetailController, runLabel } from './run-detail-model.js';
import { text as el } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { logText } from './log-text.js';
import { ALL_RUNS } from './run-overview.js';

export function mountRunDetail(container, goal, task, api, previous) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
      <div class="run-toolbar"><select data-run aria-label="실행 기록"></select></div>
      <p data-run-status role="status"></p>
      <label data-agent-choice>담당 에이전트<select data-agent></select></label><p data-studio-status></p>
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
  function options(selector, values, selected, placeholder) {
    const select = find(selector);
    const missing = selected && !values.some(([value]) => value === selected) ? selected : '';
    const key = JSON.stringify([values, missing]);
    if (optionKeys.get(selector) !== key) {
      select.replaceChildren(new Option(placeholder, ''));
      for (const [value, label] of values) select.append(new Option(label, value));
      if (missing) select.append(new Option('선택한 기록 · 이번 조회에서 확인 불가', missing));
      optionKeys.set(selector, key);
    }
    if (select.value !== selected) select.value = selected;
    select.disabled = (model.loading && !model.backgroundLoading) || !values.length;
  }
  function render() {
    find('[data-run-status]').textContent = model.error ? `조회 실패 · ${model.error}` : model.loading && !model.backgroundLoading ? '실행 기록을 불러오는 중입니다.' : model.runs.length ? '' : '아직 실행 기록이 없습니다.';
    options('[data-run]', [[ALL_RUNS, '전체 보기'], ...model.runs.map(r => [r.Run, runLabel(r, model.projection)])], model.selected, '실행 기록 없음');
    options('[data-agent]', model.agents.map((a, i) => [a.ID, `${stageLabel(model.detail?.Stage)} 담당 · 에이전트 기록 ${i + 1}`]), model.agentID, '에이전트 기록 없음');
    find('[data-agent-choice]').hidden = model.agents.length < 2;
    find('[data-studio-status]').textContent = model.projection?.Studio?.Status !== 'ok' && !model.loading ? '에이전트 기록을 불러오지 못했습니다. 자동으로 다시 조회합니다.' : '';
    renderPanel();
  }
  let panelKey = '';
  function renderPanel() {
    const panel = find('[data-log-content]'), key = JSON.stringify([model.project, model.goal, model.selected, model.agentID]);
    const d = model.detail;
    // Keep the continuous reader DOM when switching tabs or refreshing this run.
    const existing = progressViews.get(key);
    if (key === panelKey && existing && panel.contains(existing.element)) { if (tab === 1) existing.update(); return; }
    if (tab !== 1) return;
    panel.replaceChildren(); panelKey = key;
    if (model.selected === ALL_RUNS) {
      if (!progressViews.has(key)) progressViews.set(key, createProgressView(model.overview, key));
      progressViews.get(key).mount(panel); return;
    }
    if (!d) return;
    if (!model.agent) { panel.append(el('p', model.loading ? '로그를 불러오는 중입니다.' : '이 실행에는 에이전트 로그가 없습니다.')); return; }
    if (!progressViews.has(key)) progressViews.set(key, createProgressView(model, key));
    progressViews.get(key).mount(panel);
  }
  find('[data-run]').addEventListener('change', event => model.select(event.target.value));
  find('[data-agent]').addEventListener('change', event => model.selectAgent(event.target.value));
  renderTab();
  void model.refresh();
  const polling = setInterval(() => { if (tab === 1 && !model.loading && !model.overview.loading) void model.refresh(true); }, 3000);
  return () => { clearInterval(polling); model.dispose(); for (const view of progressViews.values()) view.dispose(); return { selected: model.selected }; };
}
