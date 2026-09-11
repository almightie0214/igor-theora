import { recoveryStore } from './recovery-store.js';
import { stageLabel } from './task-graph-model.js';
import { runStatus, runDiagnostics } from './task-graph-model.js';
import { RunDetailController, runLabel } from './run-detail-model.js';
import { createLaneMessages } from './lane-messages.js';
import { LaneMessageController } from './lane-messages-model.js';

const el = (tag, text) => { const node = document.createElement(tag); if (text !== undefined) node.textContent = text; return node; };
const json = data => { const details = el('details'); details.append(el('summary', '기술 진단'), el('pre', JSON.stringify(data, null, 2))); return details; };

// Evidence tabs and the explicit Lane inbox live beneath the Task runtime header.
// DOM text is never interpreted as HTML, including provider logs and findings.
export function mountRunDetail(container, goal, task, api, previous, laneMessages) {
  const root = el('section'); root.className = 'run-detail';
  root.setAttribute('aria-label', '실행 이력');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="실행 상세 탭"></div><details class="run-selection" open><summary>현재·과거 실행</summary>
    <button type="button" data-refresh-runs>실행 이력 새로고침</button><p data-run-status role="status"></p>
    <label>실행 선택<select data-run><option value="">실행을 선택하세요</option></select></label>
    <p data-run-identity></p><label>에이전트 실행 선택<select data-agent><option value="">에이전트 실행을 선택하세요</option></select></label>
    <p data-studio-status></p></details><div data-panel role="tabpanel" tabindex="0"></div>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const tabs = ['개요', '전체 로그', '에이전트 대화', '진행 저장 기록', '실행 설정', '변경·검토'];
  let tab = 0;
  const recovery = recoveryStore('run-tab', JSON.stringify([goal.Bundle.Project,goal.Bundle.ID,task.ID]));
  try { const saved = recovery.read(); if (Number.isInteger(saved?.tab) && saved.tab >= 0 && saved.tab < tabs.length) tab = saved.tab; } catch {}
  const messageViews = new Map();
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
    const select = find(selector); const empty = new Option(placeholder, ''); empty.disabled = true;
    select.replaceChildren(empty);
    for (const [value, text] of values) select.append(new Option(text, value));
    select.value = selected; select.disabled = model.loading || !values.length;
  }
  function render() {
    find('[data-run-status]').textContent = model.error || (model.loading ? '실행 이력을 불러오는 중입니다.' : `실행 이력 ${model.runs.length}개`);
    find('[data-refresh-runs]').disabled = model.loading;
    options('[data-run]', model.runs.map(r => [r.Run, runLabel(r, model.projection)]), model.selected, '실행을 선택하세요');
    options('[data-agent]', model.agents.map((a, i) => [a.ID, `에이전트 실행 ${i + 1}`]), model.agentID, '에이전트 실행을 선택하세요');
    const selected = model.runs.find(r => r.Run === model.selected);
    const scope = model.projection?.Flow?.Data?.Scope;
    const membership = model.error || model.loading ? '실행 범위를 확인하는 중입니다.' : scope?.Revision ? ((scope.Members || []).some(ref => ref.Goal === goal.Bundle.ID && ref.Task === task.ID) ? '현재 승인 범위 포함' : '현재 승인 범위 밖') : '현재 승인 범위 미보고';
    find('[data-run-identity]').textContent = `${membership} · ${selected ? runLabel(selected, model.projection) : '선택한 실행 없음'}`;
    find('[data-studio-status]').textContent = model.projection?.Studio?.Status !== 'ok' ? '에이전트 이력을 불러오지 못했습니다. 새로고침하세요.' : model.selected && !model.agents.length ? '이 단계에는 에이전트 실행 기록이 없습니다.' : '';
    renderPanel();
  }
  function action(panel, text, handler, disabled = false) {
    const button = el('button', text); button.type = 'button'; button.disabled = model.loading || disabled;
    button.addEventListener('click', handler); panel.append(button);
  }
  function renderPanel() {
    try { recovery.write({ tab }); } catch {}
    tabButtons.forEach((button, index) => { button.setAttribute('aria-selected', String(tab === index)); button.tabIndex = tab === index ? 0 : -1; });
    const panel = find('[data-panel]'); panel.replaceChildren(); panel.setAttribute('aria-labelledby', `run-tab-${tab}`);
    if (!model.detail) { panel.append(el('p', '실행을 선택하세요. 조회에 실패했다면 새로고침하세요.')); return; }
    if (tab === 0) {
      const d = model.detail;
      panel.append(el('p', runStatus(d.Run, d, runDiagnostics(d.Run, model.projection?.Studio, goal.Bundle.ID))));
      panel.append(el('p', `단계 ${stageLabel(d.Stage || d.Executor)} · 검토 ${d.Round || '미확인'}회 · ${d.Run.Ordinal}번째 시도`), json({ ResultID: d.ResultID, Class: d.Class, Outcome: d.Outcome, EffectState: d.EffectState, State: d.Run.State, SlotState: d.Run.SlotState }));
	  if (d.RemainingWork) panel.append(el('h4', '남은 작업'), el('p', d.RemainingWork));
	  if (d.GateReport) panel.append(el('h4','검증 결과 확인 필요'), el('p', '개발 세션에서 검증 결과와 수정할 내용을 확인하세요.'), json(d.GateReport));
    } else if (tab === 5) {
      panel.append(el('h4', '변경과 검토 결과'));
      if (model.agent?.Review) panel.append(json(model.agent.Review));
      else panel.append(el('p', '독립 검토 역할의 실행을 선택해 검토 결과를 확인하세요.'));
      panel.append(el('h4', '검증·검토·게시 기록'));
      for (const artifact of model.detail.Artifacts || []) {
        const details = el('details'); details.append(el('summary', artifact.Binding.Type || '결과물'), json(artifact)); panel.append(details);
      }
      if (!model.detail.Artifacts?.length) panel.append(el('p', '이 실행의 결과물이 없습니다. 다른 단계의 실행을 선택해 확인하세요.'));
    } else if (!model.agent) {
      panel.append(el('p', '에이전트 실행을 선택하세요.'));
    } else if (tab === 4) {
      panel.append(json(model.agent.Manifest));
    } else if (tab === 3) {
      action(panel, '진행 저장 기록 새로고침', () => model.checkpointsPage(true));
      if (model.checkpoints) { panel.append(json(model.checkpoints)); if (model.checkpoints.More) action(panel, '다음 기록', () => model.checkpointsPage()); }
    } else {
      panel.append(el('p', '실행 중 기록된 활동입니다.'));
      for (const event of model.agent.Events || []) {
        const details = el('details'); details.append(el('summary', `활동 ${event.Sequence} · ${event.Kind}`), json(event)); panel.append(details);
        const match = /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '');
        if (match) action(details, '원본 로그 조회', () => model.openLog(match[1]));
      }
      if (model.agent.More) action(panel, '다음 기록', () => model.moreEvents());
      else panel.append(el('p', '새 기록을 확인하려면 에이전트 실행을 다시 선택하세요.'));
      if (model.log) {
        const log = model.log;
        const disposition = !log.Response ? 'response 미확정 / 미보고' : log.NoDispatch ? '전송 없음 확정 · NoDispatch' : log.Result ? 'response 저장됨 · 정규화 result 있음' : 'response 저장됨 · 정규화 result 없음 (실패 관측 확인)';
        panel.append(el('h4', `원본 dispatch ${log.Dispatch} · ${disposition}`), json(log));
      }
      if (tab === 2) {
        const target = { Project: model.project, Goal: model.goal, Run: model.selected, Agent: model.agentID };
        const key = JSON.stringify([target.Project, target.Goal, target.Run, target.Agent]);
        if (!laneMessages.has(key)) laneMessages.set(key, new LaneMessageController(target, api));
        if (!messageViews.has(key)) messageViews.set(key, createLaneMessages(laneMessages.get(key)));
        messageViews.get(key).mount(panel);
      }
    }
  }
  find('[data-refresh-runs]').addEventListener('click', () => model.refresh());
  find('[data-run]').addEventListener('change', event => model.select(event.target.value));
  find('[data-agent]').addEventListener('change', event => model.selectAgent(event.target.value));
  void model.refresh();
  return () => { model.dispose(); for (const view of messageViews.values()) view.dispose(); return { selected: model.selected }; };
}
