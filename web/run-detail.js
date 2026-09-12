import { recoveryStore } from './recovery-store.js';
import { stageLabel, nodeStage, taskStatus, runStatus, runDiagnostics } from './task-graph-model.js';
import { RunDetailController, runLabel } from './run-detail-model.js';
import { createLaneMessages } from './lane-messages.js';
import { LaneMessageController } from './lane-messages-model.js';
import { text as el, technical as json, eventLabel, renderResults } from './run-evidence.js';
import { createProgressView } from './run-progress.js';
import { GateRestartController } from './gate-restart.js';

export function mountRunDetail(container, goal, task, api, previous, laneMessages = new Map()) {
  const root = el('section'); root.className = 'run-detail'; root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-current-summary></div><button type="button" data-refresh-runs>실행 이력 새로고침</button><p data-run-status role="status"></p>
    <details class="run-selection"><summary>다른 단계·이전 시도 보기</summary>
    <label>작업 단계와 시도<select data-run></select></label>
    <label>담당 에이전트 기록<select data-agent></select></label><p data-studio-status></p></details>
    <p data-run-identity></p><div data-tabs role="tablist" aria-label="실행 상세 탭"></div><div data-panel role="tabpanel" tabindex="0"></div>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const tabs = ['개요', '대화·진행 로그', '변경·검토', '기술 정보'];
  let tab = 0;
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project, goal.Bundle.ID, task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab; } catch {}
  const messageViews = new Map(), progressViews = new Map(), gateRestarts = new Map();
  const model = new RunDetailController(goal.Bundle.Project, goal.Bundle.ID, task.ID, goal.Bundle.Graph, api, render);
  model.selected = previous?.selected || model.selected;
  const tabButtons = tabs.map((name, index) => {
    const button = el('button', name); button.type = 'button'; button.setAttribute('role', 'tab');
    button.id = `run-tab-${index}`; button.setAttribute('aria-controls', 'run-evidence-panel');
    button.addEventListener('click', () => { tab = index; renderPanel(); });
    button.addEventListener('keydown', event => {
      const next = event.key === 'ArrowRight' ? (index + 1) % tabs.length : event.key === 'ArrowLeft' ? (index + tabs.length - 1) % tabs.length : event.key === 'Home' ? 0 : event.key === 'End' ? tabs.length - 1 : null;
      if (next === null) return;
      event.preventDefault(); tab = next; renderPanel(); tabButtons[next].focus();
    });
    find('[data-tabs]').append(button); return button;
  });
  find('[data-panel]').id = 'run-evidence-panel';
  function options(selector, values, selected, placeholder) {
    const select = find(selector); select.replaceChildren(new Option(placeholder, ''));
    for (const [value, label] of values) select.append(new Option(label, value));
    if (selected && !values.some(([value]) => value === selected)) select.append(new Option('선택한 기록 · 이번 조회에서 확인 불가', selected));
    select.value = selected; select.disabled = model.loading || !values.length;
  }
  function render() {
    find('[data-run-status]').textContent = model.error ? `조회 실패 · ${model.error} · 연결·인증을 확인하고 다시 조회하세요.` : model.loading ? '실행 이력을 불러오는 중입니다.' : model.runs.length ? `실행 ${model.runs.length}건 · 조회 시각 ${model.projection?.ObservedAt || '미보고'}` : '아직 실행 기록이 없습니다. 작업 상태와 실행 승인을 확인하세요.';
    find('[data-refresh-runs]').disabled = model.loading;
    options('[data-run]', model.runs.map(r => [r.Run, runLabel(r, model.projection)]), model.selected, '실행 기록 없음');
    options('[data-agent]', model.agents.map((a, i) => [a.ID, `${stageLabel(model.detail?.Stage)} 담당 · 에이전트 기록 ${i + 1}`]), model.agentID, '에이전트 기록 없음');
    const selected = model.runs.find(r => r.Run === model.selected);
    find('[data-run-identity]').textContent = selected ? `보고 있는 시도: ${runLabel(selected, model.projection)} · 시작 시각 미보고` : '선택한 실행 없음';
    find('[data-studio-status]').textContent = model.projection?.Studio?.Status !== 'ok' ? '에이전트 이력을 불러오지 못했습니다. 새로고침하세요.' : model.selected && !model.agents.length ? '이 단계에는 에이전트 실행 기록이 없습니다.' : '';
    renderSummary(); renderPanel();
  }
  function renderSummary() {
    const header = find('[data-current-summary]'); header.replaceChildren(el('h4', '현재 작업'));
    if (model.error || model.loading) { header.append(el('p', '현재 상태 확인 중 · 선택한 시도의 기록과 구분해 확인하세요.')); return; }
    const data = model.projection?.Flow?.Data;
    const status = taskStatus(goal, task.ID, data, model.projection?.Studio);
    const currentNodes = task.Graph.Nodes.filter(n => !task.Graph.Development?.Nodes?.find(b => b.ID === n.ID)?.Retired && data?.Runtime?.Nodes?.[n.ID]?.LatestRun);
    const running = currentNodes.filter(n => data.Runtime.Nodes[n.ID].RunState === 'running');
    const nodes = running.length ? running : currentNodes.filter(n => ['parked', 'retry_wait'].includes(data?.Runtime?.Frontier?.Nodes?.[n.ID]?.State));
    header.append(el('p', status.text), el('p', `현재 단계: ${nodes.length ? nodes.map(n => stageLabel(nodeStage(task.Graph, n))).join(' · ') : status.state === 'succeeded' ? '작업 완료' : '진행 단계 미보고'}`));
    const scope = data?.Scope;
    header.append(el('p', scope?.Revision ? ((scope.Members || []).some(ref => ref.Goal === goal.Bundle.ID && ref.Task === task.ID) ? '현재 승인 범위 포함' : '현재 승인 범위 밖') : '현재 승인 범위 미보고'));
  }
  function action(panel, label, handler, disabled = false) {
    const button = el('button', label); button.type = 'button'; button.disabled = model.loading || disabled; button.addEventListener('click', handler); panel.append(button);
  }
  let panelKey = '';
  function renderPanel() {
    try { recovery.write({ tab }); } catch {}
    tabButtons.forEach((button, index) => { button.setAttribute('aria-selected', String(tab === index)); button.tabIndex = tab === index ? 0 : -1; });
    const panel = find('[data-panel]'), key = JSON.stringify([model.project, model.goal, model.selected, model.agentID, tab]);
    // A loading notification must not tear down the log reader or message input.
    if (tab === 1 && key === panelKey && progressViews.has(key)) { progressViews.get(key).update(); return; }
    panel.replaceChildren(); panelKey = key; panel.setAttribute('aria-labelledby', `run-tab-${tab}`);
    if (!model.detail) { panel.append(el('p', model.selected ? '선택한 실행을 조회하지 못했습니다. 선택은 보관됩니다. 실행 이력을 새로고침하세요.' : '아직 실행 기록이 없습니다. 위 작업 상태에서 다음 행동을 확인하세요.')); return; }
    const d = model.detail;
    if (tab === 0) {
      panel.append(el('h4', '선택한 시도의 결과'), el('p', runStatus(d.Run, d, runDiagnostics(d.Run, model.projection?.Studio, goal.Bundle.ID))), el('p', `단계 ${stageLabel(d.Stage || d.Executor)} · 검토 ${d.Round || '미확인'}회 · ${d.Run.Ordinal}번째 시도`));
      const recent = model.agent?.Events?.at(-1);
      panel.append(el('p', `최근 진행: ${recent ? eventLabel(recent) + ' · 기록 ' + recent.Sequence : '기록 미보고'}`));
      if (d.RemainingWork) panel.append(el('h4', '남은 작업'), el('p', d.RemainingWork));
      if (d.GateReport) panel.append(el('p', '검증 결과 확인 필요 · 변경·검토 탭에서 확인하세요.'));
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
      action(panel, '변경·검토 결과 보기', () => { tab = 2; renderPanel(); });
    } else if (tab === 2) renderResults(panel, d, model.agent);
    else if (tab === 3) {
      panel.append(el('h4', '실행·결과 원본'), json(d));
      if (model.agent) panel.append(el('h4', '에이전트 실행 설정'), json(model.agent.Manifest), json(model.agent.Review));
      action(panel, '진행 저장 기록 새로고침', () => model.checkpointsPage(true), !model.agentID);
      if (model.checkpoints) { panel.append(json(model.checkpoints)); if (model.checkpoints.More) action(panel, '다음 기록', () => model.checkpointsPage()); }
    } else if (!model.agent) panel.append(el('p', model.loading ? '대화를 불러오는 중입니다.' : '에이전트 기록이 없습니다. 다른 시도를 선택하거나 새로고침하세요.'));
    else {
      if (!progressViews.has(key)) progressViews.set(key, createProgressView(model, key));
      progressViews.get(key).mount(panel);
      const target = { Project: model.project, Goal: model.goal, Run: model.selected, Agent: model.agentID };
      const messageKey = JSON.stringify([target.Project, target.Goal, target.Run, target.Agent]);
      if (!laneMessages.has(messageKey)) laneMessages.set(messageKey, new LaneMessageController(target, api));
      if (!messageViews.has(messageKey)) messageViews.set(messageKey, createLaneMessages(laneMessages.get(messageKey)));
      messageViews.get(messageKey).mount(panel);
    }
  }
  find('[data-refresh-runs]').addEventListener('click', () => model.refresh());
  find('[data-run]').addEventListener('change', event => model.select(event.target.value));
  find('[data-agent]').addEventListener('change', event => model.selectAgent(event.target.value));
  void model.refresh();
  return () => { model.dispose(); for (const view of [...messageViews.values(), ...progressViews.values()]) view.dispose(); return { selected: model.selected }; };
}
