import { recoveryStore } from './recovery-store.js';
import { stageLabel, runStatus, runDiagnostics } from './task-graph-model.js';
import { RunDetailController, runLabel } from './run-detail-model.js';
import { createLaneMessages } from './lane-messages.js';
import { LaneMessageController } from './lane-messages-model.js';
import { text as el, renderResults } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { GateRestartController } from './gate-restart.js';

export function mountRunDetail(container, goal, task, api, previous, laneMessages = new Map()) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="태스크 상세 탭"></div>
    <article data-specification role="tabpanel" id="task-specification-panel" aria-labelledby="run-tab-0" tabindex="0"></article>
    <section data-work-log role="tabpanel" id="run-evidence-panel" aria-labelledby="run-tab-1" tabindex="0" hidden>
      <div class="run-toolbar"><label>실행 기록<select data-run></select></label><button type="button" data-refresh-runs>새로고침</button></div>
      <p data-run-status role="status"></p><p data-run-identity></p>
      <label data-agent-choice>담당 에이전트<select data-agent></select></label><p data-studio-status></p>
      <div data-panel><div data-current-summary></div><div data-log-content></div><details data-results><summary>실행 결과·검토</summary><div data-result-content></div><div data-recovery></div></details><details data-notes><summary>에이전트에게 메모</summary><div data-message-content></div></details></div>
    </section>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const tabs = ['상세정보', '작업 로그'];
  find('[data-specification]').textContent = task.Description?.trim() ? task.Description : '등록된 설계서가 없습니다.';
  let tab = 0;
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project, goal.Bundle.ID, task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab; } catch {}
  const messageViews = new Map(), progressViews = new Map(), gateRestarts = new Map();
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
  function options(selector, values, selected, placeholder) {
    const select = find(selector); select.replaceChildren(new Option(placeholder, ''));
    for (const [value, label] of values) select.append(new Option(label, value));
    if (selected && !values.some(([value]) => value === selected)) select.append(new Option('선택한 기록 · 이번 조회에서 확인 불가', selected));
    select.value = selected; select.disabled = model.loading || !values.length;
  }
  function render() {
    find('[data-run-status]').textContent = model.error ? `조회 실패 · ${model.error}` : model.loading ? '실행 기록을 불러오는 중입니다.' : model.runs.length ? '' : '아직 실행 기록이 없습니다.';
    find('[data-refresh-runs]').disabled = model.loading;
    options('[data-run]', model.runs.map(r => [r.Run, runLabel(r, model.projection)]), model.selected, '실행 기록 없음');
    options('[data-agent]', model.agents.map((a, i) => [a.ID, `${stageLabel(model.detail?.Stage)} 담당 · 에이전트 기록 ${i + 1}`]), model.agentID, '에이전트 기록 없음');
    find('[data-agent-choice]').hidden = model.agents.length < 2;
    const selected = model.runs.find(r => r.Run === model.selected);
    find('[data-run-identity]').textContent = selected ? `보고 있는 기록: ${stageLabel(model.detail?.Stage || model.detail?.Executor)} · ${selected.Ordinal}번째 시도${runLabel(selected, model.projection).startsWith('과거') ? ' · 과거 시도' : ''}` : '';
    find('[data-studio-status]').textContent = model.projection?.Studio?.Status !== 'ok' && !model.loading ? '에이전트 기록을 불러오지 못했습니다. 새로고침하세요.' : '';
    renderPanel();
  }
  function action(panel, label, handler, disabled = false) {
    const button = el('button', label); button.type = 'button'; button.disabled = model.loading || disabled; button.addEventListener('click', handler); panel.append(button);
  }
  let panelKey = '';
  function renderPanel() {
    const panel = find('[data-log-content]'), key = JSON.stringify([model.project, model.goal, model.selected, model.agentID]);
    const d = model.detail;
    const summary = find('[data-current-summary]'); summary.replaceChildren();
    if (d) {
      summary.append(el('p', runStatus(d.Run, d, runDiagnostics(d.Run, model.projection?.Studio, goal.Bundle.ID))));
      if (d.RemainingWork) summary.append(el('p', d.RemainingWork));
    }
    find('[data-results]').hidden = !d;
    find('[data-notes]').hidden = !model.agent;
    renderResult();
    // Keep the reader and memo DOM when switching tabs or refreshing this run.
    if (key === panelKey && progressViews.has(key)) { if (tab === 1) progressViews.get(key).update(); return; }
    if (tab !== 1) return;
    panel.replaceChildren(); find('[data-message-content]').replaceChildren(); panelKey = key;
    if (!d) return;
    if (!model.agent) { panel.append(el('p', model.loading ? '로그를 불러오는 중입니다.' : '이 실행에는 에이전트 로그가 없습니다.')); return; }
    if (!progressViews.has(key)) progressViews.set(key, createProgressView(model, key));
    progressViews.get(key).mount(panel);
    const target = { Project: model.project, Goal: model.goal, Run: model.selected, Agent: model.agentID };
    const messageKey = JSON.stringify([target.Project, target.Goal, target.Run, target.Agent]);
    if (!laneMessages.has(messageKey)) laneMessages.set(messageKey, new LaneMessageController(target, api));
    if (!messageViews.has(messageKey)) messageViews.set(messageKey, createLaneMessages(laneMessages.get(messageKey)));
    messageViews.get(messageKey).mount(find('[data-message-content]'));
  }
  function renderResult() {
      const panel = find('[data-result-content]'), d = model.detail;
      panel.replaceChildren();
      if (!d) return;
      panel.append(el('p', `단계 ${stageLabel(d.Stage || d.Executor)} · 검토 ${d.Round || '미확인'}회 · ${d.Run.Ordinal}번째 시도`));
      renderResults(panel, d, model.agent);
      const restartableStage = ['prepare_integration', 'structural_gate', 'review', 'publish_integration'].includes(d.Stage);
      const currentBinding = task.Graph.Development?.Nodes?.find(b => b.ID === d.Run.Node && !b.Retired);
      if (restartableStage && currentBinding && d.Run.State === 'suspended' && d.Reason !== 'gate_repair_required') {
        if (!gateRestarts.has(d.Run.Run)) gateRestarts.set(d.Run.Run, new GateRestartController(model.project, model.goal, task.ID, d.Run.Run, api, renderPanel));
        const restart = gateRestarts.get(d.Run.Run);
        panel.append(el('p', '완료된 구현은 보존됩니다. 이전 실행의 종료를 확인한 뒤 통합 준비·검사·검토를 다시 진행합니다.'));
        action(panel, restart.pending ? '다시 시작 결과 확인' : d.Stage === 'structural_gate' ? '실패한 검사 다시 시작' : '중단된 통합 단계 다시 시작', async () => {
          await restart.restart(d);
          if (restart.complete) window.dispatchEvent(new Event('theora-owner-change'));
        }, restart.busy || restart.complete);
        const message = el('p', restart.message); message.setAttribute('role', 'status'); panel.append(message);
      }
  }
  find('[data-refresh-runs]').addEventListener('click', () => model.refresh());
  find('[data-run]').addEventListener('change', event => model.select(event.target.value));
  find('[data-agent]').addEventListener('change', event => model.selectAgent(event.target.value));
  renderTab();
  void model.refresh();
  return () => { model.dispose(); for (const view of [...messageViews.values(), ...progressViews.values()]) view.dispose(); return { selected: model.selected }; };
}
