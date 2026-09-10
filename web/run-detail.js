import { runStatus, runDiagnostics } from './task-graph-model.js';
import { RunDetailController, runLabel } from './run-detail-model.js';
import { createLaneMessages } from './lane-messages.js';
import { LaneMessageController } from './lane-messages-model.js';

const el = (tag, text) => { const node = document.createElement(tag); if (text !== undefined) node.textContent = text; return node; };
const json = data => el('pre', JSON.stringify(data, null, 2));

// Evidence tabs and the explicit Lane inbox live beneath the Task runtime header.
// DOM text is never interpreted as HTML, including provider logs and findings.
export function mountRunDetail(container, goal, task, api, previous, laneMessages) {
  const root = el('section'); root.className = 'run-detail';
  root.setAttribute('aria-label', 'NodeRun 이력과 evidence');
  root.innerHTML = `<div data-tabs role="tablist" aria-label="Run evidence 탭"></div><details class="run-selection" open><summary>현재 / 과거 NodeRun</summary>
    <button type="button" data-refresh-runs>Run 이력 새로고침</button><p data-run-status role="status"></p>
    <label>NodeRun 선택<select data-run><option value="">Run을 선택하세요</option></select></label>
    <p data-run-identity></p><label>AgentRun / Lane 선택<select data-agent><option value="">AgentRun을 선택하세요</option></select></label>
    <p data-studio-status></p></details><div data-panel role="tabpanel" tabindex="0"></div>`;
  container.append(root);
  const find = selector => root.querySelector(selector);
  const tabs = ['개요', '전체 로그', 'Agent Lane', 'checkpoint', 'manifest', '변경·검토'];
  let tab = 0;
  const messageViews = new Map();
  const model = new RunDetailController(goal.Bundle.Project, goal.Bundle.ID, task.ID, goal.Bundle.Graph, api, render);
  model.selected = previous?.selected || '';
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
    find('[data-run-status]').textContent = model.error || (model.loading ? 'owner evidence 조회 중' : `Flow Run 이력 ${model.runs.length}개 · 선택은 실행이 아닙니다.`);
    find('[data-refresh-runs]').disabled = model.loading;
    options('[data-run]', model.runs.map(r => [r.Run, runLabel(r, model.projection)]), model.selected, 'Run을 선택하세요');
    options('[data-agent]', model.agents.map(a => [a.ID, `${a.ID} · Lane ${a.Lane?.ID || '미보고'}`]), model.agentID, 'AgentRun을 선택하세요');
    const selected = model.runs.find(r => r.Run === model.selected);
    const scope = model.projection?.Flow?.Data?.Scope;
    const membership = model.error || model.loading ? '승인 범위 관측 stale / 조회 중' : scope?.Revision ? ((scope.Members || []).some(ref => ref.Goal === goal.Bundle.ID && ref.Task === task.ID) ? '현재 승인 범위 포함' : '현재 승인 범위 밖') : '현재 승인 범위 미보고';
    find('[data-run-identity]').textContent = `${membership} · ${selected ? runLabel(selected, model.projection) : '선택된 Run 없음'}`;
    find('[data-studio-status]').textContent = model.projection?.Studio?.Status !== 'ok' ? 'Studio 조회 실패/미확인 · Agent 이력 없음으로 해석하지 않습니다.' : model.selected && !model.agents.length ? '이 NodeRun의 AgentRun 미보고 · 내부 executor 단계일 수 있습니다.' : '';
    renderPanel();
  }
  function action(panel, text, handler, disabled = false) {
    const button = el('button', text); button.type = 'button'; button.disabled = model.loading || disabled;
    button.addEventListener('click', handler); panel.append(button);
  }
  function renderPanel() {
    tabButtons.forEach((button, index) => { button.setAttribute('aria-selected', String(tab === index)); button.tabIndex = tab === index ? 0 : -1; });
    const panel = find('[data-panel]'); panel.replaceChildren(); panel.setAttribute('aria-labelledby', `run-tab-${tab}`);
    if (!model.detail) { panel.append(el('p', 'Run을 선택하거나 조회 오류를 해결하세요. 이전 Run evidence로 대체하지 않습니다.')); return; }
    panel.append(el('p', `evidence owner: Flow · NodeRun ${model.selected}${model.agentID ? ` / Studio AgentRun ${model.agentID}` : ''}`));
    if (tab === 0) {
      const d = model.detail;
      panel.append(el('p', runStatus(d.Run, d, runDiagnostics(d.Run, model.projection?.Studio, goal.Bundle.ID))));
      panel.append(el('p', `단계 ${d.Stage || d.Executor || '미보고'} · review round ${d.Round || '미보고'} · attempt ${d.Run.Ordinal} / retry ${d.Run.Ordinal - 1}`), json({ ResultID: d.ResultID, Class: d.Class, Outcome: d.Outcome, EffectState: d.EffectState, State: d.Run.State, SlotState: d.Run.SlotState }));
	  if (d.RemainingWork) panel.append(el('p', d.RemainingWork));
	  if (d.GateReport) panel.append(el('h4','실제 Gate 근거 · 운영자 repair 필요'),json(d.GateReport));
      panel.append(el('p', '현재 scope·대기 이유는 Task header와 승인 범위 영역의 별도 관측입니다. 과거 Run 결과가 현재 완료를 뜻하지 않습니다.'));
    } else if (tab === 5) {
      panel.append(el('h4', '원래 구현 C · 고정 head H · 후보 M / tree'));
      if (model.agent?.Review) panel.append(json(model.agent.Review));
      else panel.append(el('p', 'Review manifest의 C/H/M·structural report는 해당 Reviewer AgentRun을 선택해 조회하세요.'));
      panel.append(el('h4', 'gate / findings / exact ref receipt'));
      for (const artifact of model.detail.Artifacts || []) {
        const details = el('details'); details.append(el('summary', `${artifact.Binding.Type} · ${artifact.Binding.ID} · producer ${artifact.Binding.ProducerRun}`), json(artifact)); panel.append(details);
      }
      if (!model.detail.Artifacts?.length) panel.append(el('p', '이 Run의 durable Artifact 미보고. 다른 단계의 receipt는 해당 NodeRun을 선택하세요.'));
      panel.append(el('p', 'Reference와 digest는 owner 원본 identity입니다. 미지원 payload·private host 경로는 공개하지 않으며 임의 파일을 열지 않습니다.'));
    } else if (!model.agent) {
      panel.append(el('p', 'AgentRun을 선택해 exact Studio evidence를 조회하세요.'));
    } else if (tab === 4) {
      panel.append(json(model.agent.Manifest), el('p', `Executor ${model.agent.Executor} · attempt ${model.agent.Ordinal}. Manifest digest는 봉인된 전체 원본의 digest입니다. Claim authority·private context·host 경로는 비공개입니다.`));
    } else if (tab === 3) {
      action(panel, 'checkpoint 조회 / 새로고침', () => model.checkpointsPage(true));
      if (model.checkpoints) { panel.append(json(model.checkpoints)); if (model.checkpoints.More) action(panel, '다음 checkpoint', () => model.checkpointsPage()); }
    } else {
      panel.append(el('p', 'Studio event sequence / actor / invocation / source reference. 시간은 owner가 미보고하며 sequence를 시각으로 변환하지 않습니다.'));
      for (const event of model.agent.Events || []) {
        const details = el('details'); details.append(el('summary', `${event.Sequence} · ${event.Kind} · Agent ${event.Run} · invocation ${event.Invocation}`), json(event)); panel.append(details);
        const match = /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '');
        if (match) action(details, `원본 로그 조회 · ${match[1]}`, () => model.openLog(match[1]));
      }
      if (model.agent.More) action(panel, '다음 evidence page', () => model.moreEvents());
      else panel.append(el('p', '이 조회의 evidence page 끝 · 실행 중 새 evidence는 AgentRun 재선택으로 조회하세요.'));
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
